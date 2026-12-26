package balances

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/pillarvalue"
)

// PortfolioOnlyAccounts is, of the given accounts, the pillar 3a ones that have
// a portfolio: their value is the portfolio value alone (see the balance model).
func PortfolioOnlyAccounts(ctx context.Context, userID string, accountIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(accountIDs) == 0 {
		return out, nil
	}
	ids, err := db.All[string](ctx, `SELECT DISTINCT p.account_id FROM portfolios p JOIN accounts a ON a.id = p.account_id
		WHERE p.user_id = ? AND a.user_id = ? AND a.type = 'pillar_3a' AND p.account_id IN (?)`, userID, userID, accountIDs)
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

const forever = "9999-12-31"

// LoadInput reads what an account's balance is made of, up to a date ("" for
// everything). Without values it is the cash balance alone, which is what
// statements reconcile. One consistent view: a commit between the reads must
// not show up as a balance that never existed.
func LoadInput(ctx context.Context, userID, accountID, upTo string, withValues bool) (Input, error) {
	return db.ReadSnapshotValue(ctx, func(ctx context.Context) (Input, error) {
		var in Input
		account, err := db.First[Account](ctx, "SELECT "+db.Cols[Account]("a")+" FROM accounts a WHERE a.user_id = ? AND a.id = ? LIMIT 1", userID, accountID)
		if err != nil {
			return in, err
		}
		if account == nil {
			return in, errs.NotFound("Account")
		}
		if upTo == "" {
			upTo = forever
		}
		ids := []string{accountID}
		in.OpeningBalance, in.OpeningDate = account.OpeningBalance, account.OpeningDate
		// Trades are needed for the cash part too when they move cash.
		if withValues || account.TradesMoveCash {
			held, err := investments.LoadHoldingsInputs(ctx, userID, ids, upTo)
			if err != nil {
				return in, err
			}
			if account.TradesMoveCash {
				in.CashMoves = CashMovesOf(held[accountID])
			}
			if withValues {
				in.Holdings = held[accountID]
			}
		}
		if withValues {
			only, err := PortfolioOnlyAccounts(ctx, userID, ids)
			if err != nil {
				return in, err
			}
			portfolios, err := pillarvalue.Load(ctx, userID, ids, upTo)
			if err != nil {
				return in, err
			}
			in.PortfolioOnly, in.Portfolios = only[accountID], portfolios[accountID]
		}
		in.Transactions, err = db.All[Move](ctx, "SELECT booking_date, amount FROM transactions WHERE user_id = ? AND account_id = ? AND booking_date <= ?", userID, accountID, upTo)
		if err != nil {
			return in, err
		}
		in.Snapshots, err = db.All[Snapshot](ctx, "SELECT date, amount, source FROM balance_snapshots WHERE user_id = ? AND account_id = ? AND date <= ?", userID, accountID, upTo)
		return in, err
	})
}

// CashOn is the cash balance at the end of a date, without holdings: statements
// reconcile opening balance, transactions and closing balance.
func CashOn(ctx context.Context, userID, accountID, date string) (int64, error) {
	in, err := LoadInput(ctx, userID, accountID, date, false)
	if err != nil {
		return 0, err
	}
	return MakeAt(in)(date), nil
}

// Current is the balance (cash plus holdings and portfolios; the portfolios
// alone for a 3a account with portfolio values) as of today: anything dated
// later does not count.
func Current(ctx context.Context, userID, accountID, today string) (int64, error) {
	in, err := LoadInput(ctx, userID, accountID, today, true)
	if err != nil {
		return 0, err
	}
	return MakeAt(in)(today), nil
}

// AccountValue: Total is the sum of the parts, except that a 3a account with
// portfolio values is worth them alone.
type AccountValue struct {
	Cash       int64                  `json:"cash"`
	Holdings   int64                  `json:"holdings"`
	Portfolios int64                  `json:"portfolios"`
	Total      int64                  `json:"total"`
	Positions  []investments.Position `json:"positions"`
	// Estimated: a position is valued at cost because an exchange rate is missing.
	Estimated bool `json:"estimated"`
}

func ValueOf(ctx context.Context, userID, accountID, today string) (AccountValue, error) {
	in, err := LoadInput(ctx, userID, accountID, today, true)
	if err != nil {
		return AccountValue{}, err
	}
	v := valueOf(in, today)
	out := AccountValue{Cash: v.Cash, Portfolios: v.Portfolios, Total: v.Total, Positions: []investments.Position{}}
	if v.Holdings != nil {
		out.Holdings, out.Positions, out.Estimated = v.Holdings.Value, v.Holdings.Positions, v.Holdings.Estimated
	}
	return out, nil
}

func valueOf(in Input, today string) CurrentValue {
	v := CurrentValue{Cash: shownCash(in, today), Portfolios: pillarvalue.MakeAt(in.Portfolios)(today)}
	v.Total = v.Cash + v.Portfolios
	if in.Holdings != nil && !portfolioOnlyAt(in, today) {
		held := investments.MakeHoldingsAt(*in.Holdings)(today)
		v.Holdings = &held
		v.Total += held.Value
	}
	return v
}

// Account is what the balance of one of several accounts needs.
type Account struct {
	ID             string  `db:"id" json:"id"`
	OpeningBalance int64   `db:"opening_balance" json:"openingBalance"`
	OpeningDate    *string `db:"opening_date" json:"openingDate"`
	TradesMoveCash bool    `db:"trades_move_cash" json:"tradesMoveCash"`
}

type CurrentValue struct {
	// Cash is the balance without holdings and portfolios.
	Cash int64 `json:"cash"`
	// Holdings are the securities held through trades; nil when the account has no trades.
	Holdings   *investments.HoldingsValue `json:"holdings"`
	Portfolios int64                      `json:"portfolios"`
	Total      int64                      `json:"total"`
}

// CurrentTotals is the Total of CurrentValues by account.
func CurrentTotals(ctx context.Context, userID string, accounts []Account, today string) (map[string]int64, error) {
	values, err := CurrentValues(ctx, userID, accounts, today)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(values))
	for id, v := range values {
		out[id] = v.Total
	}
	return out, nil
}

// CurrentValues values several accounts as of today with a handful of queries in total.
func CurrentValues(ctx context.Context, userID string, accounts []Account, today string) (map[string]CurrentValue, error) {
	return db.ReadSnapshotValue(ctx, func(ctx context.Context) (map[string]CurrentValue, error) {
		inputs, err := LoadInputs(ctx, userID, accounts, today)
		if err != nil {
			return nil, err
		}
		out := make(map[string]CurrentValue, len(inputs))
		for id, in := range inputs {
			out[id] = valueOf(in, today)
		}
		return out, nil
	})
}

// LoadInputs reads what the balances of several accounts are made of, up to a date. Call it inside a ReadSnapshot.
func LoadInputs(ctx context.Context, userID string, accounts []Account, upTo string) (map[string]Input, error) {
	ids := make([]string, len(accounts))
	for i, a := range accounts {
		ids[i] = a.ID
	}
	type move struct {
		AccountID string `db:"account_id"`
		Move
	}
	moves := map[string][]Move{}
	rows, err := db.All[move](ctx, "SELECT account_id, booking_date, amount FROM transactions WHERE user_id = ? AND booking_date <= ?", userID, upTo)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		moves[r.AccountID] = append(moves[r.AccountID], r.Move)
	}
	type snapshot struct {
		AccountID string `db:"account_id"`
		Snapshot
	}
	snapshots := map[string][]Snapshot{}
	snaps, err := db.All[snapshot](ctx, "SELECT account_id, date, amount, source FROM balance_snapshots WHERE user_id = ? AND date <= ?", userID, upTo)
	if err != nil {
		return nil, err
	}
	for _, r := range snaps {
		snapshots[r.AccountID] = append(snapshots[r.AccountID], r.Snapshot)
	}
	holdings, err := investments.LoadHoldingsInputs(ctx, userID, ids, upTo)
	if err != nil {
		return nil, err
	}
	portfolios, err := pillarvalue.Load(ctx, userID, ids, upTo)
	if err != nil {
		return nil, err
	}
	only, err := PortfolioOnlyAccounts(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Input, len(accounts))
	for _, a := range accounts {
		in := Input{OpeningBalance: a.OpeningBalance, OpeningDate: a.OpeningDate, Transactions: moves[a.ID], Snapshots: snapshots[a.ID],
			Holdings: holdings[a.ID], Portfolios: portfolios[a.ID], PortfolioOnly: only[a.ID]}
		if a.TradesMoveCash {
			in.CashMoves = CashMovesOf(holdings[a.ID])
		}
		out[a.ID] = in
	}
	return out, nil
}

func Series(ctx context.Context, userID, accountID, from, to, step string) ([]Point, error) {
	in, err := LoadInput(ctx, userID, accountID, to, true)
	if err != nil {
		return nil, err
	}
	return SeriesOf(in, from, to, step)
}
