// Package budgets answers the budgets page.
package budgets

import (
	"context"
	"regexp"

	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var (
	monthPattern = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	budgetFields = []string{"categoryId", "currency", "amount"}
)

type update struct {
	ID    string
	Input budgets.BudgetInput
}

// hasShared: whether an open account is shared, or a shared account, archived
// or not, has payments in the month or the one before; and the currencies of
// all accounts.
func hasShared(ctx context.Context, userID, month string) (bool, []string, error) {
	type account struct {
		Currency string `db:"currency"`
		Archived bool   `db:"archived"`
		ShareBps int64  `db:"share_bps"`
	}
	accounts, err := db.All[account](ctx, "SELECT currency, archived, share_bps FROM accounts WHERE user_id = ?", userID)
	if err != nil {
		return false, nil, err
	}
	shared := false
	currencies := jsonx.Set{}
	for _, a := range accounts {
		currencies.Add(a.Currency)
		shared = shared || (!a.Archived && a.ShareBps < 10_000)
	}
	if !shared {
		first, _ := dates.MonthBounds(dates.PreviousMonth(month))
		_, last := dates.MonthBounds(month)
		payment, err := db.First[string](ctx, "SELECT t.id FROM transactions t INNER JOIN accounts a ON a.id = t.account_id"+
			" WHERE t.user_id = ? AND a.user_id = ? AND a.share_bps < 10000 AND t.booking_date >= ? AND t.booking_date <= ? LIMIT 1",
			userID, userID, first, last)
		if err != nil {
			return false, nil, err
		}
		shared = payment != nil
	}
	return shared, currencies.Sorted(), nil
}

func load(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	month := e.Query("month")
	if !monthPattern.MatchString(month) {
		month = today[:7]
	}
	categories, err := ledger.ListCategories(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	shared, currencies, err := hasShared(e.Ctx, user.ID, month)
	if err != nil {
		return nil, err
	}
	basis := money.ParseBasis(e.Query("basis"), "share")
	report, err := budgets.BudgetReport(e.Ctx, user.ID, month, basis)
	if err != nil {
		return nil, err
	}
	return web.M{
		"month":         month,
		"basis":         basis,
		"hasShared":     shared,
		"currentMonth":  today[:7],
		"previousMonth": dates.AddMonth(month, -1),
		"nextMonth":     dates.AddMonth(month, 1),
		"report":        report,
		"categories":    categories,
		"currencies":    currencies,
	}, nil
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/budgets",
		App:   "budgets",
		Load:  load,
		Actions: map[string]web.Action{
			"createBudget": web.FormAction("createBudget", budgetFields, budgets.ParseBudget,
				func(e *web.Event, userID string, in budgets.BudgetInput) (web.M, error) {
					_, err := budgets.CreateBudget(e.Ctx, userID, in)
					return nil, err
				}),
			"updateBudget": web.FormAction("updateBudget", append([]string{"id"}, budgetFields...),
				func(p *form.Parser) update {
					in := budgets.ParseBudget(p)
					return update{form.ID(p, "id"), in}
				},
				func(e *web.Event, userID string, in update) (web.M, error) {
					_, err := budgets.UpdateBudget(e.Ctx, userID, in.ID, in.Input)
					return nil, err
				}),
			"deleteBudget": web.FormAction("deleteBudget", []string{"id"}, func(p *form.Parser) string { return form.ID(p, "id") },
				func(e *web.Event, userID, id string) (web.M, error) {
					return nil, budgets.DeleteBudget(e.Ctx, userID, id)
				}),
		},
	})
}
