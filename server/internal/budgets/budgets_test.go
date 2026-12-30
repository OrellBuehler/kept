package budgets_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

type household struct {
	t             *testing.T
	ctx           context.Context
	user, account string
}

func seed(t *testing.T) household {
	t.Helper()
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	previous := db.Use(d)
	t.Cleanup(func() { db.Use(previous); _ = d.Close() })
	user := must[string](t)(db.Insert(ctx, "users", db.Values{"username": "someone", "password_hash": "x", "role": "member"}))
	account := must[*ledger.AccountView](t)(ledger.CreateAccount(ctx, user, ledger.AccountInput{Name: "Checking", Type: "checking", Currency: "CHF"})).ID
	return household{t, ctx, user, account}
}

func (h household) category(name string, parent *string) string {
	h.t.Helper()
	return must[*ledger.CategoryView](h.t)(ledger.CreateCategory(h.ctx, h.user, ledger.CategoryInput{Name: name, Kind: "expense", ParentID: parent})).ID
}

func (h household) spend(date, category string, amount int64) {
	h.t.Helper()
	text := "Example payment"
	must[*ledger.TransactionView](h.t)(ledger.CreateManualTransaction(h.ctx, h.user, h.account,
		ledger.TransactionInput{BookingDate: date, Amount: -amount, Description: &text}, &category, nil, false))
}

func (h household) budget(category string, amount int64, period string) *budgets.BudgetView {
	h.t.Helper()
	return must[*budgets.BudgetView](h.t)(budgets.CreateBudget(h.ctx, h.user, budgets.BudgetInput{CategoryID: category, Currency: "CHF", Amount: amount, Period: period}))
}

// report is the one currency of a month's report as text: "Name spent/budget" for each row.
func (h household) report(month string) (monthly, yearly, unbudgeted string) {
	h.t.Helper()
	r := must[*budgets.Report](h.t)(budgets.BudgetReport(h.ctx, h.user, month, ""))
	if len(r.Currencies) != 1 {
		h.t.Fatalf("%d currencies", len(r.Currencies))
	}
	section := func(s budgets.Section) string {
		var out []string
		for _, row := range s.Rows {
			if row.Remaining != row.Budget-row.Spent || row.Over != (row.Spent > row.Budget) {
				h.t.Errorf("%+v", row)
			}
			out = append(out, fmt.Sprintf("%s %d/%d", row.CategoryName, row.Spent, row.Budget))
		}
		return fmt.Sprintf("%s = %d/%d", strings.Join(out, ", "), s.TotalSpent, s.TotalBudget)
	}
	var rest []string
	for _, row := range r.Currencies[0].Unbudgeted {
		rest = append(rest, fmt.Sprintf("%s %d", row.CategoryName, row.Spent))
	}
	return section(r.Currencies[0].Section), section(r.Currencies[0].Yearly), strings.Join(rest, ", ")
}

func TestYearlyBudgets(t *testing.T) {
	h := seed(t)
	expect := func(month, monthly, yearly, unbudgeted string) {
		t.Helper()
		if m, y, u := h.report(month); m != monthly || y != yearly || u != unbudgeted {
			t.Errorf("%s:\n got %q %q %q\nwant %q %q %q", month, m, y, u, monthly, yearly, unbudgeted)
		}
	}
	home := h.category("Home", nil)
	insurance := h.category("Insurance", &home)
	repairs := h.category("Repairs", &home)
	travel := h.category("Travel", nil)
	flights := h.category("Flights", &travel)
	gifts := h.category("Gifts", nil)

	h.spend("2025-12-31", insurance, 5_000)
	h.spend("2026-01-01", insurance, 20_000)
	h.spend("2026-03-10", insurance, 100_000)
	h.spend("2026-03-31", repairs, 3_000)
	h.spend("2026-04-01", insurance, 7_000)
	h.spend("2026-02-10", flights, 40_000)
	h.spend("2026-03-12", flights, 9_000)
	h.spend("2026-03-15", travel, 1_000)
	h.spend("2026-03-20", gifts, 500)

	h.budget(home, 10_000, "")
	expect("2026-03", "Home 103000/10000 = 103000/10000", " = 0/0", "Flights 9000, Travel 1000, Gifts 500")

	// The annual bill leaves the month of its parent once it has a yearly budget.
	h.budget(insurance, 130_000, budgets.Year)
	expect("2026-03", "Home 3000/10000 = 3000/10000", "Insurance 120000/130000 = 120000/130000", "Flights 9000, Travel 1000, Gifts 500")
	expect("2026-01", "Home 0/10000 = 0/10000", "Insurance 20000/130000 = 20000/130000", "")
	expect("2026-12", "Home 0/10000 = 0/10000", "Insurance 127000/130000 = 127000/130000", "")
	expect("2025-12", "Home 0/10000 = 0/10000", "Insurance 5000/130000 = 5000/130000", "")

	// A yearly budget has all of its subcategories in it, also those with a budget of their own.
	h.budget(travel, 60_000, budgets.Year)
	h.budget(flights, 8_000, budgets.Month)
	expect("2026-03", "Home 3000/10000, Flights 9000/8000 = 12000/18000",
		"Insurance 120000/130000, Travel 50000/60000 = 170000/190000", "Gifts 500")
}

func TestYearlySubcategoryIsCoveredByAYearlyParent(t *testing.T) {
	h := seed(t)
	home := h.category("Home", nil)
	insurance := h.category("Insurance", &home)
	h.spend("2026-03-10", insurance, 100)
	h.budget(home, 1_000, budgets.Year)
	h.budget(insurance, 500, budgets.Year)
	if _, yearly, _ := h.report("2026-05"); yearly != "Home 100/1000, Insurance 100/500 = 100/1000" {
		t.Error(yearly)
	}
}

func TestPeriodOfABudget(t *testing.T) {
	h := seed(t)
	home := h.category("Home", nil)
	parse := func(period ...string) (budgets.BudgetInput, *form.Parser) {
		q := url.Values{"categoryId": {home}, "currency": {"CHF"}, "amount": {"12.00"}}
		if len(period) > 0 {
			q.Set("period", period[0])
		}
		p := form.ParseQuery(q)
		return budgets.ParseBudget(p), p
	}

	unsent, _ := parse()
	made := must[*budgets.BudgetView](t)(budgets.CreateBudget(h.ctx, h.user, unsent))
	if made.Period != budgets.Month {
		t.Errorf("a new budget of an older app is %q", made.Period)
	}
	yearly, _ := parse("year")
	if changed := must[*budgets.BudgetView](t)(budgets.UpdateBudget(h.ctx, h.user, made.ID, yearly)); changed.Period != budgets.Year {
		t.Errorf("changed to %q", changed.Period)
	}
	if log := must[string](t)(db.Value[string](h.ctx, "SELECT after FROM change_log WHERE action = 'budget.update'")); !strings.Contains(log, `"period":"year"`) {
		t.Error(log)
	}
	if kept := must[*budgets.BudgetView](t)(budgets.UpdateBudget(h.ctx, h.user, made.ID, unsent)); kept.Period != budgets.Year {
		t.Errorf("a form without the period made it %q", kept.Period)
	}
	if _, err := budgets.CreateBudget(h.ctx, h.user, unsent); !errs.Is(err, errs.Conflict) || !strings.Contains(err.Error(), "yearly budget") {
		t.Errorf("a second budget for the category: %v", err)
	}
	if _, p := parse("week"); p.OK() || p.Errors().JSONObject() == nil {
		t.Error("takes any period")
	}
}
