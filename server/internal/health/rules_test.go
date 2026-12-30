package health

import (
	"reflect"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/model"
)

func cost(id, date string, amount int64, coverage string, statement ...int64) model.HealthCost {
	c := model.HealthCost{ID: id, TreatmentDate: date, Amount: amount, Coverage: coverage, Payer: "me"}
	if len(statement) == 3 {
		c.FranchisePart, c.CoPayment, c.NotCovered = &statement[0], &statement[1], &statement[2]
	}
	return c
}

func TestShares(t *testing.T) {
	for _, test := range []struct {
		name                 string
		costs                []model.HealthCost
		franchise, coPayment int64
		refunds              map[string]int64
		franchiseMeter       Meter
		coPaymentMeter       Meter
	}{
		{"nothing", nil, 300_00, 700_00, map[string]int64{}, Meter{300_00, 0, 0}, Meter{700_00, 0, 0}},
		{"by date, the franchise first and then a tenth", []model.HealthCost{
			cost("b", "2026-03-01", 250_00, "basic"), cost("a", "2026-02-01", 200_00, "basic"), cost("c", "2026-04-01", 100_05, "basic"),
		}, 300_00, 700_00, map[string]int64{"a": 0, "b": 135_00, "c": 90_04}, Meter{300_00, 0, 300_00}, Meter{700_00, 0, 25_01}},
		{"a statement comes before an earlier cost without one", []model.HealthCost{
			cost("a", "2026-01-01", 200_00, "basic"), cost("b", "2026-05-01", 400_00, "basic", 300_00, 10_00, 5_00),
		}, 300_00, 700_00, map[string]int64{"a": 180_00, "b": 85_00}, Meter{300_00, 300_00, 300_00}, Meter{700_00, 10_00, 30_00}},
		{"the co-payment stops at its limit", []model.HealthCost{
			cost("a", "2026-01-01", 10_000_00, "basic"), cost("b", "2026-01-02", 50_00, "basic"),
		}, 2500_00, 350_00, map[string]int64{"a": 7150_00, "b": 50_00}, Meter{2500_00, 0, 2500_00}, Meter{350_00, 0, 350_00}},
		{"a statement over the limit leaves nothing", []model.HealthCost{
			cost("a", "2026-01-01", 1000_00, "basic", 500_00, 0, 0), cost("b", "2026-01-02", 50_00, "basic"),
		}, 300_00, 700_00, map[string]int64{"a": 500_00, "b": 45_00}, Meter{300_00, 500_00, 500_00}, Meter{700_00, 0, 5_00}},
		{"other cover does not count", []model.HealthCost{
			cost("a", "2026-01-01", 100_00, "exempt"), cost("b", "2026-01-02", 100_00, "supplementary"), cost("c", "2026-01-03", 100_00, "none"),
			cost("d", "2026-01-04", 100_00, "supplementary", 0, 0, 25_00),
		}, 300_00, 700_00, map[string]int64{"a": 100_00, "c": 0, "d": 75_00}, Meter{300_00, 0, 0}, Meter{700_00, 0, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			split, franchise, coPayment := shares(test.costs, test.franchise, test.coPayment)
			refunds := map[string]int64{}
			for _, c := range test.costs {
				s := split[c.ID]
				if s.Refund == nil {
					continue
				}
				refunds[c.ID] = *s.Refund
				if own := s.FranchisePart + s.CoPayment + s.NotCovered; own+*s.Refund != c.Amount {
					t.Errorf("%s: %d and a refund of %d are not %d", c.ID, own, *s.Refund, c.Amount)
				}
			}
			if !reflect.DeepEqual(refunds, test.refunds) {
				t.Errorf("refunds %v, want %v", refunds, test.refunds)
			}
			if franchise != test.franchiseMeter || coPayment != test.coPaymentMeter {
				t.Errorf("meters %v %v, want %v %v", franchise, coPayment, test.franchiseMeter, test.coPaymentMeter)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	day := "2026-01-05"
	change := func(c model.HealthCost, f func(c *model.HealthCost)) model.HealthCost { f(&c); return c }
	open, answered := cost("a", day, 100, "basic"), cost("a", day, 100, "basic", 10, 0, 0)
	for want, c := range map[string]model.HealthCost{
		"to_submit":  open,
		"submitted":  change(open, func(c *model.HealthCost) { c.SubmittedOn = &day }),
		"refund_due": answered,
		"refunded":   change(answered, func(c *model.HealthCost) { c.Refunded = true }),
		"own":        cost("a", day, 100, "basic", 100, 0, 0),
		"at_insurer": change(open, func(c *model.HealthCost) { c.Payer = "insurer" }),
		"settled":    change(answered, func(c *model.HealthCost) { c.Payer = "insurer" }),
	} {
		split, _, _ := shares([]model.HealthCost{c}, 0, 0)
		if got := status(c, split["a"]); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	none := cost("a", day, 100, "none")
	split, _, _ := shares([]model.HealthCost{none}, 0, 0)
	if got := status(none, split["a"]); got != "own" {
		t.Errorf("not insured: %s", got)
	}
}

func TestFranchiseIn(t *testing.T) {
	list := []YearAmount{{2025, 300}, {2027, 2500}}
	for year, want := range map[int64]int64{2024: 300, 2025: 300, 2026: 300, 2027: 2500, 2030: 2500} {
		if got := franchiseIn(list, year); got.Amount != want {
			t.Errorf("%d: %d, want %d", year, got.Amount, want)
		}
	}
	if franchiseIn(nil, 2026) != nil {
		t.Error("a franchise out of nothing")
	}
}

func TestIsChild(t *testing.T) {
	born := int64(2008)
	if !isChild(&born, 2026) || isChild(&born, 2027) || isChild(nil, 2026) {
		t.Error("a child until the end of the year it turns 18")
	}
}
