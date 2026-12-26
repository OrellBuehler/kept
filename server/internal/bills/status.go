package bills

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	DueSoonDays      = 14
	RecentlyPaidDays = 30
)

// WithStatus is a bill with what its current allocations say about it.
type WithStatus struct {
	View
	Status string `json:"status"`
	// Settled is the sum of the allocations in the bill's direction.
	Settled int64 `json:"settled"`
	// Remaining is nil for open-amount bills; otherwise max(0, amount - settled).
	Remaining *int64 `json:"remaining"`
	// Overdue: due before today and still unpaid.
	Overdue bool `json:"overdue"`
	// DueInDays is from today to the due date (negative when past); nil without a due date.
	DueInDays *int64 `json:"dueInDays"`
	// LastPaymentDate is the latest booking date among the allocated transactions.
	LastPaymentDate *string `json:"lastPaymentDate"`
	AllocationCount int     `json:"allocationCount"`
}

type Groups struct {
	Overdue        []WithStatus `json:"overdue"`
	DueSoon        []WithStatus `json:"dueSoon"`
	AwaitingRefund []WithStatus `json:"awaitingRefund"`
	OpenOther      []WithStatus `json:"openOther"`
	RecentlyPaid   []WithStatus `json:"recentlyPaid"`
	Cancelled      []WithStatus `json:"cancelled"`
}

type Counts struct {
	Overdue        int `json:"overdue"`
	DueSoon        int `json:"dueSoon"`
	AwaitingRefund int `json:"awaitingRefund"`
	OpenOther      int `json:"openOther"`
	RecentlyPaid   int `json:"recentlyPaid"`
	Cancelled      int `json:"cancelled"`
	// Paid bills of any age.
	Paid  int `json:"paid"`
	Total int `json:"total"`
}

// DaysBetween is the number of days from one date to another.
func DaysBetween(from, to string) int { return dates.Between(from, to) }

type allocationRow struct {
	Allocation
	BookingDate string `db:"booking_date"`
}

func loadAllocationRows(ctx context.Context, userID, billID string) ([]allocationRow, error) {
	q := "SELECT ba.bill_id, ba.transaction_id, ba.amount, t.booking_date FROM bill_allocations ba JOIN transactions t ON t.id = ba.transaction_id WHERE ba.user_id = ?"
	args := []any{userID}
	if billID != "" {
		q += " AND ba.bill_id = ?"
		args = append(args, billID)
	}
	type row struct {
		BillID        string `db:"bill_id"`
		TransactionID string `db:"transaction_id"`
		Amount        int64  `db:"amount"`
		BookingDate   string `db:"booking_date"`
	}
	rows, err := db.All[row](ctx, q, args...)
	out := make([]allocationRow, len(rows))
	for i, r := range rows {
		out[i] = allocationRow{Allocation{r.BillID, r.TransactionID, r.Amount}, r.BookingDate}
	}
	return out, err
}

func withStatus(bill View, mine []allocationRow, today string) WithStatus {
	allocations := make([]Allocation, len(mine))
	var last *string
	for i, a := range mine {
		allocations[i] = a.Allocation
		if last == nil || a.BookingDate > *last {
			last = new(a.BookingDate)
		}
	}
	r := ComputeStatus(ToMatchBill(bill), allocations)
	out := WithStatus{View: bill, Status: r.Status, Settled: r.Settled, Remaining: r.Remaining,
		Overdue: IsOverdue(bill.DueDate, r.Status, today), LastPaymentDate: last, AllocationCount: len(mine)}
	if bill.DueDate != nil {
		out.DueInDays = new(int64(DaysBetween(today, *bill.DueDate)))
	}
	return out
}

// Views is every bill of the user with its status, which is always derived from
// the current allocations, never stored.
func Views(ctx context.Context, userID, today string) ([]WithStatus, error) {
	allocations, err := loadAllocationRows(ctx, userID, "")
	if err != nil {
		return nil, err
	}
	list, err := List(ctx, userID)
	if err != nil {
		return nil, err
	}
	byBill := map[string][]allocationRow{}
	for _, a := range allocations {
		byBill[a.BillID] = append(byBill[a.BillID], a)
	}
	out := make([]WithStatus, len(list))
	for i, b := range list {
		out[i] = withStatus(b, byBill[b.ID], today)
	}
	return out, nil
}

// ViewOf is one bill with its status.
func ViewOf(ctx context.Context, userID, id, today string) (WithStatus, error) {
	bill, err := Get(ctx, userID, id)
	if err != nil {
		return WithStatus{}, err
	}
	rows, err := loadAllocationRows(ctx, userID, id)
	if err != nil {
		return WithStatus{}, err
	}
	return withStatus(bill, rows, today), nil
}

func byDue(a, b WithStatus) int {
	return cmp.Or(compareDue(a.DueDate, b.DueDate), cmp.Compare(a.ID, b.ID))
}

// OpenDue is the invoices still to pay that have a due date, soonest first: what
// reminders and calendars show.
func OpenDue(views []WithStatus) []WithStatus {
	out := []WithStatus{}
	for _, b := range views {
		if b.Kind == "invoice" && (b.Status == "open" || b.Status == "partially_paid") && b.DueDate != nil {
			out = append(out, b)
		}
	}
	slices.SortStableFunc(out, byDue)
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Group puts every bill into exactly one group; paid bills older than 30 days are in none.
func Group(views []WithStatus, today string) Groups {
	g := Groups{[]WithStatus{}, []WithStatus{}, []WithStatus{}, []WithStatus{}, []WithStatus{}, []WithStatus{}}
	for _, v := range views {
		switch {
		case v.Status == "cancelled":
			g.Cancelled = append(g.Cancelled, v)
		case v.Status == "credit_due" || v.Status == "overpaid" && v.Kind == "invoice":
			g.AwaitingRefund = append(g.AwaitingRefund, v)
		case v.Overdue:
			g.Overdue = append(g.Overdue, v)
		case v.Status == "open" || v.Status == "partially_paid":
			if v.DueInDays != nil && *v.DueInDays <= DueSoonDays {
				g.DueSoon = append(g.DueSoon, v)
			} else {
				g.OpenOther = append(g.OpenOther, v)
			}
		case v.Status == "paid":
			if v.LastPaymentDate != nil && DaysBetween(*v.LastPaymentDate, today) <= RecentlyPaidDays {
				g.RecentlyPaid = append(g.RecentlyPaid, v)
			}
		default:
			g.OpenOther = append(g.OpenOther, v)
		}
	}
	slices.SortStableFunc(g.Overdue, byDue)
	slices.SortStableFunc(g.DueSoon, byDue)
	slices.SortStableFunc(g.OpenOther, byDue)
	slices.SortStableFunc(g.AwaitingRefund, byDue)
	slices.SortStableFunc(g.RecentlyPaid, func(a, b WithStatus) int {
		return js.Compare(deref(b.LastPaymentDate), deref(a.LastPaymentDate))
	})
	slices.SortStableFunc(g.Cancelled, func(a, b WithStatus) int { return cmp.Compare(b.CreatedAt, a.CreatedAt) })
	return g
}

func Count(views []WithStatus, g Groups) Counts {
	paid := 0
	for _, v := range views {
		if v.Status == "paid" {
			paid++
		}
	}
	return Counts{Overdue: len(g.Overdue), DueSoon: len(g.DueSoon), AwaitingRefund: len(g.AwaitingRefund),
		OpenOther: len(g.OpenOther), RecentlyPaid: len(g.RecentlyPaid), Cancelled: len(g.Cancelled),
		Paid: paid, Total: len(views)}
}
