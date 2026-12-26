package export

import (
	"cmp"
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

type YearDocument struct {
	DocumentID string
	// Path is where it goes in the folder.
	Path string
	Size int64
}

type YearDocumentList struct {
	Documents []YearDocument
	// WithoutDocument are the bills of the year without a file, as date and creditor.
	WithoutDocument []string
}

var lastExtension = regexp.MustCompile(`\.[^.]*$`)

// YearDocuments are the documents of the bills that belong to the year, by the
// rule of the tax year page (the bill is tagged with the year, or has no tag and
// is paid by a payment that has) or of the deductions report (a payment of the
// bill is one of the year's deductions, deductible).
func YearDocuments(ctx context.Context, userID string, year int64, deductible jsonx.Set) (YearDocumentList, error) {
	var result YearDocumentList
	type payment struct {
		BillID        string `db:"bill_id"`
		TransactionID string `db:"id"`
		Date          string `db:"booking_date"`
		TaxYear       *int64 `db:"tax_year"`
	}
	payments, err := db.All[payment](ctx, "SELECT ba.bill_id, t.id, t.booking_date, t.tax_year FROM bill_allocations ba"+
		" INNER JOIN transactions t ON t.id = ba.transaction_id WHERE ba.user_id = ? AND t.user_id = ?"+
		" ORDER BY t.booking_date, ba.id", userID, userID)
	if err != nil {
		return result, err
	}
	paid := map[string][]payment{}
	for _, p := range payments {
		paid[p.BillID] = append(paid[p.BillID], p)
	}

	type bill struct {
		ID         string  `db:"id"`
		Creditor   *string `db:"creditor_name"`
		IssueDate  *string `db:"issue_date"`
		DueDate    *string `db:"due_date"`
		TaxYear    *int64  `db:"tax_year"`
		DocumentID *string `db:"document_id"`
		FileName   *string `db:"file_name"`
		MimeType   *string `db:"mime_type"`
		Size       *int64  `db:"size"`
		date       string
	}
	rows, err := db.All[bill](ctx, "SELECT b.id, b.creditor_name, b.issue_date, b.due_date, b.tax_year, d.id AS document_id,"+
		" d.file_name, d.mime_type, d.size FROM bills b LEFT JOIN documents d ON d.id = b.document_id AND d.user_id = ?"+
		" WHERE b.user_id = ? ORDER BY b.created_at, b.id", userID, userID)
	if err != nil {
		return result, err
	}

	var ofYear []bill
	for _, b := range rows {
		mine := paid[b.ID]
		if !(b.TaxYear != nil && *b.TaxYear == year ||
			b.TaxYear == nil && slices.ContainsFunc(mine, func(p payment) bool { return p.TaxYear != nil && *p.TaxYear == year }) ||
			slices.ContainsFunc(mine, func(p payment) bool { return deductible.Has(p.TransactionID) })) {
			continue
		}
		switch {
		case b.IssueDate != nil:
			b.date = *b.IssueDate
		case b.DueDate != nil:
			b.date = *b.DueDate
		case len(mine) > 0:
			b.date = mine[0].Date
		}
		ofYear = append(ofYear, b)
	}
	slices.SortStableFunc(ofYear, func(a, b bill) int { return js.Compare(a.date, b.date) })

	seen, names := jsonx.Set{}, jsonx.Set{}
	for _, b := range ofYear {
		if b.DocumentID == nil {
			creditor := "Bill"
			if b.Creditor != nil {
				creditor = *b.Creditor
			}
			result.WithoutDocument = append(result.WithoutDocument, strings.TrimFunc(b.date+" "+creditor, js.IsSpace))
			continue
		}
		// One file can carry several bills.
		if seen.Has(*b.DocumentID) {
			continue
		}
		seen.Add(*b.DocumentID)
		title := lastExtension.ReplaceAllString(*b.FileName, "")
		if b.Creditor != nil {
			title = *b.Creditor
		}
		path := "documents/" + UniqueName(names, SafeFileName(b.date+" "+title, 0), ExtensionOf(*b.MimeType, *b.FileName))
		result.Documents = append(result.Documents, YearDocument{DocumentID: *b.DocumentID, Path: path, Size: *b.Size})
	}
	return result, nil
}

const receiptChunk = 400

// YearReceipts are the receipts of the given payments, oldest payment first. A
// file in skip (it is in the folder as a bill's document) is left out.
func YearReceipts(ctx context.Context, userID string, transactionIDs []string, skip jsonx.Set) ([]YearDocument, error) {
	type receipt struct {
		DocumentID string  `db:"id"`
		FileName   string  `db:"file_name"`
		MimeType   string  `db:"mime_type"`
		Size       int64   `db:"size"`
		Date       string  `db:"booking_date"`
		Payee      *string `db:"counterparty_name"`
		Seq        int64   `db:"seq"`
	}
	var rows []receipt
	for _, part := range db.Chunks(transactionIDs, receiptChunk) {
		found, err := db.All[receipt](ctx, "SELECT d.id, d.file_name, d.mime_type, d.size, t.booking_date, t.counterparty_name, r.seq"+
			" FROM transaction_documents r INNER JOIN transactions t ON t.id = r.transaction_id AND t.user_id = ?"+
			" INNER JOIN documents d ON d.id = r.document_id AND d.user_id = ?"+
			" WHERE r.user_id = ? AND r.transaction_id IN (?)", userID, userID, userID, part)
		if err != nil {
			return nil, err
		}
		rows = append(rows, found...)
	}
	slices.SortStableFunc(rows, func(a, b receipt) int { return cmp.Or(js.Compare(a.Date, b.Date), cmp.Compare(a.Seq, b.Seq)) })

	seen, names := maps.Clone(skip), jsonx.Set{}
	if seen == nil {
		seen = jsonx.Set{}
	}
	result := []YearDocument{}
	for _, r := range rows {
		if seen.Has(r.DocumentID) {
			continue
		}
		seen.Add(r.DocumentID)
		title := ""
		if r.Payee != nil {
			title = js.Trim(*r.Payee)
		}
		if title == "" {
			title = lastExtension.ReplaceAllString(r.FileName, "")
		}
		path := "receipts/" + UniqueName(names, SafeFileName(r.Date+" "+title, 0), ExtensionOf(r.MimeType, r.FileName))
		result = append(result, YearDocument{DocumentID: r.DocumentID, Path: path, Size: r.Size})
	}
	return result, nil
}
