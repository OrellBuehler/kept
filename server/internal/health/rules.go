package health

import (
	"cmp"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/model"
)

// The rules of the compulsory health insurance: the insured carry the franchise
// first, then a tenth of what is left up to a limit a year. Amounts in CHF.
const (
	Currency          = "CHF"
	maxCoPayment      = 700_00
	maxCoPaymentChild = 350_00
	// lastChildYear: a child until the end of the year it turns 18.
	lastChildYear = 18
)

var (
	Coverages = []string{"basic", "exempt", "supplementary", "none"}
	Payers    = []string{"me", "insurer"}
)

func isChild(birthYear *int64, year int64) bool {
	return birthYear != nil && year-*birthYear <= lastChildYear
}

func coPaymentLimit(child bool) int64 {
	if child {
		return maxCoPaymentChild
	}
	return maxCoPayment
}

// Share is what the insured carries of one cost.
type Share struct {
	FranchisePart int64 `json:"franchisePart"`
	CoPayment     int64 `json:"coPayment"`
	NotCovered    int64 `json:"notCovered"`
	// Refund is the rest, which the insurer pays; nil when only its statement can tell.
	Refund *int64 `json:"refund"`
	// Estimated by the rules, because the insurer's statement is not there yet.
	Estimated bool `json:"estimated"`
}

// Meter is how much of a yearly limit is used.
type Meter struct {
	Limit int64 `json:"limit"`
	// Used is from the insurer's statements, Expected includes the estimates.
	Used     int64 `json:"used"`
	Expected int64 `json:"expected"`
}

func (m Meter) left() int64 { return max(0, m.Limit-m.Expected) }

func settled(c model.HealthCost) bool { return c.FranchisePart != nil }

func deref(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func byTreatment(a, b model.HealthCost) int {
	return cmp.Or(cmp.Compare(a.TreatmentDate, b.TreatmentDate), cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID))
}

// shares divides the costs of one person and one year. What a statement says
// counts first: an insurer applies the franchise in the order it works through
// the bills, so the open ones can only use what the settled ones left.
func shares(costs []model.HealthCost, franchise, coPayment int64) (map[string]Share, Meter, Meter) {
	out := make(map[string]Share, len(costs))
	f, c := Meter{Limit: franchise}, Meter{Limit: coPayment}
	for _, cost := range costs {
		if !settled(cost) {
			continue
		}
		s := Share{FranchisePart: *cost.FranchisePart, CoPayment: deref(cost.CoPayment), NotCovered: deref(cost.NotCovered)}
		s.Refund = new(cost.Amount - s.FranchisePart - s.CoPayment - s.NotCovered)
		out[cost.ID] = s
		f.Used += s.FranchisePart
		c.Used += s.CoPayment
	}
	f.Expected, c.Expected = f.Used, c.Used
	for _, cost := range slices.SortedFunc(slices.Values(costs), byTreatment) {
		if settled(cost) {
			continue
		}
		var s Share
		switch cost.Coverage {
		case "none":
			s = Share{NotCovered: cost.Amount, Refund: new(int64(0))}
		case "supplementary":
			s = Share{Estimated: true}
		case "exempt":
			s = Share{Refund: new(cost.Amount), Estimated: true}
		default:
			s = Share{FranchisePart: min(cost.Amount, f.left()), Estimated: true}
			s.CoPayment = min((cost.Amount-s.FranchisePart+5)/10, c.left())
			s.Refund = new(cost.Amount - s.FranchisePart - s.CoPayment)
			f.Expected += s.FranchisePart
			c.Expected += s.CoPayment
		}
		out[cost.ID] = s
	}
	return out, f, c
}

// status is where a cost stands: to_submit, submitted, refund_due, refunded, or
// own when there is nothing to get back; at_insurer and settled for one the
// insurer paid itself.
func status(cost model.HealthCost, s Share) string {
	switch {
	case cost.Coverage == "none":
		return "own"
	case cost.Payer == "insurer" && settled(cost):
		return "settled"
	case cost.Payer == "insurer":
		return "at_insurer"
	case settled(cost) && *s.Refund == 0:
		return "own"
	case settled(cost) && (cost.Refunded || cost.RefundTransactionID != nil):
		return "refunded"
	case settled(cost):
		return "refund_due"
	case cost.SubmittedOn != nil:
		return "submitted"
	}
	return "to_submit"
}

type YearAmount struct {
	Year   int64 `db:"year" json:"year"`
	Amount int64 `db:"amount" json:"amount"`
}

// franchiseIn is the franchise of a year: the latest one set until then, or the
// first one for the years before. list is by year.
func franchiseIn(list []YearAmount, year int64) *YearAmount {
	if len(list) == 0 {
		return nil
	}
	found := list[0]
	for _, y := range list {
		if y.Year <= year {
			found = y
		}
	}
	return &found
}
