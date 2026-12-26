// Package tax reconciles the tax payments of a year against what the tax office
// counted, and sums up the deductions.
package tax

import (
	"cmp"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/js"
)

// DefaultDateToleranceDays: payments on the tax office's side usually post a few days after yours.
const DefaultDateToleranceDays = 7

// Line is one payment: yours (positive: paid, negative: refund received) or one
// of the tax office's statement (positive: counted, negative: repaid).
type Line struct {
	ID        string  `db:"id" json:"id"`
	Date      string  `db:"date" json:"date"`
	Amount    int64   `db:"amount" json:"amount"`
	Reference *string `db:"reference" json:"reference"`
}

func (l Line) Base() Line { return l }

// Matchable is a Line, with whatever else its side knows about it.
type Matchable interface{ Base() Line }

type LinePair[M, O Matchable] struct {
	Mine   M `json:"mine"`
	Office O `json:"office"`
	// Status is amount_mismatch when the pair belongs together but the amounts differ.
	Status string `json:"status"`
	// Difference is mine - office: positive means you paid more than they counted.
	Difference int64 `json:"difference"`
	// Reason is reference_amount, amount_date, reference or date.
	Reason string `json:"reason"`
}

type LineMatching[M, O Matchable] struct {
	Pairs []LinePair[M, O] `json:"pairs"`
	// MineOnly is missing on the tax office's side, OfficeOnly on yours.
	MineOnly   []M `json:"mineOnly"`
	OfficeOnly []O `json:"officeOnly"`
}

type MatchOptions struct {
	DateToleranceDays *int `json:"dateToleranceDays"`
}

func DayDistance(a, b string) int {
	d := dates.Between(a, b)
	return max(d, -d)
}

func normalizeRef(ref *string) string {
	if ref == nil {
		return ""
	}
	return js.Upper(js.StripSpace(*ref))
}

// MatchLines pairs your payments with the tax office's lines. Each pass pairs
// the closest dates first and only looks at lines the earlier passes left over:
//
//  1. same reference and same amount (any date: instalments often share one)
//  2. same amount, dates within the tolerance
//  3. same reference, different amount (any date)           -> amount mismatch
//  4. different amount, dates within the tolerance, and no  -> amount mismatch
//     two references that contradict each other
//
// Amounts are compared exactly, in minor units. Input order breaks ties, so the
// result is deterministic.
func MatchLines[M, O Matchable](mine []M, office []O, opts MatchOptions) LineMatching[M, O] {
	tolerance := DefaultDateToleranceDays
	if opts.DateToleranceDays != nil {
		tolerance = *opts.DateToleranceDays
	}
	usedMine, usedOffice := map[int]bool{}, map[int]bool{}
	out := LineMatching[M, O]{Pairs: []LinePair[M, O]{}, MineOnly: []M{}, OfficeOnly: []O{}}

	passes := []struct {
		reason   string
		eligible func(m, o Line, distance int) bool
	}{
		{"reference_amount", func(m, o Line, _ int) bool {
			ref := normalizeRef(m.Reference)
			return ref != "" && ref == normalizeRef(o.Reference) && m.Amount == o.Amount
		}},
		{"amount_date", func(m, o Line, d int) bool { return m.Amount == o.Amount && d <= tolerance }},
		{"reference", func(m, o Line, _ int) bool {
			ref := normalizeRef(m.Reference)
			return ref != "" && ref == normalizeRef(o.Reference)
		}},
		{"date", func(m, o Line, d int) bool {
			if d > tolerance {
				return false
			}
			a, b := normalizeRef(m.Reference), normalizeRef(o.Reference)
			return a == "" || b == "" || a == b
		}},
	}

	type candidate struct{ mi, oi, distance int }
	for _, pass := range passes {
		var candidates []candidate
		for mi, m := range mine {
			if usedMine[mi] {
				continue
			}
			for oi, o := range office {
				if usedOffice[oi] {
					continue
				}
				distance := DayDistance(m.Base().Date, o.Base().Date)
				if pass.eligible(m.Base(), o.Base(), distance) {
					candidates = append(candidates, candidate{mi, oi, distance})
				}
			}
		}
		slices.SortFunc(candidates, func(a, b candidate) int {
			return cmp.Or(a.distance-b.distance, a.mi-b.mi, a.oi-b.oi)
		})
		for _, c := range candidates {
			if usedMine[c.mi] || usedOffice[c.oi] {
				continue
			}
			usedMine[c.mi], usedOffice[c.oi] = true, true
			m, o := mine[c.mi], office[c.oi]
			status := "amount_mismatch"
			if m.Base().Amount == o.Base().Amount {
				status = "matched"
			}
			out.Pairs = append(out.Pairs, LinePair[M, O]{m, o, status, m.Base().Amount - o.Base().Amount, pass.reason})
		}
	}

	for i, m := range mine {
		if !usedMine[i] {
			out.MineOnly = append(out.MineOnly, m)
		}
	}
	for i, o := range office {
		if !usedOffice[i] {
			out.OfficeOnly = append(out.OfficeOnly, o)
		}
	}
	return out
}

type Balance struct {
	PaidByMe         int64 `json:"paidByMe"`
	CreditedByOffice int64 `json:"creditedByOffice"`
	// Difference is PaidByMe - CreditedByOffice; zero when both sides agree.
	Difference    int64  `json:"difference"`
	AssessedTotal *int64 `json:"assessedTotal"`
	// Remaining is what the tax office says is still open: assessed total minus
	// what it counted. Positive: amount due, negative: refund to expect. Nil
	// without an assessment.
	Remaining *int64 `json:"remaining"`
	// RemainingByMe is the same figure by your own payments, for when the
	// office's list is incomplete.
	RemainingByMe *int64 `json:"remainingByMe"`
	// Basis says where Outcome, AmountDue and RefundExpected come from:
	// "statement" (Remaining), or "payments" (RemainingByMe) while there is no
	// statement to go by.
	Basis          string `json:"basis"`
	Outcome        string `json:"outcome"`
	AmountDue      int64  `json:"amountDue"`
	RefundExpected int64  `json:"refundExpected"`
}

func sum[L Matchable](lines []L) (total int64) {
	for _, l := range lines {
		total += l.Base().Amount
	}
	return total
}

func ComputeBalance[M, O Matchable](mine []M, office []O, assessedTotal *int64) Balance {
	b := Balance{PaidByMe: sum(mine), CreditedByOffice: sum(office), AssessedTotal: assessedTotal, Basis: "statement", Outcome: "unknown"}
	b.Difference = b.PaidByMe - b.CreditedByOffice
	if len(office) == 0 {
		b.Basis = "payments"
	}
	if assessedTotal == nil {
		return b
	}
	remaining, byMe := *assessedTotal-b.CreditedByOffice, *assessedTotal-b.PaidByMe
	b.Remaining, b.RemainingByMe = &remaining, &byMe
	open := remaining
	if b.Basis == "payments" {
		open = byMe
	}
	switch {
	case open > 0:
		b.Outcome, b.AmountDue = "due", open
	case open < 0:
		b.Outcome, b.RefundExpected = "refund", -open
	default:
		b.Outcome = "settled"
	}
	return b
}
