package notifications

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/money"
)

func TestAYearlyBudgetIsToldOnceAYear(t *testing.T) {
	settings := TriggerSettings{BudgetEnabled: true, BudgetPercent: 80}
	fact := BudgetFact{BudgetID: "b1", CategoryName: "Insurance", Budget: 100_000, Spent: 90_000, Currency: "CHF", Yearly: true}
	event := func(month string) Event {
		events := EvaluateTriggers(settings, Facts{Month: month, Budgets: []BudgetFact{fact}})
		if len(events) != 1 {
			t.Fatalf("%d events", len(events))
		}
		return events[0]
	}
	march := event("2026-03")
	if march.Key != "budget:b1:2026:80" || march.Body != "Insurance: "+money.Format(90_000, "CHF")+" of "+money.Format(100_000, "CHF")+" spent in 2026." {
		t.Errorf("%+v", march)
	}
	if event("2026-04").Key != march.Key || event("2027-01").Key == march.Key {
		t.Error("told again in the same year, or not in the next")
	}
}
