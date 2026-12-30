package reminders

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/forecast"
	"github.com/OrellBuehler/kept/server/internal/holdings"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/notifications"
	"github.com/OrellBuehler/kept/server/internal/recurring"
)

func accountFacts(ctx context.Context, userID string) ([]notifications.AccountFact, error) {
	type imported struct {
		ID   string      `db:"account_id"`
		Last *db.Instant `db:"last"`
	}
	imports, err := db.All[imported](ctx, "SELECT account_id, max(created_at) AS last FROM imports WHERE user_id = ? GROUP BY account_id", userID)
	if err != nil {
		return nil, err
	}
	lastImport := map[string]db.Instant{}
	for _, r := range imports {
		if r.Last != nil {
			lastImport[r.ID] = *r.Last
		}
	}
	type account struct {
		ID        string      `db:"id"`
		Name      string      `db:"name"`
		Type      string      `db:"type"`
		CheckedAt *db.Instant `db:"checked_at"`
	}
	accounts, err := db.All[account](ctx, "SELECT id, name, type, checked_at FROM accounts WHERE user_id = ? AND archived = ?", userID, false)
	out := []notifications.AccountFact{}
	for _, a := range accounts {
		// An account that was never imported has no import to be late with.
		last, ok := lastImport[a.ID]
		if !ok || !dashboard.IsSpendingAccount(a.Type) {
			continue
		}
		// "Nothing new to import", confirmed by the user, counts like an import.
		if a.CheckedAt != nil && *a.CheckedAt > last {
			last = *a.CheckedAt
		}
		out = append(out, notifications.AccountFact{ID: a.ID, Name: a.Name, LastImportDate: dates.Format(last.Time())})
	}
	return out, err
}

const lowBalanceDays = 30

// lowBalanceFacts is the forecast's own low-balance warnings.
func lowBalanceFacts(ctx context.Context, userID, today string) ([]notifications.LowBalanceFact, error) {
	ids, err := db.All[string](ctx, "SELECT id FROM accounts WHERE user_id = ? AND type = 'credit_card'", userID)
	if err != nil {
		return nil, err
	}
	cards := jsonx.NewSet(ids...)
	view, err := forecast.Load(ctx, userID, today, lowBalanceDays)
	if err != nil {
		return nil, err
	}
	out := []notifications.LowBalanceFact{}
	for _, a := range view.Accounts {
		// A credit card is below zero by design: only a limit set for it counts.
		w := a.Warning
		if w == nil || a.Threshold == nil && cards.Has(a.AccountID) {
			continue
		}
		out = append(out, notifications.LowBalanceFact{AccountID: a.AccountID, Name: a.Name, Currency: a.Currency,
			Date: w.Date, Balance: w.Balance, Negative: w.Negative, Already: w.Date == today && a.StartBalance < w.Limit})
	}
	return out, nil
}

func pillar3aFact(ctx context.Context, userID, today string) (*notifications.Pillar3aFact, error) {
	if today[5:7] != "12" {
		return nil, nil
	}
	overview, err := holdings.Pillar3aOverview(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	// Payments are kept per portfolio: without an open one, what is left is unknown.
	open := false
	for _, p := range overview.Portfolios {
		open = open || !p.Archived && p.ClosedOn == nil
	}
	if !open {
		return nil, nil
	}
	for _, y := range overview.Years {
		if y.Year == dates.Parse(today).Year() {
			if y.LimitUnconfirmed || y.Gap <= 0 {
				break
			}
			return &notifications.Pillar3aFact{Year: y.Year, Left: y.Gap}, nil
		}
	}
	return nil, nil
}

// gatherFacts also hands back the bill views it read, when it read any.
func gatherFacts(ctx context.Context, userID string, settings notifications.TriggerSettings, today string) (notifications.Facts, []bills.WithStatus, error) {
	facts := notifications.Facts{Today: today, Month: today[:7], Bills: []notifications.BillFact{},
		Budgets: []notifications.BudgetFact{}, Accounts: []notifications.AccountFact{}, LowBalances: []notifications.LowBalanceFact{},
		Cancellations: []notifications.CancelFact{}}
	var views []bills.WithStatus
	var err error
	if settings.BudgetEnabled {
		report, err := budgets.BudgetReport(ctx, userID, facts.Month, "share")
		if err != nil {
			return facts, nil, err
		}
		for _, c := range report.Currencies {
			for _, r := range c.Rows {
				facts.Budgets = append(facts.Budgets, notifications.BudgetFact{BudgetID: r.BudgetID, CategoryName: r.CategoryName,
					Budget: r.Budget, Spent: r.Spent, Currency: c.Currency})
			}
			for _, r := range c.Yearly.Rows {
				facts.Budgets = append(facts.Budgets, notifications.BudgetFact{BudgetID: r.BudgetID, CategoryName: r.CategoryName,
					Budget: r.Budget, Spent: r.Spent, Currency: c.Currency, Yearly: true})
			}
		}
	}
	if settings.BillDueEnabled || settings.BillOverdueEnabled {
		if views, err = bills.Views(ctx, userID, today); err != nil {
			return facts, nil, err
		}
		for _, b := range views {
			fact := notifications.BillFact{ID: b.ID, CreditorName: b.CreditorName, InvoiceNumber: b.InvoiceNumber, Kind: b.Kind,
				Status: b.Status, Remaining: b.Remaining, Currency: b.Currency, DueDate: b.DueDate, Overdue: b.Overdue}
			if b.DueInDays != nil {
				fact.DueInDays = new(int(*b.DueInDays))
			}
			facts.Bills = append(facts.Bills, fact)
		}
	}
	if settings.StaleImportEnabled {
		if facts.Accounts, err = accountFacts(ctx, userID); err != nil {
			return facts, nil, err
		}
	}
	if settings.LowBalanceEnabled {
		if facts.LowBalances, err = lowBalanceFacts(ctx, userID, today); err != nil {
			return facts, nil, err
		}
	}
	if settings.Pillar3aEnabled {
		if facts.Pillar3a, err = pillar3aFact(ctx, userID, today); err != nil {
			return facts, nil, err
		}
	}
	if settings.CancelByEnabled {
		var deadlines []recurring.CancelDeadline
		deadlines, err = recurring.CancelDeadlines(ctx, userID, today, settings.CancelByDays)
		for _, d := range deadlines {
			facts.Cancellations = append(facts.Cancellations, notifications.CancelFact(d))
		}
	}
	return facts, views, err
}

// GatherFacts collects what the triggers of a user's settings look at, as of
// now. It is what notifications.Register takes.
func GatherFacts(ctx context.Context, userID string, settings notifications.TriggerSettings) (notifications.Facts, error) {
	facts, _, err := gatherFacts(ctx, userID, settings, clock.Today())
	return facts, err
}
