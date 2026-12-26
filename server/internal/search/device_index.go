package search

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	IndexPayeeMonths = 24
	IndexPayeeLimit  = 1000
	IndexBillLimit   = 500
)

type IndexPayee struct {
	Name     string `db:"name" json:"name"`
	Count    int64  `db:"count" json:"count"`
	LastDate string `db:"last_date" json:"lastDate"`
}

type IndexBill struct {
	ID            string  `json:"id"`
	CreditorName  *string `json:"creditorName"`
	InvoiceNumber *string `json:"invoiceNumber"`
	DueDate       *string `json:"dueDate"`
	Settled       bool    `json:"settled"`
}

// Index is the names a phone puts into its own search index. Names, numbers and
// dates only: no amounts, IBANs, references or descriptions.
type Index struct {
	Payees []IndexPayee `json:"payees"`
	Bills  []IndexBill  `json:"bills"`
}

func indexPayees(ctx context.Context, userID, since string) ([]IndexPayee, error) {
	rows, err := db.All[IndexPayee](ctx, `SELECT counterparty_name AS name, count(*) AS count, max(booking_date) AS last_date FROM transactions
		WHERE user_id = ? AND counterparty_name IS NOT NULL AND booking_date >= ? GROUP BY counterparty_name`, userID, since)
	if err != nil {
		return nil, err
	}
	// Merged here: SQLite's lower() folds ASCII only.
	for i := range rows {
		rows[i].Name = js.Trim(rows[i].Name)
	}
	// The latest spelling names the payee.
	slices.SortStableFunc(rows, func(a, b IndexPayee) int {
		return cmp.Or(cmp.Compare(b.LastDate, a.LastDate), cmp.Compare(a.Name, b.Name))
	})
	type payee struct {
		key string
		IndexPayee
	}
	var merged []payee
	at := map[string]int{}
	for _, r := range rows {
		if r.Name == "" {
			continue
		}
		key := js.Lower(r.Name)
		if i, ok := at[key]; ok {
			merged[i].Count += r.Count
			continue
		}
		at[key] = len(merged)
		merged = append(merged, payee{key, r})
	}
	slices.SortStableFunc(merged, func(a, b payee) int {
		return cmp.Or(cmp.Compare(b.LastDate, a.LastDate), cmp.Compare(a.key, b.key))
	})
	out := make([]IndexPayee, min(len(merged), IndexPayeeLimit))
	for i := range out {
		out[i] = merged[i].IndexPayee
	}
	return out, nil
}

func DeviceIndex(ctx context.Context, userID, today string) (*Index, error) {
	payees, err := indexPayees(ctx, userID, dates.AddMonths(today, -IndexPayeeMonths))
	if err != nil {
		return nil, err
	}
	views, err := bills.Views(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	out := &Index{Payees: payees, Bills: []IndexBill{}}
	for _, b := range views {
		if b.Status != "cancelled" && len(out.Bills) < IndexBillLimit {
			out.Bills = append(out.Bills, IndexBill{b.ID, b.CreditorName, b.InvoiceNumber, b.DueDate, b.Status != "open" && b.Status != "partially_paid"})
		}
	}
	return out, nil
}
