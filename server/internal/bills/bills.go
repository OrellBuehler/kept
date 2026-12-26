package bills

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/events"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

// Extraction says how the values of a bill were read from its file.
type Extraction struct {
	Source   string   `json:"source"`
	Warnings []string `json:"warnings"`
}

// View is a stored bill.
type View struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	CreditorName *string `json:"creditorName"`
	CreditorIBAN *string `json:"creditorIban"`
	Address
	Amount            *int64      `json:"amount"`
	Currency          string      `json:"currency"`
	IssueDate         *string     `json:"issueDate"`
	DueDate           *string     `json:"dueDate"`
	Reference         *string     `json:"reference"`
	ReferenceType     *string     `json:"referenceType"`
	Message           *string     `json:"message"`
	InvoiceNumber     *string     `json:"invoiceNumber"`
	Cancelled         bool        `json:"cancelled"`
	DocumentID        *string     `json:"documentId"`
	ExpectedAccountID *string     `json:"expectedAccountId"`
	Notes             *string     `json:"notes"`
	TaxYear           *int64      `json:"taxYear"`
	ExternalSource    *string     `json:"externalSource"`
	ExternalRef       *string     `json:"externalRef"`
	ExternalURL       *string     `json:"externalUrl"`
	Extraction        *Extraction `json:"extraction"`
	CreatedAt         int64       `json:"createdAt"`
	UpdatedAt         int64       `json:"updatedAt"`
}

// Address is the creditor's postal address, as a payment file carries it.
type Address struct {
	CreditorStreet      *string `json:"creditorStreet"`
	CreditorHouseNumber *string `json:"creditorHouseNumber"`
	CreditorPostalCode  *string `json:"creditorPostalCode"`
	CreditorTown        *string `json:"creditorTown"`
	// CreditorCountry is ISO 3166 alpha-2.
	CreditorCountry *string `json:"creditorCountry"`
}

// Fields are the parts of the address in the order of AddressFields.
func (a Address) Fields() [5]*string {
	return [5]*string{a.CreditorStreet, a.CreditorHouseNumber, a.CreditorPostalCode, a.CreditorTown, a.CreditorCountry}
}

// AddressFields are the address parts by field name, addressColumns by column.
var (
	AddressFields  = [5]string{"creditorStreet", "creditorHouseNumber", "creditorPostalCode", "creditorTown", "creditorCountry"}
	addressColumns = [5]string{"creditor_street", "creditor_house_number", "creditor_postal_code", "creditor_town", "creditor_country"}
)

// External identifies a bill taken over from another system.
type External struct {
	ExternalSource string  `json:"externalSource"`
	ExternalRef    string  `json:"externalRef"`
	ExternalURL    *string `json:"externalUrl"`
}

type CreateOptions struct {
	DocumentID *string     `json:"documentId"`
	Extraction *Extraction `json:"extraction"`
	External   *External   `json:"external"`
}

func parseExtraction(raw *string) *Extraction {
	if raw == nil {
		return nil
	}
	if !json.Valid([]byte(*raw)) {
		log.Print("bill extraction metadata is not valid JSON")
		return nil
	}
	var v struct {
		Source   *string    `json:"source"`
		Warnings *[]*string `json:"warnings"`
	}
	if json.Unmarshal([]byte(*raw), &v) != nil || v.Source == nil || v.Warnings == nil ||
		!slices.Contains([]string{"qr", "text", "none"}, *v.Source) {
		return nil
	}
	out := &Extraction{Source: *v.Source, Warnings: []string{}}
	for _, w := range *v.Warnings {
		if w == nil {
			return nil
		}
		out.Warnings = append(out.Warnings, *w)
	}
	return out
}

func toView(row model.Bill) View {
	return View{
		ID: row.ID, Kind: row.Kind, CreditorName: row.CreditorName, CreditorIBAN: row.CreditorIBAN,
		Address: Address{row.CreditorStreet, row.CreditorHouseNumber, row.CreditorPostalCode, row.CreditorTown, row.CreditorCountry},
		Amount:  row.Amount, Currency: row.Currency, IssueDate: row.IssueDate, DueDate: row.DueDate,
		Reference: row.Reference, ReferenceType: row.ReferenceType, Message: row.Message,
		InvoiceNumber: row.InvoiceNumber, Cancelled: row.Cancelled, DocumentID: row.DocumentID,
		ExpectedAccountID: row.ExpectedAccountID, Notes: row.Notes, TaxYear: row.TaxYear,
		ExternalSource: row.ExternalSource, ExternalRef: row.ExternalRef, ExternalURL: row.ExternalURL,
		Extraction: parseExtraction(row.Extraction), CreatedAt: row.CreatedAt.Ms(), UpdatedAt: row.UpdatedAt.Ms(),
	}
}

func ToMatchBill(bill View) MatchBill {
	return MatchBill{
		ID: bill.ID, Kind: bill.Kind, Currency: bill.Currency, Amount: bill.Amount, IssueDate: bill.IssueDate,
		DueDate: bill.DueDate, Reference: bill.Reference, ReferenceType: bill.ReferenceType,
		CreditorIBAN: bill.CreditorIBAN, CreditorName: bill.CreditorName, Cancelled: bill.Cancelled,
	}
}

// Summary is the label of a bill in the change log: who it is from, never an amount.
func Summary(bill View) *string {
	if bill.CreditorName != nil {
		return bill.CreditorName
	}
	return bill.InvoiceNumber
}

// Fields are the editable fields of a bill in the change log: what an update diffs.
func Fields(bill View) audit.Snapshot {
	var extraction any
	if bill.Extraction != nil {
		extraction = *bill.Extraction
	}
	s := audit.Snapshot{
		"kind": bill.Kind, "creditorName": bill.CreditorName, "creditorIban": bill.CreditorIBAN,
		"amount": bill.Amount, "currency": bill.Currency, "issueDate": bill.IssueDate, "dueDate": bill.DueDate,
		"reference": bill.Reference, "referenceType": bill.ReferenceType, "message": bill.Message,
		"invoiceNumber": bill.InvoiceNumber, "cancelled": bill.Cancelled, "documentId": bill.DocumentID,
		"expectedAccountId": bill.ExpectedAccountID, "notes": bill.Notes, "taxYear": bill.TaxYear,
		"externalSource": bill.ExternalSource, "externalRef": bill.ExternalRef, "externalUrl": bill.ExternalURL,
		"extraction": extraction,
	}
	for i, v := range bill.Address.Fields() {
		s[AddressFields[i]] = v
	}
	return s
}

// Snapshot is a whole bill, for a create or a delete (a revert of the delete restores createdAt too).
func Snapshot(bill View) audit.Snapshot {
	s := Fields(bill)
	s["createdAt"] = bill.CreatedAt
	return s
}

// AllocationData is an allocation as the change log keeps it.
type AllocationData struct {
	BillID        string `json:"billId"`
	TransactionID string `json:"transactionId"`
	Amount        int64  `json:"amount"`
	Origin        string `json:"origin"`
	CreatedAt     *int64 `json:"createdAt,omitempty"`
}

func AllocationSnapshot(a AllocationData) audit.Snapshot {
	out := audit.Snapshot{"billId": a.BillID, "transactionId": a.TransactionID, "amount": a.Amount, "origin": a.Origin}
	if a.CreatedAt != nil {
		out["createdAt"] = *a.CreatedAt
	}
	return out
}

func DismissalSnapshot(billID, transactionID string) audit.Snapshot {
	return audit.Snapshot{"billId": billID, "transactionId": transactionID}
}

var billColumns = db.Cols[model.Bill]("")

// Get is one bill of the user.
func Get(ctx context.Context, userID, id string) (View, error) {
	row, err := db.First[model.Bill](ctx, "SELECT "+billColumns+" FROM bills WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return View{}, err
	}
	if row == nil {
		return View{}, errs.NotFound("Bill")
	}
	return toView(*row), nil
}

// List is all of the user's bills, newest first.
func List(ctx context.Context, userID string) ([]View, error) {
	rows, err := db.All[model.Bill](ctx, "SELECT "+billColumns+" FROM bills WHERE user_id = ? ORDER BY created_at DESC, id", userID)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(rows))
	for i, r := range rows {
		out[i] = toView(r)
	}
	return out, nil
}

func assertOwnedAccount(ctx context.Context, userID string, accountID *string) error {
	if accountID == nil {
		return nil
	}
	found, err := db.First[string](ctx, "SELECT id FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, *accountID)
	if err == nil && found == nil {
		return errs.ForField(errs.Invalid, "Choose one of your accounts.", "expectedAccountId")
	}
	return err
}

func assertOwnedDocument(ctx context.Context, userID string, documentID *string) error {
	if documentID == nil {
		return nil
	}
	found, err := db.First[struct {
		Source   string `db:"source"`
		MimeType string `db:"mime_type"`
	}](ctx, "SELECT source, mime_type FROM documents WHERE user_id = ? AND id = ? LIMIT 1", userID, *documentID)
	if err != nil {
		return err
	}
	if found == nil {
		return errs.NotFound("Document")
	}
	// A receipt photo is a document too, but a bill's file is a PDF.
	if found.Source == "upload" && found.MimeType != PDFMime {
		return errs.ForField(errs.Invalid, "The file is not a PDF.", "file")
	}
	return nil
}

// values are the columns an input sets; an address part it leaves out is not among them.
func (in Input) values() db.Values {
	v := db.Values{
		"kind": in.Kind, "creditor_name": in.CreditorName, "creditor_iban": in.CreditorIBAN, "amount": in.Amount,
		"currency": in.Currency, "issue_date": in.IssueDate, "due_date": in.DueDate, "reference": in.Reference,
		"reference_type": in.ReferenceType, "message": in.Message, "invoice_number": in.InvoiceNumber,
		"expected_account_id": in.ExpectedAccountID, "notes": in.Notes, "tax_year": in.TaxYear,
	}
	for i, p := range in.AddressInput.fields() {
		if p.Set {
			v[addressColumns[i]] = p.Value
		}
	}
	return v
}

func extractionText(e *Extraction) *string {
	if e == nil {
		return nil
	}
	v := *e
	if v.Warnings == nil {
		v.Warnings = []string{}
	}
	return new(jsonx.MarshalString(v))
}

func announce(ctx context.Context, userID, billID string) {
	db.AfterCommit(ctx, func(ctx context.Context) { events.BillChanged(ctx, userID, billID) })
}

// Create stores a bill. Ownership checks and the insert share one transaction.
// A duplicate external reference is caught by the unique (user, source, ref)
// index rather than by a read beforehand, so two concurrent imports cannot
// both pass.
func Create(ctx context.Context, userID string, input Input, options CreateOptions) (View, error) {
	ext := options.External
	view, err := db.TxValue(ctx, "", func(ctx context.Context) (View, error) {
		if err := assertOwnedAccount(ctx, userID, input.ExpectedAccountID); err != nil {
			return View{}, err
		}
		if err := assertOwnedDocument(ctx, userID, options.DocumentID); err != nil {
			return View{}, err
		}
		v := input.values()
		v["user_id"] = userID
		v["document_id"] = options.DocumentID
		v["extraction"] = extractionText(options.Extraction)
		if ext != nil {
			v["external_source"], v["external_ref"], v["external_url"] = ext.ExternalSource, ext.ExternalRef, ext.ExternalURL
		}
		row, err := db.InsertRow[model.Bill](ctx, "bills", v)
		if err != nil {
			return View{}, err
		}
		created := toView(*row)
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "bill.create", EntityID: created.ID,
			Summary: Summary(created), After: Snapshot(created)})
		return created, err
	})
	if err != nil {
		if ext != nil && errs.IsUniqueViolation(err) {
			err = errs.New(errs.Conflict, "This bill was already imported.")
		}
		return View{}, err
	}
	announce(ctx, userID, view.ID)
	return view, nil
}

func allocationCount(ctx context.Context, userID, billID string) (int64, error) {
	return db.Value[int64](ctx, "SELECT count(*) FROM bill_allocations WHERE user_id = ? AND bill_id = ?", userID, billID)
}

// update sets columns of one bill and returns it as stored.
func update(ctx context.Context, userID, id string, set db.Values) (View, error) {
	rows, err := db.UpdateRows[model.Bill](ctx, "bills", set, "user_id = ? AND id = ?", userID, id)
	if err != nil {
		return View{}, err
	}
	if len(rows) == 0 {
		return View{}, errs.NotFound("Bill")
	}
	return toView(rows[0]), nil
}

func recordBillUpdate(ctx context.Context, userID string, before, after View) error {
	return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "bill.update", EntityID: after.ID, Summary: Summary(after)},
		Fields(before), Fields(after))
}

// Update changes the editable fields. Kind and currency are fixed once payments
// are allocated, because allocations are signed and checked in the bill's
// direction. The allocation check and the update share one transaction.
func Update(ctx context.Context, userID, id string, input Input) (View, error) {
	view, err := db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) (View, error) {
		current, err := Get(ctx, userID, id)
		if err != nil {
			return View{}, err
		}
		if err := assertOwnedAccount(ctx, userID, input.ExpectedAccountID); err != nil {
			return View{}, err
		}
		if input.Kind != current.Kind || input.Currency != current.Currency {
			n, err := allocationCount(ctx, userID, id)
			if err != nil {
				return View{}, err
			}
			if n > 0 {
				field := "currency"
				if input.Kind != current.Kind {
					field = "kind"
				}
				return View{}, errs.ForField(errs.Conflict, "Remove the linked payments before changing the type or currency.", field)
			}
		}
		set := input.values()
		// An address part the input leaves out stays, but it belongs to the old
		// creditor when the IBAN changes: then it is cleared.
		if current.CreditorIBAN != nil && (input.CreditorIBAN == nil || *input.CreditorIBAN != *current.CreditorIBAN) {
			for i, p := range input.AddressInput.fields() {
				if !p.Set {
					set[addressColumns[i]] = nil
				}
			}
		}
		updated, err := update(ctx, userID, id, set)
		if err != nil {
			return View{}, err
		}
		return updated, recordBillUpdate(ctx, userID, current, updated)
	})
	if err != nil {
		return View{}, err
	}
	announce(ctx, userID, id)
	return view, nil
}

// SetCreditorAddress sets the creditor's address and nothing else, and reports
// whether it did. unless is checked against the bill as it is inside the transaction.
func SetCreditorAddress(ctx context.Context, userID, id string, address Address, unless func(current View) bool) (bool, error) {
	return db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) (bool, error) {
		current, err := Get(ctx, userID, id)
		if err != nil || unless(current) {
			return false, err
		}
		set := db.Values{}
		for i, v := range address.Fields() {
			set[addressColumns[i]] = v
		}
		updated, err := update(ctx, userID, id, set)
		if err != nil {
			return false, err
		}
		return true, recordBillUpdate(ctx, userID, current, updated)
	})
}

// DeleteDocumentIfUnused deletes an uploaded document that nothing references
// any more. The reference check is part of the delete statement, so a bill
// attached in the meantime keeps its document. A held document stays for the
// sweep of held documents: undoing the delete of another bill that shared it
// still needs it.
func DeleteDocumentIfUnused(ctx context.Context, userID string, documentID *string) (bool, error) {
	if documentID == nil {
		return false, nil
	}
	return DeleteDocumentWhere(ctx, userID, *documentID,
		"source = 'upload' AND held_until IS NULL AND "+Unreferenced)
}

type deletedAllocation struct {
	ID            string     `db:"id"`
	TransactionID string     `db:"transaction_id"`
	Amount        int64      `db:"amount"`
	Origin        string     `db:"origin"`
	CreatedAt     db.Instant `db:"created_at"`
}

type deletedDismissal struct {
	ID            string `db:"id"`
	TransactionID string `db:"transaction_id"`
}

type deletedFileItem struct {
	ID            string `db:"id"`
	PaymentFileID string `db:"payment_file_id"`
	Amount        int64  `db:"amount"`
	Currency      string `db:"currency"`
	ExecutionDate string `db:"execution_date"`
	EndToEndID    string `db:"end_to_end_id"`
}

// Delete removes the bill, its allocations (cascade) and its uploaded document
// when nothing else uses it. When the delete is made through the API or MCP the
// document is kept (held) for HeldDocumentTTL instead, so that undoing the
// delete restores it too; the sweep of held documents removes it later.
func Delete(ctx context.Context, userID, id string) error {
	held := HoldsDocumentOnDelete(ctx)
	// Allocation checks read the bill and cascade away with it: the delete takes
	// the same lock as them, so an allocation cannot be mid-insert against it.
	documentID, err := db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) (*string, error) {
		current, err := Get(ctx, userID, id)
		if err != nil {
			return nil, err
		}
		// What the cascade takes along, so the change log can bring it back.
		allocations, err := db.All[deletedAllocation](ctx, "SELECT id, transaction_id, amount, origin, created_at FROM bill_allocations WHERE user_id = ? AND bill_id = ? ORDER BY created_at, id", userID, id)
		if err != nil {
			return nil, err
		}
		dismissals, err := db.All[deletedDismissal](ctx, "SELECT id, transaction_id FROM match_dismissals WHERE user_id = ? AND bill_id = ? ORDER BY created_at, id", userID, id)
		if err != nil {
			return nil, err
		}
		// Without these a restored bill would look as if it had never been in a file.
		fileItems, err := db.All[deletedFileItem](ctx, "SELECT id, payment_file_id, amount, currency, execution_date, end_to_end_id FROM payment_file_items WHERE user_id = ? AND bill_id = ? ORDER BY id", userID, id)
		if err != nil {
			return nil, err
		}
		deleted, err := db.All[struct {
			DocumentID *string `db:"document_id"`
		}](ctx, "DELETE FROM bills WHERE user_id = ? AND id = ? RETURNING document_id", userID, id)
		if err != nil {
			return nil, err
		}
		if len(deleted) == 0 {
			return nil, errs.NotFound("Bill")
		}
		documentID := deleted[0].DocumentID
		// A connection's delete must stay undoable: the document is held, not removed.
		if held && documentID != nil {
			_, err := db.Update(ctx, "documents", db.Values{"held_until": db.Now().Add(HeldDocumentTTL.Milliseconds())},
				"user_id = ? AND id = ?", userID, *documentID)
			if err != nil {
				return nil, err
			}
		}
		before := Snapshot(current)
		list := []audit.Snapshot{}
		for _, a := range allocations {
			s := AllocationSnapshot(AllocationData{BillID: id, TransactionID: a.TransactionID, Amount: a.Amount,
				Origin: a.Origin, CreatedAt: new(a.CreatedAt.Ms())})
			s["id"] = a.ID
			list = append(list, s)
		}
		before["allocations"] = list
		list = []audit.Snapshot{}
		for _, d := range dismissals {
			s := DismissalSnapshot(id, d.TransactionID)
			s["id"] = d.ID
			list = append(list, s)
		}
		before["dismissals"] = list
		if len(fileItems) > 0 {
			list = []audit.Snapshot{}
			for _, i := range fileItems {
				list = append(list, audit.Snapshot{"id": i.ID, "paymentFileId": i.PaymentFileID, "billId": id, "amount": i.Amount,
					"currency": i.Currency, "executionDate": i.ExecutionDate, "endToEndId": i.EndToEndID})
			}
			before["fileItems"] = list
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "bill.delete", EntityID: id, Summary: Summary(current), Before: before})
		return documentID, err
	})
	if err != nil || held {
		return err
	}
	_, err = DeleteDocumentIfUnused(ctx, userID, documentID)
	return err
}

// DeleteIfUnallocated deletes the bill unless a payment is allocated to it; true
// when it was deleted. The check and the delete share one transaction under the
// bills lock, so an allocation made in between cannot be cascaded away.
func DeleteIfUnallocated(ctx context.Context, userID, id string) (bool, error) {
	return db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) (bool, error) {
		n, err := allocationCount(ctx, userID, id)
		if err != nil || n > 0 {
			return false, err
		}
		if err := Delete(ctx, userID, id); err != nil {
			return false, err
		}
		return true, nil
	})
}

// PrependNote puts note in front of the bill's own notes, once, and answers
// "added", "present" or "too_long": nothing changes when the notes already
// contain it, or when the note would not fit within the notes limit (the user's
// text is never cut). The change is not announced (a note is not pushed
// anywhere).
func PrependNote(ctx context.Context, userID, id, note string) (string, error) {
	return db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) (string, error) {
		current, err := Get(ctx, userID, id)
		if err != nil {
			return "", err
		}
		notes := note
		if current.Notes != nil {
			if strings.Contains(*current.Notes, note) {
				return "present", nil
			}
			if *current.Notes != "" {
				notes = note + "\n\n" + *current.Notes
			}
		}
		if js.Len(notes) > NotesMaxLength {
			return "too_long", nil
		}
		updated, err := update(ctx, userID, id, db.Values{"notes": notes})
		if err != nil {
			return "", err
		}
		return "added", recordBillUpdate(ctx, userID, current, updated)
	})
}

// SetCancelled cancels a bill or takes the cancellation back.
func SetCancelled(ctx context.Context, userID, id string, cancelled bool) (View, error) {
	// Cancelling decides whether an allocation may be added, so it takes the
	// same lock as the allocation check.
	return db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) (View, error) {
		current, err := Get(ctx, userID, id)
		if err != nil {
			return View{}, err
		}
		updated, err := update(ctx, userID, id, db.Values{"cancelled": cancelled})
		if err != nil {
			return View{}, err
		}
		if current.Cancelled != cancelled {
			action := "bill.uncancel"
			if cancelled {
				action = "bill.cancel"
			}
			_, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: action, EntityID: id, Summary: Summary(current),
				Before: audit.Snapshot{"cancelled": current.Cancelled}, After: audit.Snapshot{"cancelled": cancelled}})
			if err != nil {
				return View{}, err
			}
		}
		announce(ctx, userID, id)
		return updated, nil
	})
}

func Cancel(ctx context.Context, userID, id string) (View, error) {
	return SetCancelled(ctx, userID, id, true)
}

func Uncancel(ctx context.Context, userID, id string) (View, error) {
	return SetCancelled(ctx, userID, id, false)
}

// AttachDocument attaches a stored document; an uploaded document replaced by
// this one is removed if unused.
func AttachDocument(ctx context.Context, userID, billID, documentID string) (View, error) {
	var view View
	var previous *string
	err := db.Tx(ctx, func(ctx context.Context) error {
		current, err := Get(ctx, userID, billID)
		if err != nil {
			return err
		}
		if err := assertOwnedDocument(ctx, userID, &documentID); err != nil {
			return err
		}
		set := db.Values{"document_id": documentID}
		// The stored warnings are about the file they were read from.
		if current.DocumentID == nil || *current.DocumentID != documentID || current.Extraction == nil {
			set["extraction"] = nil
		}
		view, err = update(ctx, userID, billID, set)
		if err != nil {
			return err
		}
		previous = current.DocumentID
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "bill.update", EntityID: billID, Summary: Summary(view)},
			audit.Snapshot{"documentId": current.DocumentID, "extraction": Fields(current)["extraction"]},
			audit.Snapshot{"documentId": view.DocumentID, "extraction": Fields(view)["extraction"]})
	})
	if err != nil {
		return View{}, err
	}
	if previous != nil && *previous != documentID {
		if _, err := DeleteDocumentIfUnused(ctx, userID, previous); err != nil {
			return View{}, err
		}
	}
	return view, nil
}

func SetExtraction(ctx context.Context, userID, billID string, extraction Extraction) error {
	n, err := db.Update(ctx, "bills", db.Values{"extraction": extractionText(&extraction)}, "user_id = ? AND id = ?", userID, billID)
	if err == nil && n == 0 {
		return errs.NotFound("Bill")
	}
	return err
}

// DocumentSweepAge is how old an unreferenced upload is before it is abandoned, in milliseconds.
const DocumentSweepAge = 24 * 60 * 60 * 1000

// SweepUnreferencedDocuments removes the user's uploaded documents that nothing
// references and that are older than a day (abandoned uploads), and returns how
// many were removed. now is in epoch milliseconds, the current time when left out.
func SweepUnreferencedDocuments(ctx context.Context, userID string, now ...int64) (int, error) {
	cutoff := db.Now()
	if len(now) > 0 {
		cutoff = db.Instant(now[0])
	}
	// A document held for undoing a bill delete is not an abandoned upload.
	stale, err := db.All[string](ctx, "SELECT id FROM documents WHERE user_id = ? AND source = 'upload' AND created_at < ? AND held_until IS NULL AND "+Unreferenced,
		userID, cutoff.Add(-DocumentSweepAge))
	if err != nil {
		return 0, err
	}
	// DeleteDocumentIfUnused re-checks the reference inside its delete, so a bill
	// attached since the query above keeps its document.
	removed := 0
	for _, id := range stale {
		ok, err := DeleteDocumentIfUnused(ctx, userID, &id)
		if err != nil {
			return removed, err
		}
		if ok {
			removed++
		}
	}
	return removed, nil
}
