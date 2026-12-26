package reminders

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/notifications"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

// The recorded budget facts are whole report rows; the triggers read only the
// fields of notifications.BudgetFact, the others are taken from the report.
type recordedBudget struct {
	budgets.BudgetRow
	Currency string `json:"currency"`
}

type recordedFacts struct {
	notifications.Facts
	Budgets []recordedBudget `json:"budgets"`
}

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"app-api/reminders.reminders": Get,
		"notifications/run.gatherFacts": func(ctx context.Context, userID string, settings notifications.TriggerSettings, now db.Instant) (*recordedFacts, error) {
			today := now.Time().Format("2006-01-02")
			facts, _, err := gatherFacts(ctx, userID, settings, today)
			if err != nil {
				return nil, err
			}
			out := &recordedFacts{Facts: facts, Budgets: []recordedBudget{}}
			if len(facts.Budgets) == 0 {
				return out, nil
			}
			report, err := budgets.BudgetReport(ctx, userID, facts.Month, "share")
			if err != nil {
				return nil, err
			}
			for _, c := range report.Currencies {
				for _, r := range c.Rows {
					f := facts.Budgets[len(out.Budgets)]
					r.BudgetID, r.CategoryName, r.Budget, r.Spent = f.BudgetID, f.CategoryName, f.Budget, f.Spent
					out.Budgets = append(out.Budgets, recordedBudget{r, f.Currency})
				}
			}
			return out, nil
		},
	}, nil)
}
