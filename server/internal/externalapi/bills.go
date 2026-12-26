package externalapi

import (
	"context"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

type Bill struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	CreditorName *string `json:"creditorName"`
	// Amount in minor units, nil for a bill without a fixed amount; always positive when set.
	Amount        *int64  `json:"amount"`
	Currency      string  `json:"currency"`
	IssueDate     *string `json:"issueDate"`
	DueDate       *string `json:"dueDate"`
	InvoiceNumber *string `json:"invoiceNumber"`
	// Status is derived from the allocated payments, exactly as the bill list shows it.
	Status          string  `json:"status"`
	Overdue         bool    `json:"overdue"`
	PaidAmount      int64   `json:"paidAmount"`
	RemainingAmount *int64  `json:"remainingAmount"`
	LastPaymentDate *string `json:"lastPaymentDate"`
	Notes           *string `json:"notes"`
	URL             string  `json:"url"`
	// UpdatedAt is the last change to the bill or to one of its allocations.
	UpdatedAt string `json:"updatedAt"`
}

type BillsQuery struct {
	Paging
	Status  []string `json:"status"`
	DueFrom *string  `json:"dueFrom"`
	DueTo   *string  `json:"dueTo"`
	// Q is free text over creditor, invoice number, message, notes, reference, IBAN and amount.
	Q *string `json:"q"`
}

func ParseBillsQuery(p *form.Parser) BillsQuery {
	q := BillsQuery{Paging: parsePaging(p)}
	if s := p.Maybe("status").Max(200).Ptr(); s != nil && p.OK() {
		parts := strings.Split(*s, ",")
		for i, part := range parts {
			part = js.Trim(part)
			parts[i] = part
			if !slices.Contains(bills.ListStatuses, part) {
				p.Fail("status."+js.Num(float64(i)), form.InvalidOption(bills.ListStatuses))
			}
		}
		if len(parts) > len(bills.ListStatuses) {
			p.Fail("status", "Too big: expected array to have <=6 items")
		}
		q.Status = parts
	}
	q.DueFrom, q.DueTo = dateParam(p, "dueFrom"), dateParam(p, "dueTo")
	q.Q = p.Maybe("q").Trim().Max(200).Ptr()
	return q
}

// allocationTimes is when each bill's allocations last changed (allocating a
// payment does not touch the bill row).
func allocationTimes(ctx context.Context, userID string) (map[string]db.Instant, error) {
	type row struct {
		BillID    string      `db:"bill_id"`
		UpdatedAt *db.Instant `db:"updated_at"`
	}
	rows, err := db.All[row](ctx, "SELECT bill_id, max(updated_at) AS updated_at FROM bill_allocations WHERE user_id = ? GROUP BY bill_id", userID)
	out := map[string]db.Instant{}
	for _, r := range rows {
		if r.UpdatedAt != nil {
			out[r.BillID] = *r.UpdatedAt
		}
	}
	return out, err
}

func billOf(v bills.WithStatus, allocated db.Instant, origin string) Bill {
	return Bill{
		ID: v.ID, Kind: v.Kind, CreditorName: v.CreditorName, Amount: v.Amount, Currency: v.Currency,
		IssueDate: v.IssueDate, DueDate: v.DueDate, InvoiceNumber: v.InvoiceNumber, Status: v.Status,
		Overdue: v.Overdue, PaidAmount: v.Settled, RemainingAmount: v.Remaining,
		LastPaymentDate: v.LastPaymentDate, Notes: v.Notes, URL: BillURL(origin, v.ID),
		UpdatedAt: max(db.Instant(v.UpdatedAt), allocated).ISO(),
	}
}

type BillListOptions struct {
	// Today is "" for the current day.
	Today              string                 `json:"today"`
	ReturnedFieldsOnly bool                   `json:"returnedFieldsOnly"`
	Visibility         *visibility.Visibility `json:"visibility"`
}

// ListBills is bills by due date (earliest first, undated last). Status is
// computed in code, so filtering is too.
func ListBills(ctx context.Context, userID string, q BillsQuery, origin string, opts BillListOptions) (Page[Bill], error) {
	var none Page[Bill]
	if opts.Today == "" {
		opts.Today = clock.Today()
	}
	hidden := HiddenOf(opts.Visibility)
	search := ""
	if q.Q != nil {
		search = *q.Q
	}
	if search != "" && !bills.TextSearchable(hidden, opts.ReturnedFieldsOnly) {
		return none, refuseSearch()
	}
	views, err := bills.Views(ctx, userID, opts.Today)
	if err != nil {
		return none, err
	}
	times, err := allocationTimes(ctx, userID)
	if err != nil {
		return none, err
	}
	if search != "" {
		views = bills.Filter(views, bills.ListFilter{Q: search, Status: "all"}, bills.FilterOptions{ReturnedFieldsOnly: opts.ReturnedFieldsOnly, Hidden: hidden})
	}
	items := []Bill{}
	for _, v := range views {
		if q.Status != nil && !slices.ContainsFunc(q.Status, func(s string) bool { return bills.MatchesStatus(v, s) }) {
			continue
		}
		if (q.DueFrom != nil || q.DueTo != nil) && (v.DueDate == nil ||
			q.DueFrom != nil && *v.DueDate < *q.DueFrom || q.DueTo != nil && *v.DueDate > *q.DueTo) {
			continue
		}
		if q.since(max(db.Instant(v.UpdatedAt), times[v.ID])) {
			items = append(items, billOf(v, times[v.ID], origin))
		}
	}
	return PageInMemory(items, func(b Bill) Key { return Key{optional(b.DueDate), b.ID} }, 2, deref(q.Limit), q.Cursor)
}

// GetBill is one bill of the user; today is "" for the current day.
func GetBill(ctx context.Context, userID, id, origin, today string) (Bill, error) {
	var none Bill
	owned, err := db.First[string](ctx, "SELECT id FROM bills WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return none, err
	}
	if owned == nil {
		return none, notFound("Bill")
	}
	if today == "" {
		today = clock.Today()
	}
	view, err := bills.ViewOf(ctx, userID, id, today)
	if err != nil {
		return none, err
	}
	times, err := allocationTimes(ctx, userID)
	if err != nil {
		return none, err
	}
	return billOf(view, times[id], origin), nil
}
