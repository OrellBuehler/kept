// Package dashboard holds the aggregate queries of the dashboard.
package dashboard

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

type CurrencyMonthTotals struct {
	Currency string `json:"currency"`
	Income   int64  `json:"income"`
	// Expenses is a positive number.
	Expenses int64 `json:"expenses"`
	// Net is Income - Expenses.
	Net int64 `json:"net"`
}

type Month struct {
	Month         string `json:"month"`
	PreviousMonth string `json:"previousMonth"`
	// Totals and PreviousTotals have the same currencies in the same order
	// (zeros where a month has none).
	Totals         []CurrencyMonthTotals `json:"totals"`
	PreviousTotals []CurrencyMonthTotals `json:"previousTotals"`
}

type MonthOptions struct {
	// Month is YYYY-MM.
	Month string `json:"month"`
	// Basis is "total" (the default) or "share".
	Basis string `json:"basis"`
}

// MonthSummary is income and expenses of a month, per currency, plus the
// previous month for comparison. Archived accounts count: their payments
// happened.
//
// Transfers between the user's own accounts are excluded: rows in a linked
// transfer (paired or mirrored), and, for rows that are not linked, the
// heuristic of transfers.LoadTransferExclusion (counterparty IBAN of another own
// account, or a pillar 3a deposit reference). Transfers whose counterparty
// carries no IBAN and were not linked cannot be recognised and count as income
// or expense. With basis "share" every transaction is scaled by the ownership
// share of its account (rounded per transaction); the transfer check is
// unchanged. Amounts are bucketed by the account's currency (as in net worth).
// Income is the sum of positive amounts, expenses the sum of negative ones
// (reversals are not netted against the original).
func MonthSummary(ctx context.Context, userID string, opts MonthOptions) (*Month, error) {
	month, previous := opts.Month, dates.PreviousMonth(opts.Month)
	type account struct {
		ID       string `db:"id"`
		Currency string `db:"currency"`
		ShareBps int64  `db:"share_bps"`
	}
	own, err := db.All[account](ctx, "SELECT id, currency, share_bps FROM accounts WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	accounts := map[string]account{}
	for _, a := range own {
		accounts[a.ID] = a
	}
	exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
	if err != nil {
		return nil, err
	}
	type row struct {
		transfers.TransferRow
		BookingDate string `db:"booking_date"`
	}
	first, _ := dates.MonthBounds(previous)
	_, last := dates.MonthBounds(month)
	rows, err := db.All[row](ctx, `SELECT id, account_id, booking_date, amount, currency, reference, counterparty_iban, source
		FROM transactions WHERE user_id = ? AND booking_date >= ? AND booking_date <= ?`, userID, first, last)
	if err != nil {
		return nil, err
	}

	type bucket struct{ month, currency string }
	sums := map[bucket]CurrencyMonthTotals{}
	currencies := []string{}
	for _, t := range rows {
		a, ok := accounts[t.AccountID]
		if !ok || exclusion.IsTransfer(t.TransferRow) {
			continue
		}
		if !slices.Contains(currencies, a.Currency) {
			currencies = append(currencies, a.Currency)
		}
		key := bucket{t.BookingDate[:7], a.Currency}
		sum := sums[key]
		amount := t.Amount
		if opts.Basis == "share" {
			amount = money.ShareOf(amount, a.ShareBps)
		}
		if amount > 0 {
			sum.Income += amount
		} else {
			sum.Expenses -= amount
		}
		sums[key] = sum
	}

	slices.Sort(currencies)
	totalsFor := func(m string) []CurrencyMonthTotals {
		out := []CurrencyMonthTotals{}
		for _, currency := range currencies {
			sum := sums[bucket{m, currency}]
			sum.Currency, sum.Net = currency, sum.Income-sum.Expenses
			out = append(out, sum)
		}
		return out
	}
	return &Month{month, previous, totalsFor(month), totalsFor(previous)}, nil
}

// HasSharedPayments reports whether a shared account, archived or not, has
// payments in the month or the one before.
func HasSharedPayments(ctx context.Context, userID, month string) (bool, error) {
	first, _ := dates.MonthBounds(dates.PreviousMonth(month))
	_, last := dates.MonthBounds(month)
	row, err := db.First[string](ctx, `SELECT t.id FROM transactions t JOIN accounts a ON a.id = t.account_id
		WHERE t.user_id = ? AND a.user_id = ? AND a.share_bps < 10000 AND t.booking_date >= ? AND t.booking_date <= ? LIMIT 1`,
		userID, userID, first, last)
	return row != nil, err
}
