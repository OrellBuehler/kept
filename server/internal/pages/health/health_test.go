package health_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/health"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	_ "github.com/OrellBuehler/kept/server/internal/pages/health"
	"github.com/OrellBuehler/kept/server/internal/revert"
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

// open gives a test a database of its own, on PostgreSQL when the environment names a server.
func open(t *testing.T) {
	t.Helper()
	config := db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000}
	if address := os.Getenv("KEPT_PARITY_POSTGRES"); address != "" {
		const name = "kept_health_test"
		own := must[*url.URL](t)(url.Parse(address))
		admin := must[*sql.DB](t)(sql.Open("pgx", address))
		defer admin.Close()
		must[sql.Result](t)(admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)"))
		must[sql.Result](t)(admin.Exec("CREATE DATABASE " + name))
		own.Path = "/" + name
		config = db.Config{Postgres: true, URL: own.String(), PoolMax: 4, Prepare: true}
	}
	d := must[*db.DB](t)(db.Open(config))
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	previous := db.Use(d)
	t.Cleanup(func() { db.Use(previous); d.Close() })
}

type visitor struct {
	t    *testing.T
	ctx  context.Context
	user string
}

func newVisitor(t *testing.T, name string) visitor {
	ctx := context.Background()
	return visitor{t, ctx, must[string](t)(db.Insert(ctx, "users", db.Values{"username": name, "password_hash": "x", "role": "member"}))}
}

func (v visitor) page(query string) health.Overview {
	v.t.Helper()
	e := &web.Event{Ctx: v.ctx, Method: http.MethodGet, User: &auth.SessionUser{ID: v.user}, URL: must[*url.URL](v.t)(url.Parse("http://kept.test/health?" + query))}
	data := must[any](v.t)(web.Pages()["(app)/health"].Load(e))
	var out health.Overview
	if err := json.Unmarshal(jsonx.Marshal(data), &out); err != nil {
		v.t.Fatal(err)
	}
	return out
}

// send posts a form and returns the problems it was refused with, "" when it was carried out.
func (v visitor) send(action string, fields map[string]string) string {
	v.t.Helper()
	f := &form.Form{}
	for name, value := range fields {
		f.Entries = append(f.Entries, form.Entry{Name: name, Value: value})
	}
	e := &web.Event{Ctx: v.ctx, Method: http.MethodPost, User: &auth.SessionUser{ID: v.user}}
	e.SetForm(f)
	_, err := web.Pages()["(app)/health"].Actions[action](e)
	var failed *web.Failure
	if errors.As(err, &failed) {
		return jsonx.MarshalString(failed.Data)
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func (v visitor) do(action string, fields map[string]string) {
	v.t.Helper()
	if problem := v.send(action, fields); problem != "" {
		v.t.Fatalf("%s: %s", action, problem)
	}
}

func (v visitor) refused(action string, fields map[string]string, want string) {
	v.t.Helper()
	if problem := v.send(action, fields); !strings.Contains(problem, want) {
		v.t.Fatalf("%s: %q does not say %q", action, problem, want)
	}
}

func with(fields map[string]string, more ...string) map[string]string {
	out := map[string]string{}
	for k, v := range fields {
		out[k] = v
	}
	for i := 0; i < len(more); i += 2 {
		out[more[i]] = more[i+1]
	}
	return out
}

func (v visitor) costs(query string) map[string]health.CostView {
	out := map[string]health.CostView{}
	for _, c := range v.page(query).Costs {
		out[c.Provider] = c
	}
	return out
}

func (v visitor) undo(action string) revert.Result {
	v.t.Helper()
	id := must[string](v.t)(db.Value[string](v.ctx, "SELECT id FROM change_log WHERE user_id = ? AND action = ? AND reverted_at IS NULL AND revert_of_entry_id IS NULL ORDER BY seq DESC LIMIT 1", v.user, action))
	return must[revert.Result](v.t)(revert.RevertChange(v.ctx, v.user, id))
}

func TestHealthCosts(t *testing.T) {
	open(t)
	v, other := newVisitor(t, "someone"), newVisitor(t, "other")

	if o := v.page("year=2026"); len(o.People) != 0 || o.Year != 2026 || !slices.Contains(o.Years, 2026) {
		t.Fatalf("an empty page: %+v", o)
	}
	v.refused("savePerson", map[string]string{"name": "", "year": "2026", "franchise": "x"}, "Name is required.")
	v.do("savePerson", map[string]string{"name": "Alex", "year": "2026", "franchise": "300"})
	v.refused("savePerson", map[string]string{"name": "Alex", "year": "2026", "franchise": "300"}, "already a person")
	time.Sleep(2 * time.Millisecond) // people are listed by the millisecond they were added
	v.do("savePerson", map[string]string{"name": "Kim", "year": "2026", "franchise": "0", "birthYear": "2015"})
	persons := v.page("year=2026").People
	alex, kim := persons[0], persons[1]
	if alex.Franchise.Limit != 300_00 || alex.CoPayment.Limit != 700_00 || !kim.Child || kim.Franchise.Limit != 0 || kim.CoPayment.Limit != 350_00 {
		t.Fatalf("people: %+v", persons)
	}

	// A franchise stays until a later year changes it.
	v.do("savePerson", map[string]string{"id": alex.ID, "name": "Alex", "year": "2027", "franchise": "300"})
	v.do("savePerson", map[string]string{"id": alex.ID, "name": "Alex", "year": "2026", "franchise": "500"})
	v.do("savePerson", map[string]string{"id": alex.ID, "name": "Alex", "year": "2028", "franchise": "2500"})
	for year, want := range map[string]int64{"2025": 500_00, "2026": 500_00, "2027": 500_00, "2028": 2500_00} {
		if got := v.page("year=" + year).People[0].Franchise.Limit; got != want {
			t.Errorf("franchise of %s: %d, want %d", year, got, want)
		}
	}

	account := must[*ledger.AccountView](t)(ledger.CreateAccount(v.ctx, v.user, ledger.AccountInput{Name: "Everyday", Type: "checking", Currency: "CHF"})).ID
	category := must[*ledger.CategoryView](t)(ledger.CreateCategory(v.ctx, v.user, ledger.CategoryInput{Name: "Health", Kind: "expense"})).ID
	medical := "medical"
	if err := tax.SetCategoryDeduction(v.ctx, v.user, category, &medical); err != nil {
		t.Fatal(err)
	}
	pay := func(date, name string, amount int64) string {
		return must[*ledger.TransactionView](t)(ledger.CreateManualTransaction(v.ctx, v.user, account, ledger.TransactionInput{BookingDate: date, Amount: amount, CounterpartyName: &name}, nil, nil, false)).ID
	}
	bill := func(name, date string, amount int64) string {
		return must[bills.View](t)(bills.Create(v.ctx, v.user, bills.Input{Kind: "invoice", CreditorName: &name, Amount: &amount, Currency: "CHF", IssueDate: &date}, bills.CreateOptions{})).ID
	}
	practice := bill("Example Practice", "2026-02-10", 600_00)
	bill("Example Garage", "2026-06-01", 900_00)
	paid := bill("Example Pharmacy", "2026-01-15", 80_00)
	must[bills.Created](t)(bills.Allocate(v.ctx, v.user, paid, pay("2026-01-20", "Example Pharmacy", -80_00), 80_00, "user"))
	if _, err := db.Update(v.ctx, "transactions", db.Values{"category_id": category}, "user_id = ?", v.user); err != nil {
		t.Fatal(err)
	}
	names := func(o health.Overview) (out []string) {
		for _, b := range o.Bills {
			out = append(out, *b.Name)
		}
		return out
	}
	if got := names(v.page("year=2026")); !slices.Equal(got, []string{"Example Pharmacy", "Example Garage", "Example Practice"}) {
		t.Errorf("bills to choose from: %v", got)
	}
	if got := names(v.page("year=2020&bill=" + practice)); !slices.Equal(got, []string{"Example Practice"}) {
		t.Errorf("the bill of the address: %v", got)
	}

	visit := map[string]string{"personId": alex.ID, "billId": practice, "treatmentDate": "2026-02-01", "provider": "Example Practice", "amount": "600", "coverage": "basic", "payer": "me"}
	v.do("createCost", visit)
	v.do("createCost", with(visit, "billId", "", "treatmentDate", "2026-03-01", "provider", "Example Clinic", "amount", "1000", "payer", "insurer"))
	v.do("createCost", with(visit, "billId", "", "treatmentDate", "2025-12-30", "provider", "Example Lab", "amount", "50"))
	if got := names(v.page("year=2026")); slices.Contains(got, "Example Practice") {
		t.Errorf("a bill that is a cost already: %v", got)
	}
	if o := v.page("bill=" + practice); o.Year != 2026 || len(o.Costs) != 2 {
		t.Errorf("the year of a bill: %d", o.Year)
	}
	o := v.page("year=2026")
	alex = o.People[0]
	if alex.Franchise != (health.Meter{Limit: 500_00, Expected: 500_00}) || alex.CoPayment.Expected != 110_00 || alex.Open != 90_00 || alex.Own != 610_00 || alex.Costs != 1600_00 {
		t.Errorf("estimates: %+v", alex)
	}
	if len(o.Open) != 1 || o.Open[0] != (health.OpenYear{Year: 2025, Count: 1}) {
		t.Errorf("open in other years: %+v", o.Open)
	}

	cost := v.costs("year=2026")["Example Practice"]
	id := map[string]string{"id": cost.ID}
	if cost.Status != "to_submit" || !cost.Estimated {
		t.Errorf("a new cost: %+v", cost)
	}
	v.do("markSubmitted", id)
	v.refused("markSubmitted", id, "does not wait")
	v.refused("markSubmitted", map[string]string{"id": v.costs("year=2026")["Example Clinic"].ID}, "does not wait")

	refund := pay("2026-04-02", "Example Insurance", 85_00)
	statement := with(id, "franchisePart", "500", "coPayment", "10", "notCovered", "5")
	v.refused("setStatement", with(statement, "notCovered", "500"), "more than the cost")
	v.refused("setStatement", with(statement, "coPayment", "-1"), "valid amount")
	v.do("setStatement", statement)
	if c := v.costs("year=2026")["Example Practice"]; c.Status != "refund_due" || *c.Refund != 85_00 || c.Estimated {
		t.Errorf("with the statement: %+v", c)
	}
	v.refused("setStatement", with(statement, "refundTransactionId", pay("2026-04-03", "Example Shop", -5)), "payment you received")
	v.do("setStatement", with(statement, "refundTransactionId", refund, "refunded", "on"))
	o = v.page("year=2026")
	if c := v.costs("year=2026")["Example Practice"]; c.Status != "refunded" || c.Refunded {
		t.Errorf("refunded: %+v", c)
	}
	if p := o.Payments[0]; p.ID != refund || p.Left != 0 || !p.Likely {
		t.Errorf("payments: %+v", o.Payments)
	}
	if o.People[0].Refunded != 85_00 || o.People[0].Franchise.Used != 500_00 {
		t.Errorf("totals: %+v", o.People[0])
	}
	v.refused("updateCost", with(visit, "id", cost.ID, "coverage", "exempt"), "statement first")
	v.refused("updateCost", with(visit, "id", cost.ID, "amount", "400"), "carry more")
	v.do("updateCost", with(visit, "id", cost.ID, "note", "Knee"))

	// Every change can be undone.
	v.undo("health_cost.update")
	if c := v.costs("year=2026")["Example Practice"]; c.Note != nil || c.SubmittedOn == nil && c.Status != "refunded" {
		t.Errorf("after the undo of the edit: %+v", c)
	}
	v.do("removeStatement", id)
	v.undo("health_cost.update")
	if c := v.costs("year=2026")["Example Practice"]; c.Status != "refunded" || *c.Refund != 85_00 {
		t.Errorf("after the undo of the removal: %+v", c)
	}
	v.do("deleteCost", id)
	if err := ledger.DeleteTransaction(v.ctx, v.user, refund); err != nil {
		t.Fatal(err)
	}
	if r := v.undo("health_cost.delete"); len(r.Warnings) != 1 {
		t.Errorf("warnings: %v", r.Warnings)
	}
	if c := v.costs("year=2026")["Example Practice"]; c.ID != cost.ID || c.BillID == nil || c.Status != "refund_due" {
		t.Errorf("after the undo of the delete: %+v", c)
	}

	v.refused("deletePerson", map[string]string{"id": alex.ID}, "Delete the health costs")
	v.do("deletePerson", map[string]string{"id": kim.ID})
	v.undo("health_person.delete")
	if p := v.page("year=2026").People; len(p) != 2 || p[1].ID != kim.ID || !p[1].Child || p[1].Franchise.Limit != 0 {
		t.Errorf("after the undo: %+v", p)
	}
	v.undo("health_person.update")
	if got := v.page("year=2028").People[0].Franchise.Limit; got != 500_00 {
		t.Errorf("franchise after the undo: %d", got)
	}

	entries := must[[]revert.Entry](t)(entriesOf(v))
	refs := must[revert.References](t)(revert.ResolveReferences(v.ctx, v.user, entries))
	if refs.People[alex.ID] != "Alex" || *refs.Bills[practice].Name != "Example Practice" {
		t.Errorf("names in the audit log: %+v", refs)
	}

	// Another user sees and changes nothing of it.
	if o := other.page("year=2026&bill=" + practice); len(o.People)+len(o.Costs)+len(o.Bills)+len(o.Payments) != 0 {
		t.Errorf("seen by another user: %+v", o)
	}
	other.refused("deleteCost", id, "not found")
	other.refused("setStatement", statement, "not found")
	other.refused("savePerson", map[string]string{"id": alex.ID, "name": "Mine", "year": "2026", "franchise": "300"}, "not found")
	other.refused("createCost", visit, "Choose a person.")
	other.do("savePerson", map[string]string{"name": "Alex", "year": "2026", "franchise": "300"})
	other.refused("createCost", with(visit, "personId", other.page("year=2026").People[0].ID), "no longer exists")
}

func entriesOf(v visitor) ([]revert.Entry, error) {
	page, err := revert.ListChanges(v.ctx, v.user, revert.ChangeFilters{})
	return page.Items, err
}
