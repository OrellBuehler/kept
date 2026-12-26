// Package pillarvalue values pillar 3a portfolios from the values entered by hand.
package pillarvalue

import (
	"cmp"
	"context"
	"slices"
	"sort"

	"github.com/OrellBuehler/kept/server/internal/db"
)

type Value struct {
	Date   string `json:"date"`
	Amount int64  `json:"amount"`
}

// Portfolio of one account.
type Portfolio struct {
	// ClosedOn: from this date on the portfolio no longer counts.
	ClosedOn *string `json:"closedOn"`
	Values   []Value `json:"values"`
}

// MakeAt is the value of the portfolios at the end of a date: per portfolio the
// newest value dated on or before it, 0 before the first value and from
// ClosedOn on.
func MakeAt(portfolios []Portfolio) func(date string) int64 {
	sorted := make([]Portfolio, len(portfolios))
	for i, p := range portfolios {
		values := slices.Clone(p.Values)
		slices.SortStableFunc(values, func(a, b Value) int { return cmp.Compare(a.Date, b.Date) })
		sorted[i] = Portfolio{p.ClosedOn, values}
	}
	return func(date string) int64 {
		var total int64
		for _, p := range sorted {
			if p.ClosedOn != nil && date >= *p.ClosedOn {
				continue
			}
			if n := sort.Search(len(p.Values), func(i int) bool { return p.Values[i].Date > date }); n > 0 {
				total += p.Values[n-1].Amount
			}
		}
		return total
	}
}

// Load returns the portfolio values of several accounts with one query.
// Accounts without values dated <= to are absent from the result.
func Load(ctx context.Context, userID string, accountIDs []string, to string) (map[string][]Portfolio, error) {
	out := map[string][]Portfolio{}
	if len(accountIDs) == 0 {
		return out, nil
	}
	type row struct {
		AccountID   string  `db:"account_id"`
		PortfolioID string  `db:"portfolio_id"`
		ClosedOn    *string `db:"closed_on"`
		Date        string  `db:"date"`
		Amount      int64   `db:"amount"`
	}
	rows, err := db.All[row](ctx, `SELECT p.account_id, v.portfolio_id, p.closed_on, v.date, v.amount
		FROM portfolio_values v JOIN portfolios p ON p.id = v.portfolio_id
		WHERE v.user_id = ? AND p.user_id = ? AND p.account_id IN (?) AND v.date <= ?`, userID, userID, accountIDs, to)
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	for _, r := range rows {
		i, ok := at[r.PortfolioID]
		if !ok {
			i = len(out[r.AccountID])
			at[r.PortfolioID] = i
			out[r.AccountID] = append(out[r.AccountID], Portfolio{ClosedOn: r.ClosedOn})
		}
		p := &out[r.AccountID][i]
		p.Values = append(p.Values, Value{r.Date, r.Amount})
	}
	return out, nil
}

// LatestDates is, per account with portfolio values, the newest value date up to today.
func LatestDates(ctx context.Context, userID string, accountIDs []string, today string) (map[string]string, error) {
	out := map[string]string{}
	if len(accountIDs) == 0 {
		return out, nil
	}
	type row struct {
		AccountID string `db:"account_id"`
		Date      string `db:"date"`
	}
	rows, err := db.All[row](ctx, `SELECT p.account_id, max(v.date) AS date FROM portfolio_values v JOIN portfolios p ON p.id = v.portfolio_id
		WHERE v.user_id = ? AND p.user_id = ? AND p.account_id IN (?) AND v.date <= ? GROUP BY p.account_id`, userID, userID, accountIDs, today)
	for _, r := range rows {
		out[r.AccountID] = r.Date
	}
	return out, err
}
