// Package receipts holds the files attached to payments. A receipt points at a
// document; the file is shared with whatever else holds the same content (see
// bills.Unreferenced).
package receipts

import (
	"context"
	"fmt"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/locks"
)

const MaxPerPayment = 10

const chunk = 400

type File struct {
	Bytes    []byte `json:"bytes"`
	FileName string `json:"fileName"`
}

type View struct {
	ID        string `json:"id"`
	FileName  string `json:"fileName"`
	MimeType  string `json:"mimeType"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"createdAt"`
}

// Receipt is a stored receipt with the payment and file it connects.
type Receipt struct {
	ID            string     `db:"id" json:"id"`
	TransactionID string     `db:"transaction_id" json:"transactionId"`
	DocumentID    string     `db:"document_id" json:"documentId"`
	FileName      string     `db:"file_name" json:"fileName"`
	MimeType      string     `db:"mime_type" json:"mimeType"`
	Size          int64      `db:"size" json:"size"`
	CreatedAt     db.Instant `db:"created_at" json:"createdAt"`
}

func (r Receipt) view() View {
	return View{r.ID, r.FileName, r.MimeType, r.Size, r.CreatedAt.Ms()}
}

const selected = "SELECT r.id, r.transaction_id, r.document_id, d.file_name, d.mime_type, d.size, r.created_at" +
	" FROM transaction_documents r INNER JOIN documents d ON d.id = r.document_id AND d.user_id = ?"

// TooMany is the refusal of a file past MaxPerPayment.
func TooMany() error {
	return errs.ForField(errs.Invalid, fmt.Sprintf("A payment can have at most %d files.", MaxPerPayment), "file")
}

func paymentSource(ctx context.Context, userID, id string) (string, error) {
	source, err := db.First[string](ctx, "SELECT source FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return "", err
	}
	if source == nil {
		return "", errs.NotFound("Payment")
	}
	return *source, nil
}

// A mirror is rebuilt from the payment it copies, so a file on it would get lost.
func assertAttachable(ctx context.Context, userID, id string) error {
	source, err := paymentSource(ctx, userID, id)
	if err == nil && source == "mirror" {
		return errs.New(errs.Conflict, "Kept added this payment from a transfer. Attach the receipt to the payment on the other account.")
	}
	return err
}

// HoldDocument keeps the document from being swept, for its next day at least (or
// for the given milliseconds): a sweep that found it unused just before it was
// attached then finds it held. False when there is no such document.
func HoldDocument(ctx context.Context, userID, documentID string, ms ...int64) (bool, error) {
	wait := int64(bills.DocumentSweepAge)
	if len(ms) > 0 {
		wait = ms[0]
	}
	n, err := db.Update(ctx, "documents", db.Values{"held_until": db.Now().Add(wait)}, "user_id = ? AND id = ?", userID, documentID)
	return n > 0, err
}

// Get is the receipt of one of the user's payments, or "not found".
func Get(ctx context.Context, userID, transactionID, receiptID string) (Receipt, error) {
	row, err := db.First[Receipt](ctx, selected+" WHERE r.user_id = ? AND r.transaction_id = ? AND r.id = ? LIMIT 1",
		userID, userID, transactionID, receiptID)
	if err != nil {
		return Receipt{}, err
	}
	if row == nil {
		return Receipt{}, errs.NotFound("Receipt")
	}
	return *row, nil
}

func Count(ctx context.Context, userID, transactionID string) (int, error) {
	return db.Value[int](ctx, "SELECT count(*) FROM transaction_documents WHERE user_id = ? AND transaction_id = ?", userID, transactionID)
}

// ByPayment are the receipts of the given payments, oldest first; payments
// without one are absent.
func ByPayment(ctx context.Context, userID string, transactionIDs []string) (jsonx.Map[[]View], error) {
	var result jsonx.Map[[]View]
	ids, seen := []string{}, jsonx.Set{}
	for _, id := range transactionIDs {
		if !seen.Has(id) {
			seen.Add(id)
			ids = append(ids, id)
		}
	}
	for _, part := range db.Chunks(ids, chunk) {
		rows, err := db.All[Receipt](ctx, selected+" WHERE r.user_id = ? AND r.transaction_id IN (?) ORDER BY r.seq, r.id", userID, userID, part)
		if err != nil {
			return result, err
		}
		for _, r := range rows {
			views, _ := result.Get(r.TransactionID)
			result.Set(r.TransactionID, append(views, r.view()))
		}
	}
	return result, nil
}

func List(ctx context.Context, userID, transactionID string) ([]View, error) {
	if _, err := paymentSource(ctx, userID, transactionID); err != nil {
		return nil, err
	}
	all, err := ByPayment(ctx, userID, []string{transactionID})
	views, _ := all.Get(transactionID)
	if views == nil {
		views = []View{}
	}
	return views, err
}

// Counts is how many receipts each of the given payments has; payments without
// one are absent.
func Counts(ctx context.Context, userID string, transactionIDs []string) (map[string]int, error) {
	result := map[string]int{}
	for _, part := range db.Chunks(transactionIDs, chunk) {
		rows, err := db.All[struct {
			ID string `db:"transaction_id"`
			N  int    `db:"n"`
		}](ctx, "SELECT transaction_id, count(*) AS n FROM transaction_documents WHERE user_id = ? AND transaction_id IN (?) GROUP BY transaction_id", userID, part)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			result[r.ID] = r.N
		}
	}
	return result, nil
}

// Snapshot is what the change log keeps of a receipt.
func Snapshot(transactionID, documentID, fileName string, createdAt int64) audit.Snapshot {
	return audit.Snapshot{"transactionId": transactionID, "documentId": documentID, "fileName": fileName, "createdAt": createdAt}
}

// Add attaches a file to a payment. The same content attached to the same payment
// again changes nothing and returns the receipt that is there.
func Add(ctx context.Context, userID, transactionID string, file File) (View, error) {
	if err := assertAttachable(ctx, userID, transactionID); err != nil {
		return View{}, err
	}
	document, err := bills.StoreDocument(ctx, userID, file.Bytes, file.FileName, "", "upload", "receipt")
	if err != nil {
		return View{}, err
	}
	view, err := db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (View, error) {
		if err := assertAttachable(ctx, userID, transactionID); err != nil {
			return View{}, err
		}
		held, err := HoldDocument(ctx, userID, document.ID)
		if err != nil {
			return View{}, err
		}
		if !held {
			return View{}, errs.ChangedMeanwhile()
		}
		attached, err := db.First[Receipt](ctx, selected+" WHERE r.user_id = ? AND r.transaction_id = ? AND r.document_id = ? LIMIT 1",
			userID, userID, transactionID, document.ID)
		if err != nil {
			return View{}, err
		}
		if attached != nil {
			return attached.view(), nil
		}
		n, err := Count(ctx, userID, transactionID)
		if err != nil {
			return View{}, err
		}
		if n >= MaxPerPayment {
			return View{}, TooMany()
		}
		row, err := db.InsertRow[struct {
			ID        string     `db:"id"`
			CreatedAt db.Instant `db:"created_at"`
		}](ctx, "transaction_documents", db.Values{"user_id": userID, "transaction_id": transactionID, "document_id": document.ID})
		if err != nil {
			return View{}, err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "receipt.create", EntityID: row.ID, Summary: &document.FileName,
			After: Snapshot(transactionID, document.ID, document.FileName, row.CreatedAt.Ms())})
		return View{row.ID, document.FileName, document.MimeType, document.Size, row.CreatedAt.Ms()}, err
	})
	if err != nil {
		if _, cleanup := bills.DeleteDocumentIfUnused(ctx, userID, &document.ID); cleanup != nil {
			return View{}, cleanup
		}
		return View{}, err
	}
	return view, nil
}

// Remove detaches a file. The document is held, so that undoing this in the
// change log gets it back; the sweep of held documents removes it later.
func Remove(ctx context.Context, userID, transactionID, receiptID string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		current, err := Get(ctx, userID, transactionID, receiptID)
		if err != nil {
			return err
		}
		if _, err := HoldDocument(ctx, userID, current.DocumentID, bills.HeldDocumentTTL.Milliseconds()); err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "transaction_documents", "user_id = ? AND id = ?", userID, receiptID); err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "receipt.delete", EntityID: receiptID, Summary: &current.FileName,
			Before: Snapshot(transactionID, current.DocumentID, current.FileName, current.CreatedAt.Ms())})
		return err
	})
}

type Content struct {
	Receipt View   `json:"receipt"`
	Bytes   []byte `json:"bytes"`
}

func Read(ctx context.Context, userID, transactionID, receiptID string) (Content, error) {
	receipt, err := Get(ctx, userID, transactionID, receiptID)
	if err != nil {
		return Content{}, err
	}
	document, err := bills.ReadDocument(ctx, userID, receipt.DocumentID)
	if err != nil {
		return Content{}, err
	}
	return Content{receipt.view(), document.Bytes}, nil
}
