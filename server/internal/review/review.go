// Package review is the year in review: income, expenses and where the money went.
package review

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

const (
	TopCounterparties = 8
	TopTransactions   = 5
	TopChanges        = 8
)

// ParseYear reads a calendar year the review can cover: not in the future.
func ParseYear(value, today string) (int, bool) {
	n, err := strconv.ParseFloat(js.Trim(value), 64)
	current, _ := strconv.Atoi(today[:4])
	if err != nil || n != float64(int(n)) || n < 1900 || int(n) > current {
		return 0, false
	}
	return int(n), true
}

type CategoryChange struct {
	// CategoryID is nil for uncategorized transactions.
	CategoryID *string `json:"categoryId"`
	Name       string  `json:"name"`
	Color      *string `json:"color"`
	// Side is "income" or "expense".
	Side     string `json:"side"`
	Amount   int64  `json:"amount"`
	Previous int64  `json:"previous"`
	Change   int64  `json:"change"`
	// ChangePct is Change / Previous; nil when there was nothing to compare against.
	ChangePct *float64 `json:"changePct"`
}

type CounterpartySpend struct {
	Name  string `json:"name"`
	Spent int64  `json:"spent"`
	Count int    `json:"count"`
}

type LargeTransaction struct {
	ID          string `json:"id"`
	BookingDate string `json:"bookingDate"`
	// Amount is signed.
	Amount       int64   `json:"amount"`
	Counterparty *string `json:"counterparty"`
	CategoryName *string `json:"categoryName"`
}

type MonthFlow struct {
	Month    string `json:"month"`
	Income   int64  `json:"income"`
	Expenses int64  `json:"expenses"`
}

type NetWorthChange struct {
	Start  int64 `json:"start"`
	End    int64 `json:"end"`
	Change int64 `json:"change"`
}

type CurrencyReview struct {
	Currency string `json:"currency"`
	Income   int64  `json:"income"`
	Expenses int64  `json:"expenses"`
	Net      int64  `json:"net"`
	// SavingsRate is net / income, nil without income.
	SavingsRate *float64 `json:"savingsRate"`
	// NetWorth is the balance on the last day of the previous year against the end of the period; nil without accounts.
	NetWorth *NetWorthChange `json:"netWorth"`
	// HasPreviousYear is false when the previous year has no transactions in this currency.
	HasPreviousYear bool        `json:"hasPreviousYear"`
	Sankey          SankeyGraph `json:"sankey"`
	// Changes are the biggest year-over-year movements by absolute change; empty without a previous year.
	Changes         []CategoryChange    `json:"changes"`
	Counterparties  []CounterpartySpend `json:"counterparties"`
	LargestExpenses []LargeTransaction  `json:"largestExpenses"`
	LargestIncome   []LargeTransaction  `json:"largestIncome"`
	Months          []MonthFlow         `json:"months"`
}

type Report struct {
	Year int    `json:"year"`
	From string `json:"from"`
	To   string `json:"to"`
	// Partial: the year is not over yet.
	Partial bool `json:"partial"`
	// ExcludedTransfers counts the transactions between the user's own accounts that were left out.
	ExcludedTransfers int              `json:"excludedTransfers"`
	Currencies        []CurrencyReview `json:"currencies"`
}

type category struct {
	ID       string  `db:"id"`
	Name     string  `db:"name"`
	ParentID *string `db:"parent_id"`
	Kind     string  `db:"kind"`
	Color    *string `db:"color"`
}

type row struct {
	transfers.TransferRow
	BookingDate      string  `db:"booking_date"`
	CounterpartyName *string `db:"counterparty_name"`
	CategoryID       *string `db:"category_id"`
}

type classified struct {
	row      row
	currency string
	side     string
	// flow is the contribution to the side's total: a refund on an expense category is negative spending.
	flow     int64
	key      string
	top, own *category
}

type bucket struct {
	categoryID *string
	name       string
	color      *string
	side       string
	amount     int64
}

// buckets keeps the order categories first appear in, which ties keep.
type buckets struct {
	keys []string
	byID map[string]*bucket
}

func bucketsOf(list []classified) buckets {
	out := buckets{byID: map[string]*bucket{}}
	for _, c := range list {
		b := out.byID[c.key]
		if b == nil {
			b = &bucket{name: "Uncategorized", side: c.side}
			if c.top != nil {
				b.categoryID, b.name, b.color = &c.top.ID, c.top.Name, c.top.Color
			}
			out.byID[c.key], out.keys = b, append(out.keys, c.key)
		}
		b.amount += c.flow
	}
	return out
}

func loadRows(ctx context.Context, userID, from, to string) ([]row, error) {
	return db.All[row](ctx, `SELECT id, account_id, booking_date, amount, currency, reference, counterparty_name, counterparty_iban, source, category_id
		FROM transactions WHERE user_id = ? AND booking_date >= ? AND booking_date <= ?`, userID, from, to)
}

// ReviewYears is the years with at least one transaction, newest first.
func ReviewYears(ctx context.Context, userID string) ([]int, error) {
	years, err := db.All[string](ctx, "SELECT DISTINCT substr(booking_date, 1, 4) FROM transactions WHERE user_id = ?", userID)
	out := make([]int, len(years))
	for i, y := range years {
		out[i], _ = strconv.Atoi(y)
	}
	slices.SortFunc(out, func(a, b int) int { return b - a })
	return out, err
}

// DefaultReviewYear is the last full year when it has data, otherwise the current year.
func DefaultReviewYear(today string, years []int) int {
	current, _ := strconv.Atoi(today[:4])
	if slices.Contains(years, current-1) {
		return current - 1
	}
	return current
}

type Options struct {
	Year  int    `json:"year"`
	Today string `json:"today"`
}

// YearReview is income, expenses and where the money went for a calendar year,
// per currency (account currency, no FX), compared with the year before.
//
// Archived accounts count: what they booked in the year happened in it (net
// worth counts them up to the day they were archived). Transfers between the
// user's own accounts are left out: rows in a linked transfer (paired or
// mirrored) and, for rows that are not linked, the heuristic of
// transfers.LoadTransferExclusion (counterparty IBAN of another own account, or
// a pillar 3a deposit reference); those without a counterparty IBAN or reference
// cannot be recognised. A transaction counts as income when it is positive and as
// an expense when it is negative, except that its category decides the side: a
// refund on an expense category reduces that expense. Subcategories roll up into
// their parent. A year that is still running covers January up to today.
func YearReview(ctx context.Context, userID string, opts Options) (*Report, error) {
	year, today := opts.Year, opts.Today
	from, yearEnd := fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-12-31", year)
	to := min(today, yearEnd)

	type account struct {
		ID       string `db:"id"`
		Currency string `db:"currency"`
	}
	own, err := db.All[account](ctx, "SELECT id, currency FROM accounts WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	currencyOf := map[string]string{}
	for _, a := range own {
		currencyOf[a.ID] = a.Currency
	}
	exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
	if err != nil {
		return nil, err
	}
	list, err := db.All[category](ctx, "SELECT id, name, parent_id, kind, color FROM categories WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	categories := map[string]*category{}
	for i := range list {
		categories[list[i].ID] = &list[i]
	}

	out := &Report{Year: year, From: from, To: to, Partial: to < yearEnd, Currencies: []CurrencyReview{}}
	splits, err := ledger.LoadSplits(ctx, userID, "t.booking_date >= ? AND t.booking_date <= ?", fmt.Sprintf("%d-01-01", year-1), to)
	if err != nil {
		return nil, err
	}
	// load is, per currency, the payments that count, each as its category parts with the rest first.
	load := func(from, to string, countExcluded bool) (map[string][][]classified, error) {
		rows, err := loadRows(ctx, userID, from, to)
		if err != nil {
			return nil, err
		}
		byCurrency := map[string][][]classified{}
		for _, r := range rows {
			currency, ok := currencyOf[r.AccountID]
			if !ok {
				continue
			}
			if exclusion.IsTransfer(r.TransferRow) {
				if countExcluded {
					out.ExcludedTransfers++
				}
				continue
			}
			var parts []classified
			for _, part := range ledger.CategoryParts(r.Amount, r.CategoryID, splits[r.ID]) {
				c := classified{row: r, currency: currency, side: "expense"}
				if part.CategoryID != nil {
					c.own = categories[*part.CategoryID]
				}
				c.top = c.own
				if c.own != nil && c.own.ParentID != nil && categories[*c.own.ParentID] != nil {
					c.top = categories[*c.own.ParentID]
				}
				if c.own != nil {
					c.side = c.own.Kind
				} else if r.Amount > 0 {
					c.side = "income"
				}
				c.flow = part.Amount
				if c.side == "expense" {
					c.flow = -part.Amount
				}
				c.key = c.side + "|"
				if c.top != nil {
					c.key += c.top.ID
				}
				parts = append(parts, c)
			}
			byCurrency[currency] = append(byCurrency[currency], parts)
		}
		return byCurrency, nil
	}
	current, err := load(from, to, true)
	if err != nil {
		return nil, err
	}
	previous, err := load(fmt.Sprintf("%d-01-01", year-1), fmt.Sprintf("%d-12-31", year-1), false)
	if err != nil {
		return nil, err
	}
	series, err := dashboard.NetWorthSeries(ctx, userID, dashboard.NetWorthOptions{
		From: fmt.Sprintf("%d-12-31", year-1), To: to, Step: dates.Month, Today: today})
	if err != nil {
		return nil, err
	}

	for _, currency := range jsonx.SortedKeys(current) {
		r := reviewCurrency(year, current[currency], previous[currency])
		r.Currency = currency
		for _, s := range series {
			if s.Currency == currency && len(s.Points) > 0 {
				start, end := s.Points[0].Amount, s.Points[len(s.Points)-1].Amount
				r.NetWorth = &NetWorthChange{start, end, end - start}
			}
		}
		out.Currencies = append(out.Currencies, r)
	}
	return out, nil
}

func abs(v int64) int64 { return max(v, -v) }

func reviewCurrency(year int, payments, previous [][]classified) CurrencyReview {
	cur, prev := slices.Concat(payments...), slices.Concat(previous...)
	now, before := bucketsOf(cur), bucketsOf(prev)
	r := CurrencyReview{HasPreviousYear: len(prev) > 0, Changes: []CategoryChange{}, Counterparties: []CounterpartySpend{}}
	var income, expenses []SankeyItem
	for _, key := range now.keys {
		b := now.byID[key]
		item := SankeyItem{Key: "uncategorized", Label: b.name, Color: b.color, Amount: b.amount, Uncategorized: b.categoryID == nil}
		if b.categoryID != nil {
			item.Key = *b.categoryID
		}
		if b.side == "income" {
			r.Income += b.amount
			income = append(income, item)
		} else {
			r.Expenses += b.amount
			expenses = append(expenses, item)
		}
	}
	r.Net = r.Income - r.Expenses
	if r.Income > 0 {
		r.SavingsRate = new(float64(r.Net) / float64(r.Income))
	}
	r.Sankey = BuildSankeyGraph(income, expenses, SankeyOptions{})

	if r.HasPreviousYear {
		keys := now.keys
		for _, key := range before.keys {
			if now.byID[key] == nil {
				keys = append(keys, key)
			}
		}
		for _, key := range keys {
			c, p := now.byID[key], before.byID[key]
			base, amount, previous := c, int64(0), int64(0)
			if c != nil {
				amount = c.amount
			} else {
				base = p
			}
			if p != nil {
				previous = p.amount
			}
			if amount == 0 && previous == 0 {
				continue
			}
			change := CategoryChange{CategoryID: base.categoryID, Name: base.name, Color: base.color, Side: base.side,
				Amount: amount, Previous: previous, Change: amount - previous}
			if previous > 0 {
				change.ChangePct = new(float64(amount-previous) / float64(previous))
			}
			r.Changes = append(r.Changes, change)
		}
		slices.SortStableFunc(r.Changes, func(a, b CategoryChange) int {
			return cmp.Or(cmp.Compare(abs(b.Change), abs(a.Change)), js.Compare(a.Name, b.Name))
		})
		r.Changes = r.Changes[:min(len(r.Changes), TopChanges)]
	}

	spends := map[string]*CounterpartySpend{}
	order := []*CounterpartySpend{}
	for _, parts := range payments {
		if parts[0].row.CounterpartyName == nil {
			continue
		}
		name := js.Trim(*parts[0].row.CounterpartyName)
		var spent int64
		spending := false
		for _, c := range parts {
			if c.side == "expense" {
				spent, spending = spent+c.flow, true
			}
		}
		if name == "" || !spending {
			continue
		}
		key := js.Lower(name)
		s := spends[key]
		if s == nil {
			s = &CounterpartySpend{Name: name}
			spends[key], order = s, append(order, s)
		}
		s.Spent += spent
		s.Count++
	}
	slices.SortStableFunc(order, func(a, b *CounterpartySpend) int {
		return cmp.Or(cmp.Compare(b.Spent, a.Spent), js.Compare(a.Name, b.Name))
	})
	for _, s := range order {
		if s.Spent > 0 && len(r.Counterparties) < TopCounterparties {
			r.Counterparties = append(r.Counterparties, *s)
		}
	}

	whole := make([]classified, len(payments))
	for i, parts := range payments {
		whole[i] = parts[0]
	}
	r.LargestExpenses, r.LargestIncome = largest(whole, -1), largest(whole, 1)

	var in, out [12]int64
	for _, c := range cur {
		m, err := strconv.Atoi(c.row.BookingDate[5:7])
		if err != nil || m < 1 || m > 12 {
			continue
		}
		if c.side == "income" {
			in[m-1] += c.flow
		} else {
			out[m-1] += c.flow
		}
	}
	r.Months = make([]MonthFlow, 12)
	for i := range r.Months {
		r.Months[i] = MonthFlow{fmt.Sprintf("%d-%02d", year, i+1), in[i], out[i]}
	}
	return r
}

// largest is the biggest incoming (sign 1) or outgoing (-1) payments.
func largest(list []classified, sign int64) []LargeTransaction {
	var picked []classified
	for _, c := range list {
		if c.row.Amount*sign > 0 {
			picked = append(picked, c)
		}
	}
	slices.SortStableFunc(picked, func(a, b classified) int {
		return cmp.Or(cmp.Compare(sign*b.row.Amount, sign*a.row.Amount), cmp.Compare(a.row.BookingDate, b.row.BookingDate), js.Compare(a.row.ID, b.row.ID))
	})
	out := []LargeTransaction{}
	for _, c := range picked[:min(len(picked), TopTransactions)] {
		t := LargeTransaction{ID: c.row.ID, BookingDate: c.row.BookingDate, Amount: c.row.Amount, Counterparty: c.row.CounterpartyName}
		if c.own != nil {
			t.CategoryName = &c.own.Name
		}
		out = append(out, t)
	}
	return out
}
