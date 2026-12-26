package dashboard

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/balances"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/money"
)

type NetWorthPoint struct {
	Date   string `json:"date"`
	Amount int64  `json:"amount"`
}

type NetWorthCurrencySeries struct {
	Currency string          `json:"currency"`
	Points   []NetWorthPoint `json:"points"`
}

type NetWorthOptions struct {
	// From defaults to 12 months before To, To to Today, Step to "month".
	From string `json:"from"`
	To   string `json:"to"`
	Step string `json:"step"`
	// Basis "share" counts each account at its ownership share.
	Basis string `json:"basis"`
	Today string `json:"today"`
}

// NetWorthSeries sums the balances of all accounts at each point, per currency
// (no FX). An archived account counts up to the day it was archived and 0 from
// then on. Each account is valued as balances describes it. Currencies are
// sorted alphabetically; every series has the same dates.
func NetWorthSeries(ctx context.Context, userID string, opts NetWorthOptions) ([]NetWorthCurrencySeries, error) {
	// Accounts, transactions, snapshots, trades and portfolios are separate
	// reads; they must see one state or the sums can include a half-done change.
	return db.ReadSnapshotValue(ctx, func(ctx context.Context) ([]NetWorthCurrencySeries, error) {
		to := opts.To
		if to == "" {
			to = opts.Today
		}
		from := opts.From
		if from == "" {
			from = dates.AddMonths(to, -12)
		}
		step := opts.Step
		if step == "" {
			step = dates.Month
		}
		points, err := dates.Steps(from, to, step)
		if err != nil {
			return nil, err
		}

		type account struct {
			balances.Account
			Currency   string      `db:"currency"`
			ShareBps   int64       `db:"share_bps"`
			Archived   bool        `db:"archived"`
			ArchivedAt *db.Instant `db:"archived_at"`
		}
		all, err := db.All[account](ctx, "SELECT id, currency, share_bps, opening_balance, opening_date, trades_move_cash, archived, archived_at FROM accounts WHERE user_id = ?", userID)
		if err != nil {
			return nil, err
		}
		counted := make([]account, 0, len(all))
		list := make([]balances.Account, 0, len(all))
		for _, a := range all {
			// An archived account without a timestamp has no known past: leave it out.
			if a.Archived && a.ArchivedAt == nil {
				continue
			}
			counted, list = append(counted, a), append(list, a.Account)
		}
		inputs, err := balances.LoadInputs(ctx, userID, list, to)
		if err != nil {
			return nil, err
		}

		sums := map[string][]int64{}
		for _, a := range counted {
			at := balances.MakeAt(inputs[a.ID])
			sum := sums[a.Currency]
			if sum == nil {
				sum = make([]int64, len(points))
				sums[a.Currency] = sum
			}
			archivedFrom := ""
			if a.ArchivedAt != nil {
				archivedFrom = dates.Format(a.ArchivedAt.Time())
			}
			for i, date := range points {
				if archivedFrom != "" && date >= archivedFrom {
					break
				}
				balance := at(date)
				if opts.Basis == "share" {
					balance = money.ShareOf(balance, a.ShareBps)
				}
				sum[i] += balance
			}
		}
		out := []NetWorthCurrencySeries{}
		for _, currency := range jsonx.SortedKeys(sums) {
			series := make([]NetWorthPoint, len(points))
			for i, date := range points {
				series[i] = NetWorthPoint{date, sums[currency][i]}
			}
			out = append(out, NetWorthCurrencySeries{currency, series})
		}
		return out, nil
	})
}

// EarliestDataDate is the first date with any data on an account the series
// includes (not archived, or archived with a known time), or nil without data.
func EarliestDataDate(ctx context.Context, userID string) (*string, error) {
	const counted = " WHERE x.user_id = ? AND (a.archived = ? OR a.archived_at IS NOT NULL)"
	var earliest *string
	for _, q := range []string{
		"SELECT min(x.booking_date) FROM transactions x JOIN accounts a ON a.id = x.account_id" + counted,
		"SELECT min(x.date) FROM balance_snapshots x JOIN accounts a ON a.id = x.account_id" + counted,
		"SELECT min(x.date) FROM trades x JOIN accounts a ON a.id = x.account_id" + counted,
		"SELECT min(x.date) FROM portfolio_values x JOIN portfolios p ON p.id = x.portfolio_id JOIN accounts a ON a.id = p.account_id" + counted,
		"SELECT min(x.opening_date) FROM accounts x JOIN accounts a ON a.id = x.id" + counted,
	} {
		d, err := db.Value[*string](ctx, q, userID, false)
		if err != nil {
			return nil, err
		}
		if d != nil && (earliest == nil || *d < *earliest) {
			earliest = d
		}
	}
	return earliest, nil
}
