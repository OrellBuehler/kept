package dashboard

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

type BillTotal struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
}

type BillBucket struct {
	Count int `json:"count"`
	// Totals has one entry per currency with at least one bill in the bucket.
	Totals []BillTotal `json:"totals"`
	// OpenAmountCount is the bills without a fixed amount (they add 0 to the totals).
	OpenAmountCount int `json:"openAmountCount"`
}

type UpcomingBill struct {
	ID            string  `json:"id"`
	Kind          string  `json:"kind"`
	CreditorName  *string `json:"creditorName"`
	InvoiceNumber *string `json:"invoiceNumber"`
	Amount        *int64  `json:"amount"`
	// Remaining is what is still to pay (nil for open-amount bills).
	Remaining *int64  `json:"remaining"`
	Currency  string  `json:"currency"`
	DueDate   *string `json:"dueDate"`
	DueInDays *int64  `json:"dueInDays"`
}

type Bills struct {
	// Overdue is unpaid and past the due date; totals are the amounts still to pay.
	Overdue BillBucket `json:"overdue"`
	// DueSoon is unpaid and due within the next 14 days (not yet overdue).
	DueSoon BillBucket `json:"dueSoon"`
	// AwaitingRefund is overpaid invoices and unsettled credit notes; totals are the amounts to get back.
	AwaitingRefund BillBucket `json:"awaitingRefund"`
	// Upcoming is the next bills that are open and not overdue, earliest due date first (undated last).
	Upcoming []UpcomingBill `json:"upcoming"`
	// UnmatchedSuggestions counts suggested bill/payment pairs waiting for confirmation.
	UnmatchedSuggestions int `json:"unmatchedSuggestions"`
}

const UpcomingLimit = 5

func deref(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func bucketOf(list []bills.WithStatus, refund bool) BillBucket {
	sums := map[string]int64{}
	open := 0
	for _, b := range list {
		amount := deref(b.Remaining)
		if refund && b.Status == "overpaid" {
			amount = 0
			if b.Amount != nil {
				amount = max(0, b.Settled-*b.Amount)
			}
		}
		if b.Amount == nil {
			open++
		}
		sums[b.Currency] += amount
	}
	totals := []BillTotal{}
	for _, currency := range jsonx.SortedKeys(sums) {
		totals = append(totals, BillTotal{currency, sums[currency]})
	}
	return BillBucket{len(list), totals, open}
}

func BillsSummary(ctx context.Context, userID, today string) (*Bills, error) {
	views, err := bills.Views(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	groups := bills.Group(views, today)
	next := slices.Concat(groups.DueSoon, groups.OpenOther)
	slices.SortStableFunc(next, func(a, b bills.WithStatus) int {
		switch {
		case a.DueDate == nil && b.DueDate == nil:
			return cmp.Compare(a.ID, b.ID)
		case a.DueDate == nil:
			return 1
		case b.DueDate == nil:
			return -1
		}
		return cmp.Or(js.Compare(*a.DueDate, *b.DueDate), cmp.Compare(a.ID, b.ID))
	})
	upcoming := []UpcomingBill{}
	for _, b := range next[:min(len(next), UpcomingLimit)] {
		upcoming = append(upcoming, UpcomingBill{b.ID, b.Kind, b.CreditorName, b.InvoiceNumber, b.Amount, b.Remaining, b.Currency, b.DueDate, b.DueInDays})
	}
	suggestions, err := bills.GetSuggestions(ctx, userID, bills.SuggestionOptions{})
	if err != nil {
		return nil, err
	}
	return &Bills{
		Overdue:              bucketOf(groups.Overdue, false),
		DueSoon:              bucketOf(groups.DueSoon, false),
		AwaitingRefund:       bucketOf(groups.AwaitingRefund, true),
		Upcoming:             upcoming,
		UnmatchedSuggestions: len(suggestions),
	}, nil
}

// OverdueBillCount is the number of overdue bills (for the navigation badge).
func OverdueBillCount(ctx context.Context, userID, today string) (int, error) {
	views, err := bills.Views(ctx, userID, today)
	n := 0
	for _, b := range views {
		if b.Overdue {
			n++
		}
	}
	return n, err
}

type UnmatchedHint struct {
	Days int `json:"days"`
	// Count is outgoing payments with a QRR/SCOR reference that no bill is allocated to.
	Count int `json:"count"`
}

type UnmatchedOptions struct {
	// Days defaults to 60.
	Days  *int   `json:"days"`
	Today string `json:"today"`
}

// UnmatchedTransactions counts the outgoing payments of the last days (up to
// today) on non-archived accounts that carry a QRR/SCOR reference but are not
// allocated to any bill: likely bills that were never recorded.
func UnmatchedTransactions(ctx context.Context, userID string, opts UnmatchedOptions) (UnmatchedHint, error) {
	days := 60
	if opts.Days != nil {
		days = *opts.Days
	}
	n, err := db.Value[int](ctx, `SELECT count(*) FROM transactions t JOIN accounts a ON a.id = t.account_id
		WHERE t.user_id = ? AND a.archived = ? AND t.source <> 'mirror' AND t.amount < 0 AND t.reference_type IS NOT NULL
		AND t.booking_date >= ? AND t.booking_date <= ?
		AND NOT EXISTS (SELECT 1 FROM bill_allocations b WHERE b.transaction_id = t.id AND b.user_id = ?)`,
		userID, false, dates.AddDays(opts.Today, -days), opts.Today, userID)
	return UnmatchedHint{days, n}, err
}
