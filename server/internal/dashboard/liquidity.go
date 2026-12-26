package dashboard

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/preferences"
)

type LiquidityOptions struct {
	Today                string `json:"today"`
	InvestmentCashLiquid bool   `json:"investmentCashLiquid"`
	// UsedThisPeriod is what was withdrawn this month or year per notice account (positive).
	UsedThisPeriod map[string]int64 `json:"usedThisPeriod"`
}

type LiquidityAmount struct {
	Balance int64 `json:"balance"`
	// ShareBalance is Balance at the ownership share.
	ShareBalance int64 `json:"shareBalance"`
}

type LadderAccount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type LadderStep struct {
	Months int64 `json:"months"`
	// AvailableFrom is today plus Months, assuming notice is given today.
	AvailableFrom string `json:"availableFrom"`
	LiquidityAmount
	Accounts []LadderAccount `json:"accounts"`
}

type ExcludedTotal struct {
	// Reason "pension" covers pension and pillar 3a accounts, the other is "investment_cash".
	Reason string `json:"reason"`
	LiquidityAmount
	AccountCount int `json:"accountCount"`
}

type CurrencyLiquidity struct {
	Currency string `json:"currency"`
	// Now is available now: cash, free withdrawal allowances and card debt (negative).
	Now LiquidityAmount `json:"now"`
	// Ladder is the money behind a notice period, one step per distinct period, soonest first.
	Ladder []LadderStep `json:"ladder"`
	// Excluded is what is left out of the figures above.
	Excluded []ExcludedTotal `json:"excluded"`
}

type liquidityBucket struct {
	now      LiquidityAmount
	ladder   map[int64]*LadderStep
	excluded map[string]*ExcludedTotal
}

func (b *liquidityBucket) add(balance, shareBps int64) {
	b.now.Balance += balance
	b.now.ShareBalance += money.ShareOf(balance, shareBps)
}

func (b *liquidityBucket) exclude(reason string, balance, shareBps int64) {
	e := b.excluded[reason]
	if e == nil {
		e = &ExcludedTotal{Reason: reason}
		b.excluded[reason] = e
	}
	e.Balance += balance
	e.ShareBalance += money.ShareOf(balance, shareBps)
	e.AccountCount++
}

// ComputeLiquidity says how each account type counts towards liquid cash:
// current, cash, savings and other accounts are available now unless a notice
// period is set; a credit card's balance is added as is, so debt reduces liquid
// cash; of investment accounts only the cash part counts, and only when the user
// opts in; pension and pillar 3a never do; property and long-term debts are not
// money to spend and get no footnote either.
func ComputeLiquidity(accounts []AccountBalance, opts LiquidityOptions) []CurrencyLiquidity {
	buckets := map[string]*liquidityBucket{}
	for _, a := range accounts {
		b := buckets[a.Currency]
		if b == nil {
			b = &liquidityBucket{ladder: map[int64]*LadderStep{}, excluded: map[string]*ExcludedTotal{}}
			buckets[a.Currency] = b
		}
		switch a.Type {
		case "pension", "pillar_3a":
			b.exclude("pension", a.Balance, a.ShareBps)
		case "credit_card":
			b.add(a.CashBalance, a.ShareBps)
		case "investment":
			if opts.InvestmentCashLiquid {
				b.add(a.CashBalance, a.ShareBps)
			} else {
				b.exclude("investment_cash", a.CashBalance, a.ShareBps)
			}
		case "current", "cash", "savings", "other":
			if a.NoticeMonths == nil {
				b.add(a.CashBalance, a.ShareBps)
				break
			}
			// An overdrawn notice account is a debt like a card balance.
			positive := max(a.CashBalance, 0)
			free := min(positive, max(deref(a.FreeWithdrawal)-opts.UsedThisPeriod[a.ID], 0))
			debt := a.CashBalance - positive
			shareFree := money.ShareOf(free, a.ShareBps)
			b.now.Balance += free + debt
			b.now.ShareBalance += shareFree + money.ShareOf(debt, a.ShareBps)
			if rest := positive - free; rest > 0 {
				step := b.ladder[*a.NoticeMonths]
				if step == nil {
					step = &LadderStep{Months: *a.NoticeMonths}
					b.ladder[*a.NoticeMonths] = step
				}
				step.Balance += rest
				step.ShareBalance += money.ShareOf(positive, a.ShareBps) - shareFree
				step.Accounts = append(step.Accounts, LadderAccount{a.ID, a.Name})
			}
		}
	}

	out := []CurrencyLiquidity{}
	for _, currency := range jsonx.SortedKeys(buckets) {
		b := buckets[currency]
		excluded := []ExcludedTotal{}
		for _, reason := range jsonx.SortedKeys(b.excluded) {
			if e := b.excluded[reason]; e.Balance != 0 || e.ShareBalance != 0 {
				excluded = append(excluded, *e)
			}
		}
		// Nothing to show: no spendable money, no ladder, nothing to footnote.
		if b.now == (LiquidityAmount{}) && len(b.ladder) == 0 && len(excluded) == 0 {
			continue
		}
		months := make([]int64, 0, len(b.ladder))
		for m := range b.ladder {
			months = append(months, m)
		}
		slices.Sort(months)
		ladder := []LadderStep{}
		for _, m := range months {
			step := *b.ladder[m]
			step.AvailableFrom = dates.AddMonths(opts.Today, int(m))
			ladder = append(ladder, step)
		}
		out = append(out, CurrencyLiquidity{currency, b.now, ladder, excluded})
	}
	return out
}

// WithdrawnThisPeriod is, per notice account, what was withdrawn (debits) in the
// current calendar month or year, depending on its free-withdrawal period, up to today.
func WithdrawnThisPeriod(ctx context.Context, userID string, accounts []AccountBalance, today string) (map[string]int64, error) {
	period := map[string]string{}
	ids := []string{}
	for _, a := range accounts {
		if a.NoticeMonths != nil && a.FreeWithdrawalPeriod != nil {
			period[a.ID] = *a.FreeWithdrawalPeriod
			ids = append(ids, a.ID)
		}
	}
	used := map[string]int64{}
	if len(ids) == 0 {
		return used, nil
	}
	// Only debits count, and only within the current calendar month or year (not a
	// rolling window), matching how banks usually reset free withdrawals.
	const debit = "case when amount < 0 then -amount else 0 end"
	type sum struct {
		ID    string `db:"account_id"`
		Year  int64  `db:"year"`
		Month int64  `db:"month"`
	}
	rows, err := db.All[sum](ctx, "SELECT account_id, coalesce(sum("+debit+"), 0) AS year,"+
		" coalesce(sum(case when booking_date >= ? then "+debit+" else 0 end), 0) AS month"+
		" FROM transactions WHERE user_id = ? AND account_id IN (?) AND booking_date >= ? AND booking_date <= ? GROUP BY account_id",
		today[:7]+"-01", userID, ids, today[:4]+"-01-01", today)
	for _, r := range rows {
		if period[r.ID] == "year" {
			used[r.ID] = r.Year
		} else {
			used[r.ID] = r.Month
		}
	}
	return used, err
}

// Liquidity is liquid cash and the notice ladder at the ownership share. balances
// are loaded when nil, investmentCashLiquid is the user's preference when nil.
func Liquidity(ctx context.Context, userID, today string, balances []AccountBalance, investmentCashLiquid *bool) ([]CurrencyLiquidity, error) {
	if balances == nil {
		var err error
		if balances, err = AccountBalances(ctx, userID, today); err != nil {
			return nil, err
		}
	}
	if investmentCashLiquid == nil {
		p, err := preferences.Get(ctx, userID)
		if err != nil {
			return nil, err
		}
		investmentCashLiquid = &p.InvestmentCashLiquid
	}
	used, err := WithdrawnThisPeriod(ctx, userID, balances, today)
	if err != nil {
		return nil, err
	}
	return ComputeLiquidity(balances, LiquidityOptions{today, *investmentCashLiquid, used}), nil
}
