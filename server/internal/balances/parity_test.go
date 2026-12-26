package balances

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func orToday(p *string) string {
	if p == nil {
		return clock.Today()
	}
	return *p
}

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"ledger/balances.accountBalanceAt": CashOn,
		"ledger/balances.accountValue": func(ctx context.Context, u, a string, today *string) (AccountValue, error) {
			return ValueOf(ctx, u, a, orToday(today))
		},
		"ledger/balances.balanceAt":       func(in Input, date string) int64 { return MakeAt(in)(date) },
		"ledger/balances.balanceSeries":   Series,
		"ledger/balances.balanceSeriesOf": SeriesOf,
		"ledger/balances.cashBalanceAt":   CashAt,
		"ledger/balances.cashMovesOf":     CashMovesOf,
		"ledger/balances.ledgerMoves":     LedgerMoves,
		"ledger/balances.currentBalance": func(ctx context.Context, u, a string, today *string) (int64, error) {
			return Current(ctx, u, a, orToday(today))
		},
		"ledger/balances.currentBalances": func(ctx context.Context, u string, a []Account, today *string) (map[string]int64, error) {
			return CurrentTotals(ctx, u, a, orToday(today))
		},
		"ledger/balances.currentValues": func(ctx context.Context, u string, a []Account, today *string) (map[string]CurrentValue, error) {
			return CurrentValues(ctx, u, a, orToday(today))
		},
		"ledger/balances.portfolioOnlyAccounts": PortfolioOnlyAccounts,
	}, parity.Skip{
		"ledger/balances.localToday":  "clock.Today",
		"ledger/balances.seriesDates": "tested in dates",
	})
}
