package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/example"
	"github.com/OrellBuehler/kept/server/internal/forecast"
	"github.com/OrellBuehler/kept/server/internal/goals"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/scopes"
	"github.com/OrellBuehler/kept/server/internal/tax"
	"github.com/OrellBuehler/kept/server/internal/web"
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

// world is one owner with two accounts, two categories and one payment for each
// pairing, and a second owner. Everything carries a word that says where it
// belongs: "Zacc" outside the account restriction, "Zcat" outside the category
// restriction, "Zother" another user's.
type world struct {
	user, checking, savings, food, rent string
	payments                            [4]string
	billOne, billTwo                    string
	hiddenAllocation                    string
	others                              []string
}

func seed(t *testing.T) *world {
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

	w := &world{}
	user := func(name string) string {
		return must[string](t)(db.Insert(ctx, "users", db.Values{"username": name, "password_hash": "x", "role": "member"}))
	}
	account := func(uid, name string) string {
		return must[*ledger.AccountView](t)(ledger.CreateAccount(ctx, uid, ledger.AccountInput{Name: name, Type: "savings", Currency: "CHF"})).ID
	}
	category := func(uid, name string) string {
		return must[*ledger.CategoryView](t)(ledger.CreateCategory(ctx, uid, ledger.CategoryInput{Name: name, Kind: "expense"})).ID
	}
	text := func(s string) *string { return &s }
	payment := func(uid, account, category, mark string, amount int64) string {
		v := must[*ledger.TransactionView](t)(ledger.CreateManualTransaction(ctx, uid, account, ledger.TransactionInput{
			BookingDate: "2026-03-10", Amount: -amount, CounterpartyName: text("Payee " + mark), Description: text("Desc " + mark),
			CounterpartyIBAN: text(example.Value("IBAN_CH")),
		}, &category, nil, false))
		if err := ledger.SetTransactionNote(ctx, uid, v.ID, text("Note "+mark)); err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	bill := func(uid, mark string, amount int64) string {
		return must[bills.View](t)(bills.Create(ctx, uid, bills.Input{
			Kind: "invoice", CreditorName: text("Creditor " + mark), InvoiceNumber: text("INV-" + mark), Amount: &amount,
			Currency: "CHF", DueDate: text("2026-04-01"), Notes: text("Note bill " + mark),
		}, bills.CreateOptions{})).ID
	}

	w.user = user("owner")
	w.checking, w.savings = account(w.user, "Checking"), account(w.user, "Zacc-savings")
	w.food, w.rent = category(w.user, "Food"), category(w.user, "Zcat-rent")
	w.payments = [4]string{
		payment(w.user, w.checking, w.food, "one", 777111),
		payment(w.user, w.checking, w.rent, "Zcat-two", 777222),
		payment(w.user, w.savings, w.food, "Zacc-three", 777333),
		payment(w.user, w.savings, w.rent, "Zacc-Zcat-four", 777444),
	}
	w.billOne, w.billTwo = bill(w.user, "one", 888111), bill(w.user, "two", 777111)
	w.hiddenAllocation = must[bills.Created](t)(bills.Allocate(ctx, w.user, w.billOne, w.payments[3], 70707, "user")).ID
	must[bills.Created](t)(bills.Allocate(ctx, w.user, w.billOne, w.payments[0], 60606, "user"))
	for _, r := range []ledger.RuleInput{
		{CategoryID: w.food, Priority: 100, CounterpartyContains: text("rule-food")},
		{CategoryID: w.rent, Priority: 100, CounterpartyContains: text("Zcat-rule")},
	} {
		must[*ledger.CategoryRule](t)(ledger.CreateRule(ctx, w.user, r))
	}
	for category, period := range map[string]string{w.food: budgets.Month, w.rent: budgets.Year} {
		must[*budgets.BudgetView](t)(budgets.CreateBudget(ctx, w.user, budgets.BudgetInput{CategoryID: category, Currency: "CHF", Amount: 777111, Period: period}))
	}
	must[string](t)(goals.CreateGoal(ctx, w.user, goals.Input{Name: "Holiday", AccountID: w.checking, Target: "100"}, ""))
	must[string](t)(goals.CreateGoal(ctx, w.user, goals.Input{Name: "Zacc-goal", AccountID: w.savings, Target: "100"}, ""))
	must[*forecast.PlannedItemView](t)(forecast.CreatePlannedItem(ctx, w.user, forecast.PlannedItemInput{
		Label: "Zacc-planned", Date: "2026-04-05", Direction: "expense", Amount: "1.00", AccountID: &w.savings,
	}))
	year := int64(2026)
	must[*tax.YearView](t)(tax.UpsertTaxYear(ctx, w.user, tax.YearInput{Year: year, Currency: "CHF", Authority: text("Office")}))
	if err := tax.SetTransactionTaxYear(ctx, w.user, w.payments[0], &year); err != nil {
		t.Fatal(err)
	}

	other := user("another")
	account2, category2 := account(other, "Zother-account"), category(other, "Zother-category")
	w.others = []string{
		account2, category2,
		payment(other, account2, category2, "Zother", 999111),
		bill(other, "Zother", 999111),
	}
	return w
}

type call struct {
	name string
	args map[string]any
}

// calls names every tool, reads before writes, with ids inside and outside a restriction.
func calls(w *world, changes []string) []call {
	var out []call
	add := func(name string, args map[string]any) { out = append(out, call{name, args}) }
	accounts := []string{w.checking, w.savings, w.others[0]}
	categories := []string{w.food, w.rent, w.others[1]}
	payments := append(slices.Clone(w.payments[:]), w.others[2])
	billIDs := []string{w.billOne, w.billTwo, w.others[3]}

	for _, name := range []string{"whoami", "list_bills", "list_match_suggestions", "list_transactions", "list_accounts", "get_balances",
		"get_net_worth", "list_categories", "list_category_rules", "list_savings_goals", "get_budgets", "list_recurring_payments",
		"get_forecast", "list_upcoming_payments", "list_planned_items", "get_investments", "get_pillar3a", "list_tax_years", "list_changes"} {
		add(name, map[string]any{})
	}
	add("get_tax_year", map[string]any{"year": 2026.0})
	for _, id := range billIDs {
		add("get_bill", map[string]any{"billId": id})
		add("list_payment_candidates", map[string]any{"billId": id})
		add("list_match_suggestions", map[string]any{"billId": id})
	}
	for _, id := range payments {
		add("get_transaction", map[string]any{"paymentId": id})
	}
	for _, id := range accounts {
		add("list_transactions", map[string]any{"accountId": id})
	}
	for _, id := range categories {
		add("list_transactions", map[string]any{"categoryId": id})
	}
	for _, sort := range []string{"date", "amount", "counterparty", "account"} {
		add("list_transactions", map[string]any{"sort": sort})
	}
	for _, q := range []string{"Zacc", "Zcat", "Zother", "Payee"} {
		add("list_transactions", map[string]any{"q": q})
		add("list_bills", map[string]any{"q": q})
	}

	for _, id := range payments[1:] {
		add("update_transaction", map[string]any{"paymentId": id, "note": "changed"})
		add("update_transactions", map[string]any{"changes": []any{map[string]any{"paymentId": id, "categoryId": w.food}}})
		add("allocate_payment", map[string]any{"billId": w.billTwo, "paymentId": id, "amount": "1.00"})
		add("dismiss_suggestion", map[string]any{"billId": w.billTwo, "paymentId": id})
	}
	add("update_transaction", map[string]any{"paymentId": w.payments[0], "categoryId": w.rent})
	add("update_transaction", map[string]any{"paymentId": w.payments[0], "note": "mine"})
	add("update_transactions", map[string]any{"changes": []any{map[string]any{"paymentId": w.payments[0], "note": "mine too"}}})
	add("create_bill", map[string]any{"creditorName": "New", "amount": "1.00", "expectedAccountId": w.savings})
	add("create_bill", map[string]any{"creditorName": "New", "amount": "1.00"})
	for _, id := range billIDs[1:] {
		add("update_bill", map[string]any{"billId": id, "message": "changed"})
		add("set_bill_cancelled", map[string]any{"billId": id, "cancelled": false})
	}
	add("update_bill", map[string]any{"billId": w.billTwo, "expectedAccountId": w.savings})
	add("delete_bill", map[string]any{"billId": w.billOne})
	add("delete_bill", map[string]any{"billId": w.others[3]})
	add("remove_allocation", map[string]any{"allocationId": w.hiddenAllocation})
	add("run_auto_match", map[string]any{})
	add("create_category", map[string]any{"name": "Extra", "kind": "expense"})
	add("update_category", map[string]any{"categoryId": w.others[1], "name": "Taken"})
	add("delete_category", map[string]any{"categoryId": w.others[1]})
	add("create_category_rule", map[string]any{"categoryId": w.others[1], "counterpartyContains": "x"})
	add("update_category_rule", map[string]any{"ruleId": "missing"})
	add("delete_category_rule", map[string]any{"ruleId": "missing"})
	add("apply_category_rules", map[string]any{})
	add("list_changes", map[string]any{})
	for _, id := range changes {
		add("revert_change", map[string]any{"changeId": id})
		add("revert_changes", map[string]any{"changeIds": []any{id}})
	}
	add("delete_bill", map[string]any{"billId": w.billTwo})
	return out
}

func rowsOutside(t *testing.T, ids ...string) string {
	t.Helper()
	ctx := context.Background()
	var out []string
	for _, id := range ids {
		v := must[*string](t)(db.First[string](ctx, "SELECT COALESCE(note, '') || '|' || COALESCE(category_id, '') FROM transactions WHERE id = ?", id))
		n := must[*int](t)(db.First[int](ctx, "SELECT COUNT(*) FROM bill_allocations WHERE transaction_id = ?", id))
		out = append(out, *v+"|"+jsonxString(*n))
	}
	return strings.Join(out, "\n")
}

func jsonxString(v any) string { return string(jsonx.Marshal(v)) }

func TestRestrictedGrantsSeeNothingOutside(t *testing.T) {
	cases := []struct {
		name  string
		limit func(w *world, c *auth.CredentialAuth)
		// forbidden words must not appear in any answer; untouched payments must not change.
		forbidden func(w *world) []string
		untouched func(w *world) []string
	}{
		{
			"accounts",
			func(w *world, c *auth.CredentialAuth) { c.AccountIDs = scopes.List{w.checking} },
			func(w *world) []string {
				return []string{"Zacc", "7773.33", "777333", "7774.44", "777444", w.payments[2], w.payments[3]}
			},
			func(w *world) []string { return w.payments[2:] },
		},
		{
			"categories",
			func(w *world, c *auth.CredentialAuth) { c.CategoryIDs = scopes.List{w.food} },
			func(w *world) []string {
				return []string{"Zcat", "7772.22", "777222", "7774.44", "777444", w.payments[1], w.payments[3]}
			},
			func(w *world) []string { return []string{w.payments[1], w.payments[3]} },
		},
		{
			"hidden fields",
			func(_ *world, c *auth.CredentialAuth) { c.HiddenFields = scopes.HiddenFields },
			func(*world) []string {
				return []string{"Payee ", "Creditor ", "INV-", "Desc ", "Note ", example.Value("IBAN_CH"), "7771.", "7772.", "8881.", "707.07", "606.06"}
			},
			func(*world) []string { return nil },
		},
		{
			"nothing but the owner's",
			func(*world, *auth.CredentialAuth) {},
			func(*world) []string { return nil },
			func(*world) []string { return nil },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := seed(t)
			credential := auth.CredentialAuth{ID: db.ID(), UserID: w.user, Name: "probe", Scopes: scopes.All}
			tc.limit(w, &credential)
			grant := auth.GrantFromAPIToken(credential)
			ctx := audit.As(context.Background(), grant.Actor(audit.MCP))
			s := &session{e: &web.Event{Ctx: ctx, Grant: grant}, grant: grant, origin: "http://kept.test", today: "2026-03-25"}
			forbidden := append(tc.forbidden(w), "Zother")
			before := rowsOutside(t, append(tc.untouched(w), w.others[2])...)
			called := map[string]bool{}
			var seen strings.Builder

			run := func(list []call) {
				for _, c := range list {
					result, failed := s.call(message{method: "tools/call", params: map[string]any{"name": c.name, "arguments": c.args}})
					if failed != nil {
						t.Fatalf("%s: %s", c.name, failed.Message)
					}
					called[c.name] = true
					answer := jsonxString(result)
					if strings.Contains(answer, "An unexpected error occurred.") {
						t.Errorf("%s %v failed unexpectedly", c.name, c.args)
					}
					// A refusal may repeat an id that was sent.
					seen.WriteString(answer)
					sent := jsonxString(c.args)
					for _, word := range forbidden {
						if strings.Contains(answer, word) && !strings.Contains(sent, word) {
							t.Errorf("%s %v shows %q: %s", c.name, c.args, word, answer)
						}
					}
				}
			}
			run(calls(w, nil))
			own := must[[]string](t)(db.All[string](context.Background(), "SELECT id FROM change_log WHERE actor_token_id = ? ORDER BY seq DESC", credential.ID))
			all := must[[]string](t)(db.All[string](context.Background(), "SELECT id FROM change_log WHERE actor_token_id IS NULL ORDER BY seq LIMIT 3"))
			run(calls(w, append(all, own...)))

			for _, tool := range Tools() {
				if !called[tool.Wire.Name] {
					t.Errorf("%s is not probed", tool.Wire.Name)
				}
			}
			// The control: what the other cases forbid is there to be seen.
			if tc.name == "nothing but the owner's" {
				for _, word := range []string{"Zacc", "Zcat", "Payee ", "Creditor ", "INV-", "Desc ", "Note ", "7771.", "7772.", "7773.33", "7774.44", "8881.", "707.07", "606.06"} {
					if !strings.Contains(seen.String(), word) {
						t.Errorf("no answer shows %q: the probe cannot see a leak of it", word)
					}
				}
			} else {
				if after := rowsOutside(t, append(tc.untouched(w), w.others[2])...); after != before {
					t.Errorf("payments outside the grant changed:\n%s\n%s", before, after)
				}
			}
		})
	}
}

func TestBudgetsOfTheYear(t *testing.T) {
	w := seed(t)
	grant := auth.GrantFromAPIToken(auth.CredentialAuth{ID: db.ID(), UserID: w.user, Name: "probe", Scopes: scopes.All})
	s := &session{e: &web.Event{Ctx: context.Background(), Grant: grant}, grant: grant, origin: "http://kept.test", today: "2026-05-25"}
	result, failed := s.call(message{method: "tools/call", params: map[string]any{"name": "get_budgets", "arguments": map[string]any{}}})
	if failed != nil {
		t.Fatal(failed.Message)
	}
	// The payments are of March: in May only the yearly budget still counts them.
	yearly := `"yearly":{"totalBudget":"7771.11","totalSpent":"15546.66","budgets":[{"categoryId":"` + w.rent +
		`","category":"Zcat-rent","budget":"7771.11","spent":"15546.66","remaining":"-7775.55","over":true}]}`
	if got := jsonxString(result); !strings.Contains(got, yearly) || !strings.Contains(got, `"budget":"7771.11","spent":"0.00"`) {
		t.Error(got)
	}
}

func TestEveryToolHasAHandlerAndARedaction(t *testing.T) {
	for _, tool := range Tools() {
		name := tool.Wire.Name
		if handlers[name] == nil {
			t.Errorf("%s has no handler", name)
		}
		if _, ok := redactions[name]; !ok {
			t.Errorf("%s has no redaction entry", name)
		}
		if !json.Valid(tool.Wire.InputSchema) {
			t.Errorf("%s has no input schema", name)
		}
	}
	if len(handlers) != len(Tools()) {
		t.Errorf("%d handlers for %d tools", len(handlers), len(Tools()))
	}
}

func TestRateLimit(t *testing.T) {
	ResetLimiters()
	defer ResetLimiters()
	for range RequestsPerMinute {
		if !tokenLimiter.Acquire("one", "one").Allowed {
			t.Fatal("refused too early")
		}
	}
	if tokenLimiter.Acquire("one", "one").Allowed || !tokenLimiter.Acquire("two", "two").Allowed {
		t.Error("the limit is not per credential")
	}
}
