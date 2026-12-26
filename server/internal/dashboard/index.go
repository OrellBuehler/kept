package dashboard

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/db"
)

type NetWorth struct {
	Window
	// Series counts every account at 100%.
	Series []NetWorthCurrencySeries `json:"series"`
	// ShareSeries counts every account at its ownership share; nil without shared accounts.
	ShareSeries *[]NetWorthCurrencySeries `json:"shareSeries"`
	// Totals is the current total per currency (the sum of the accounts).
	Totals []CurrencyTotal `json:"totals"`
}

type Dashboard struct {
	Today string `json:"today"`
	Range string `json:"range"`
	// HasShared: an account with an ownership share below 100% is active, or has
	// payments this or last month.
	HasShared bool             `json:"hasShared"`
	NetWorth  NetWorth         `json:"netWorth"`
	Accounts  []AccountBalance `json:"accounts"`
	// Liquidity is money available now and behind notice periods, per currency.
	Liquidity []CurrencyLiquidity `json:"liquidity"`
	// Invested is the securities holdings per currency; empty without holdings.
	Invested []InvestedTotal `json:"invested"`
	// Month is income and expenses with every transaction at 100%.
	Month *Month `json:"month"`
	// ShareMonth is the same month at the ownership share; nil without shared accounts.
	ShareMonth *Month `json:"shareMonth"`
	// Spending is by category at the ownership share (the total without shared accounts).
	Spending *budgets.SpendingSummary `json:"spending"`
	// SpendingTotal is at 100%; nil without shared accounts.
	SpendingTotal *budgets.SpendingSummary `json:"spendingTotal"`
	Bills         *Bills                   `json:"bills"`
	Unmatched     UnmatchedHint            `json:"unmatched"`
	Imports       []LastImport             `json:"imports"`
	// StaleAccounts counts the accounts whose data is stale.
	StaleAccounts int `json:"staleAccounts"`
	OverdueBills  int `json:"overdueBills"`
}

type Options struct {
	Range string `json:"range"`
}

// Load is everything the dashboard shows. Every figure comes from one state of
// the database, so the net worth, the accounts and the month summary agree with
// each other.
func Load(ctx context.Context, userID, today string, opts Options) (*Dashboard, error) {
	return db.ReadSnapshotValue(ctx, func(ctx context.Context) (*Dashboard, error) {
		out := &Dashboard{Today: today, Range: ParseRange(opts.Range)}
		var err error
		earliest := ""
		if out.Range == "all" {
			first, err := EarliestDataDate(ctx, userID)
			if err != nil {
				return nil, err
			}
			if first != nil {
				earliest = *first
			}
		}
		out.NetWorth.Window = RangeWindow(out.Range, today, earliest)
		if out.Accounts, err = AccountBalances(ctx, userID, today); err != nil {
			return nil, err
		}
		if out.Bills, err = BillsSummary(ctx, userID, today); err != nil {
			return nil, err
		}
		month := today[:7]
		out.HasShared = slices.ContainsFunc(out.Accounts, func(a AccountBalance) bool { return a.ShareBps < 10_000 })
		if !out.HasShared {
			if out.HasShared, err = HasSharedPayments(ctx, userID, month); err != nil {
				return nil, err
			}
		}
		w := out.NetWorth.Window
		series := NetWorthOptions{From: w.From, To: w.To, Step: w.Step, Today: today}
		if out.NetWorth.Series, err = NetWorthSeries(ctx, userID, series); err != nil {
			return nil, err
		}
		if out.HasShared {
			series.Basis = "share"
			shared, err := NetWorthSeries(ctx, userID, series)
			if err != nil {
				return nil, err
			}
			out.NetWorth.ShareSeries = &shared
		}
		out.NetWorth.Totals = BalanceTotals(out.Accounts)
		if out.Liquidity, err = Liquidity(ctx, userID, today, out.Accounts, nil); err != nil {
			return nil, err
		}
		out.Invested = InvestedTotals(out.Accounts)
		if out.Month, err = MonthSummary(ctx, userID, MonthOptions{Month: month}); err != nil {
			return nil, err
		}
		if out.HasShared {
			if out.ShareMonth, err = MonthSummary(ctx, userID, MonthOptions{month, "share"}); err != nil {
				return nil, err
			}
		}
		if out.Spending, err = budgets.SpendingByCategory(ctx, userID, month, "share"); err != nil {
			return nil, err
		}
		if out.HasShared {
			if out.SpendingTotal, err = budgets.SpendingByCategory(ctx, userID, month, "total"); err != nil {
				return nil, err
			}
		}
		if out.Unmatched, err = UnmatchedTransactions(ctx, userID, UnmatchedOptions{Today: today}); err != nil {
			return nil, err
		}
		if out.Imports, err = LastImports(ctx, userID, today, out.Accounts); err != nil {
			return nil, err
		}
		for _, a := range out.Accounts {
			if a.Stale {
				out.StaleAccounts++
			}
		}
		out.OverdueBills = out.Bills.Overdue.Count
		return out, nil
	})
}
