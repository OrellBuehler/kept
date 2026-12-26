// Package balances computes what an account holds on a date.
package balances

import (
	"cmp"
	"slices"
	"sort"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/pillarvalue"
)

// Balance model
//
//   - A snapshot is an END-OF-DAY balance: transactions booked on the snapshot
//     date are already contained in it.
//   - The balance on date D, when a snapshot with date <= D exists, is the latest
//     such snapshot plus the sum of transactions with snapshotDate < bookingDate <= D.
//   - Without such a snapshot it is the opening balance plus the sum of
//     transactions with openingDate <= bookingDate <= D (no lower bound without an
//     opening date). The opening balance is a START-OF-DAY value on the opening
//     date. For D before it no transactions count and the opening balance is returned.
//   - If a manual and an imported snapshot share a date, the manual one wins.
//   - Holdings (securities bought through trades, see investments/valuation.go)
//     come on top: the balance of an account with holdings is the cash balance
//     above plus the value of its holdings on D, already converted into the
//     account's currency. Trades never change the cash balance.
//   - With the account's "trades move cash" setting on, every buy lowers and
//     every sell raises the cash balance by the trade's amount (account currency,
//     fees included) on the trade date, exactly like a transaction: only trades
//     dated after the latest snapshot (and not before the opening date) count,
//     splits move no cash. Holdings are unchanged, so cash plus holdings does not
//     count the same money twice.
//   - Pillar 3a portfolios (values entered by hand, see pillarvalue) come on top
//     as well: per portfolio the latest value dated <= D, and 0 from the
//     portfolio's closing date on.
//   - A pillar 3a account with at least one portfolio is worth its portfolios
//     alone (PortfolioOnly) from the date of its first portfolio value on: the
//     hand-entered values already contain the deposits, so cash (opening balance,
//     transactions, snapshots) and any holdings are left out, which would count
//     the same money twice. Before that date, and without portfolios, a 3a
//     account behaves like any other, so its earlier history is kept.
//   - Amounts are in the account's currency; securities in other currencies are
//     converted inside the holdings valuation, nowhere else.

// Move is an amount booked on a date.
type Move struct {
	Date   string `db:"booking_date" json:"bookingDate"`
	Amount int64  `db:"amount" json:"amount"`
}

// CashMove is the signed cash movement of a trade.
type CashMove struct {
	Date   string `json:"date"`
	Amount int64  `json:"amount"`
}

type Snapshot struct {
	Date   string `db:"date" json:"date"`
	Amount int64  `db:"amount" json:"amount"`
	Source string `db:"source" json:"source"`
}

type Input struct {
	OpeningBalance int64      `json:"openingBalance"`
	OpeningDate    *string    `json:"openingDate"`
	Snapshots      []Snapshot `json:"snapshots"`
	Transactions   []Move     `json:"transactions"`
	// CashMoves of trades (buy negative, sell positive); see CashMovesOf.
	CashMoves  []CashMove                 `json:"cashMoves"`
	Holdings   *investments.HoldingsInput `json:"holdings"`
	Portfolios []pillarvalue.Portfolio    `json:"portfolios"`
	// PortfolioOnly values the account by its portfolios alone; see PortfolioOnlyAccounts.
	PortfolioOnly bool `json:"portfolioOnly"`
}

// CashMovesOf is the cash an account's trades moved: a buy pays its amount, a
// sell receives it, a split moves nothing. For accounts with "trades move cash" on.
func CashMovesOf(h *investments.HoldingsInput) []CashMove {
	out := []CashMove{}
	if h == nil {
		return out
	}
	for _, t := range h.Trades {
		switch t.Side {
		case investments.Buy:
			out = append(out, CashMove{t.Date, -t.Amount})
		case investments.Sell:
			out = append(out, CashMove{t.Date, t.Amount})
		}
	}
	return out
}

// LedgerMoves is the transactions and trade cash movements as one list.
func LedgerMoves(in Input) []Move {
	out := slices.Clone(in.Transactions)
	for _, m := range in.CashMoves {
		out = append(out, Move{m.Date, m.Amount})
	}
	return out
}

// At is a balance by date.
type At func(date string) int64

// MakeAt prepares a balance lookup: O(n log n) once, O(log n) per date.
func MakeAt(in Input) At {
	stacked := makeStackedAt(in)
	from := ""
	if in.PortfolioOnly {
		from = earliestPortfolioDate(in)
	}
	if from == "" {
		return stacked
	}
	portfolios := pillarvalue.MakeAt(in.Portfolios)
	// Before the first portfolio value the account was an ordinary one: its
	// history keeps the cash path instead of dropping to zero.
	return func(date string) int64 {
		if date >= from {
			return portfolios(date)
		}
		return stacked(date)
	}
}

func earliestPortfolioDate(in Input) string {
	earliest := ""
	for _, p := range in.Portfolios {
		for _, v := range p.Values {
			if earliest == "" || v.Date < earliest {
				earliest = v.Date
			}
		}
	}
	return earliest
}

// portfolioOnlyAt: the account is valued by its portfolios alone on date.
func portfolioOnlyAt(in Input, date string) bool {
	if !in.PortfolioOnly {
		return false
	}
	from := earliestPortfolioDate(in)
	return from != "" && date >= from
}

func makeStackedAt(in Input) At {
	moves := LedgerMoves(in)
	slices.SortStableFunc(moves, func(a, b Move) int { return cmp.Compare(a.Date, b.Date) })
	cumulative := make([]int64, len(moves)+1)
	for i, m := range moves {
		cumulative[i+1] = cumulative[i] + m.Amount
	}
	// through counts the moves dated <= date, before those dated < date.
	through := func(date string) int {
		return sort.Search(len(moves), func(i int) bool { return moves[i].Date > date })
	}
	before := func(date string) int {
		return sort.Search(len(moves), func(i int) bool { return moves[i].Date >= date })
	}

	at := map[string]int{}
	var snapshots []Snapshot
	for _, s := range in.Snapshots {
		if i, ok := at[s.Date]; !ok {
			at[s.Date] = len(snapshots)
			snapshots = append(snapshots, s)
		} else if s.Source == "manual" && snapshots[i].Source != "manual" {
			snapshots[i] = s
		}
	}
	slices.SortFunc(snapshots, func(a, b Snapshot) int { return cmp.Compare(a.Date, b.Date) })

	cash := func(date string) int64 {
		upTo := through(date)
		if n := sort.Search(len(snapshots), func(i int) bool { return snapshots[i].Date > date }); n > 0 {
			after := through(snapshots[n-1].Date)
			return snapshots[n-1].Amount + cumulative[max(after, upTo)] - cumulative[after]
		}
		start := 0
		if in.OpeningDate != nil {
			if date < *in.OpeningDate {
				return in.OpeningBalance
			}
			start = before(*in.OpeningDate)
		}
		return in.OpeningBalance + cumulative[max(start, upTo)] - cumulative[start]
	}
	if in.Holdings == nil && in.Portfolios == nil {
		return cash
	}
	var holdings investments.HoldingsAt
	if in.Holdings != nil {
		holdings = investments.MakeHoldingsAt(*in.Holdings)
	}
	portfolios := pillarvalue.MakeAt(in.Portfolios)
	return func(date string) int64 {
		total := cash(date) + portfolios(date)
		if holdings != nil {
			total += holdings(date).Value
		}
		return total
	}
}

// CashAt is the balance without the value of holdings and portfolios.
func CashAt(in Input, date string) int64 {
	in.PortfolioOnly, in.Holdings, in.Portfolios = false, nil, nil
	return MakeAt(in)(date)
}

// shownCash: an account valued by its portfolios alone shows none.
func shownCash(in Input, date string) int64 {
	if portfolioOnlyAt(in, date) {
		return 0
	}
	return CashAt(in, date)
}

type Point struct {
	Date   string `json:"date"`
	Amount int64  `json:"amount"`
}

func SeriesOf(in Input, from, to, step string) ([]Point, error) {
	days, err := dates.Series(from, to, step)
	if err != nil {
		return nil, err
	}
	at := MakeAt(in)
	out := make([]Point, len(days))
	for i, d := range days {
		out[i] = Point{d, at(d)}
	}
	return out, nil
}
