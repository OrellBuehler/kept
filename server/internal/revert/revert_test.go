package revert_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/goals"
	"github.com/OrellBuehler/kept/server/internal/imports"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/pension"
	"github.com/OrellBuehler/kept/server/internal/revert"
	"github.com/OrellBuehler/kept/server/internal/transfers"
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

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The changes the recorded calls never undo.
func TestRevertUnrecorded(t *testing.T) {
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	check(t, err)
	ctx := context.Background()
	check(t, d.Migrate(ctx))
	previous := db.Use(d)
	defer func() { db.Use(previous); _ = d.Close() }()

	user := must[string](t)(db.Insert(ctx, "users", db.Values{"username": "someone", "password_hash": "x", "role": "member"}))

	// undo reverts the newest open entry of an action and returns what the revert wrote.
	undo := func(t *testing.T, action string) revert.Entry {
		t.Helper()
		id := must[string](t)(db.Value[string](ctx, "SELECT id FROM change_log WHERE user_id = ? AND action = ? AND reverted_at IS NULL AND revert_of_entry_id IS NULL ORDER BY seq DESC LIMIT 1", user, action))
		return must[revert.Result](t)(revert.RevertChange(ctx, user, id)).Entry
	}
	value := func(t *testing.T, query string, args ...any) string {
		t.Helper()
		v := must[*string](t)(db.First[string](ctx, query, args...))
		if v == nil {
			return "<none>"
		}
		return *v
	}
	expect := func(t *testing.T, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	account := func(name string) string {
		return must[*ledger.AccountView](t)(ledger.CreateAccount(ctx, user, ledger.AccountInput{Name: name, Type: "savings", Currency: "CHF"})).ID
	}
	first, second := account("First"), account("Second")

	t.Run("category update", func(t *testing.T) {
		c := must[*ledger.CategoryView](t)(ledger.CreateCategory(ctx, user, ledger.CategoryInput{Name: "Food", Kind: "expense"}))
		must[*ledger.CategoryView](t)(ledger.UpdateCategory(ctx, user, c.ID, ledger.CategoryInput{Name: "Groceries", Kind: "expense"}))
		expect(t, undo(t, "category.update").Action, "category.update")
		expect(t, value(t, "SELECT name FROM categories WHERE id = ?", c.ID), "Food")
	})

	t.Run("yearly budget of a deleted category", func(t *testing.T) {
		c := must[*ledger.CategoryView](t)(ledger.CreateCategory(ctx, user, ledger.CategoryInput{Name: "Insurance", Kind: "expense"}))
		must[*budgets.BudgetView](t)(budgets.CreateBudget(ctx, user, budgets.BudgetInput{CategoryID: c.ID, Currency: "CHF", Amount: 100, Period: budgets.Year}))
		check(t, ledger.DeleteCategory(ctx, user, c.ID))
		undo(t, "category.delete")
		expect(t, value(t, "SELECT period FROM budgets WHERE category_id = ?", c.ID), budgets.Year)
	})

	t.Run("savings goal", func(t *testing.T) {
		name := "SELECT name FROM savings_goals WHERE user_id = ?"
		in := goals.Input{Name: "Trip", AccountID: first, Target: "100"}
		id := must[string](t)(goals.CreateGoal(ctx, user, in, ""))
		expect(t, undo(t, "savings_goal.create").Action, "savings_goal.delete")
		expect(t, value(t, name, user), "<none>")

		id = must[string](t)(goals.CreateGoal(ctx, user, in, ""))
		in.Name, in.AccountID = "Holiday", second
		check(t, goals.UpdateGoal(ctx, user, id, in, ""))
		expect(t, undo(t, "savings_goal.update").Action, "savings_goal.update")
		expect(t, value(t, name, user), "Trip")
		expect(t, value(t, "SELECT account_id FROM savings_goals WHERE id = ?", id), first)

		check(t, goals.DeleteGoal(ctx, user, id))
		expect(t, undo(t, "savings_goal.delete").Action, "savings_goal.create")
		expect(t, value(t, name, user), "Trip")
	})

	t.Run("pension", func(t *testing.T) {
		kind := "amount"
		amount, other := int64(200_000), int64(300_000)
		check(t, pension.SaveProfile(ctx, user, pension.Profile{AhvSource: &kind, AhvMonthly: &amount}))
		check(t, pension.SaveProfile(ctx, user, pension.Profile{AhvSource: &kind, AhvMonthly: &other}))
		expect(t, undo(t, "pension_profile.update").Action, "pension_profile.update")
		if got := must[int64](t)(db.Value[int64](ctx, "SELECT ahv_monthly FROM pension_profiles WHERE user_id = ?", user)); got != amount {
			t.Errorf("monthly pension %d", got)
		}
		before, after, married := "BE", "ZH", true
		check(t, pension.SaveProfile(ctx, user, pension.Profile{AhvSource: &kind, AhvMonthly: &amount, Canton: &before}))
		check(t, pension.SaveProfile(ctx, user, pension.Profile{AhvSource: &kind, AhvMonthly: &amount, Canton: &after, Married: &married}))
		undo(t, "pension_profile.update")
		if got := must[pension.Profile](t)(pension.GetProfile(ctx, user)); got.Canton == nil || *got.Canton != before || got.Married != nil {
			t.Errorf("got %+v", got)
		}

		count := func() string {
			return value(t, "SELECT CAST(count(*) AS TEXT) FROM pension_certificates WHERE user_id = ?", user)
		}
		name := "Fund"
		in := pension.CertificateInput{AccountName: &name, AsOf: "2026-01-01", Savings: 100, Projected: 200,
			Early: []pension.EarlyRetirement{{Age: 60, Capital: 150}}}
		saved := must[pension.Saved](t)(pension.SaveCertificate(ctx, user, in))
		expect(t, undo(t, "pension_certificate.create").Action, "pension_certificate.delete")
		expect(t, count(), "0")

		in.AccountName, in.AccountID, in.AsOf = nil, &saved.AccountID, "2026-02-01"
		saved = must[pension.Saved](t)(pension.SaveCertificate(ctx, user, in))
		check(t, pension.DeleteCertificate(ctx, user, saved.CertificateID))
		expect(t, undo(t, "pension_certificate.delete").Action, "pension_certificate.create")
		expect(t, count(), "1")
		expect(t, value(t, "SELECT CAST(capital AS TEXT) FROM pension_early_values WHERE certificate_id = ?", saved.CertificateID), "150")
	})

	t.Run("transfer", func(t *testing.T) {
		payment := func(accountID string, amount int64) string {
			return must[*ledger.TransactionView](t)(ledger.CreateManualTransaction(ctx, user, accountID, ledger.TransactionInput{BookingDate: "2026-03-01", Amount: amount}, nil, nil, false)).ID
		}
		out, in := payment(first, -500), payment(second, 500)
		id := must[string](t)(transfers.LinkManually(ctx, user, out, in))
		status := "SELECT status FROM transfers WHERE id = ?"
		expect(t, undo(t, "transfer.create").Action, "transfer.delete")
		expect(t, value(t, status, id), "dismissed")

		id = must[string](t)(transfers.LinkManually(ctx, user, out, in))
		check(t, transfers.Unlink(ctx, user, id))
		expect(t, undo(t, "transfer.delete").Action, "transfer.create")
		expect(t, value(t, status, id), "linked")
	})

	t.Run("csv profile", func(t *testing.T) {
		save := func(name string) {
			must[*imports.SavedCsvProfile](t)(imports.SaveCsvProfile(ctx, user, first, name,
				json.RawMessage(`{"amountMode":"single","defaultCurrency":"CHF","columns":{"bookingDate":"Date","amount":"Amount"}}`)))
		}
		name := "SELECT name FROM csv_profiles WHERE user_id = ?"
		save("One")
		expect(t, undo(t, "csv_profile.create").Action, "csv_profile.delete")
		expect(t, value(t, name, user), "<none>")

		save("One")
		save("Two")
		expect(t, undo(t, "csv_profile.update").Action, "csv_profile.update")
		expect(t, value(t, name, user), "One")

		// Nothing deletes a mapping by itself, but the log knows the action.
		id := value(t, "SELECT id FROM csv_profiles WHERE user_id = ?", user)
		check(t, db.Tx(ctx, func(ctx context.Context) error {
			if _, err := db.Delete(ctx, "csv_profiles", "id = ?", id); err != nil {
				return err
			}
			_, err := audit.Record(ctx, audit.Entry{UserID: user, Action: "csv_profile.delete", EntityID: id,
				Before: audit.Snapshot{"accountId": first, "name": "One", "profile": "{}"}})
			return err
		}))
		expect(t, undo(t, "csv_profile.delete").Action, "csv_profile.create")
		expect(t, value(t, name, user), "One")
	})
}
