package dashboard

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"dashboard.dashboard":                     Load,
		"dashboard/accounts.accountBalances":      AccountBalances,
		"dashboard/accounts.balanceTotals":        BalanceTotals,
		"dashboard/accounts.lastImports":          LastImports,
		"dashboard/bills.billsSummary":            BillsSummary,
		"dashboard/bills.overdueBillCount":        OverdueBillCount,
		"dashboard/bills.unmatchedTransactions":   UnmatchedTransactions,
		"dashboard/invested.investedTotals":       InvestedTotals,
		"dashboard/liquidity.computeLiquidity":    ComputeLiquidity,
		"dashboard/liquidity.liquidity":           Liquidity,
		"dashboard/liquidity.withdrawnThisPeriod": WithdrawnThisPeriod,
		"dashboard/net-worth.earliestDataDate":    EarliestDataDate,
		"dashboard/net-worth.netWorthSeries":      NetWorthSeries,
		"dashboard/range.parseRange":              ParseRange,
		"dashboard/range.rangeWindow":             RangeWindow,
	}, nil)
}
