package compat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/inbox"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// The JSON of every page the apps can use is a contract with the released apps, whose models are
// written and tested against app-contract/*.json, one answer per page. A field there may not go away,
// change its type or become null or missing where it always had a value; a new one is added with
//
//	UPDATE_APP_CONTRACT=1 go test ./internal/compat -run TestContract

const recordedCaptures = "contract: every bridged page, against the committed fixtures > matches the shape of the committed captures"

// captures names the recorded requests, in their order.
var captures = []string{
	"dashboard", "accounts", "accounts.id.checking", "accounts.id.checking.tax", "accounts.id.checking.donations",
	"accounts.id.savings", "accounts.id.credit-card", "accounts.id.investment", "accounts.id.pillar3a", "accounts.id.pension",
	"accounts.id.euro", "accounts.id.joint", "accounts.id.imports", "bills", "bills.new", "bills.new.document", "bills.pay",
	"bills.id.open", "bills.id.partial", "bills.id.paid", "bills.id.credit-note", "budgets", "forecast", "goals", "import",
	"import.pendingId", "import.pendingId.needs-mapping", "import.pendingId.mapping", "investments", "payments", "pension.empty",
	"pillar-3a", "recurring", "reports", "review", "taxes", "taxes.year", "settings.account", "settings.calendar",
	"settings.categories", "settings.market-data", "settings.notifications", "settings.preferences", "pension",
}

// later are the pages the apps got after the recording: file is the name of the capture, path the page with its
// query. seed adds what the page shows to the recorded household of the user.
var later = []struct {
	file, path string
	seed       func(ctx context.Context, t *testing.T, userID string)
}{
	{"pension.lump-sum", "pension?lump=50", func(ctx context.Context, t *testing.T, userID string) {
		if _, err := db.Exec(ctx, "UPDATE pension_profiles SET canton = 'BE', married = ? WHERE user_id = ?", true, userID); err != nil {
			t.Fatal(err)
		}
	}},
	{"budgets.yearly", "budgets?month=2026-10", func(ctx context.Context, t *testing.T, userID string) {
		category := must(db.Value[string](ctx, "SELECT id FROM categories WHERE user_id = ? AND name = 'Food'", userID))(t)
		must(budgets.CreateBudget(ctx, userID, budgets.BudgetInput{CategoryID: category, Currency: "CHF", Amount: 500_000, Period: budgets.Year}))(t)
	}},
}

// added is what the recorded household lacks: values of fields that are newer than the recording. By the name of the capture.
var added = map[string]func(ctx context.Context, t *testing.T, userID string){
	"dashboard": cancelRentSoon,
	"recurring": func(ctx context.Context, t *testing.T, userID string) {
		cancelRentSoon(ctx, t, userID)
		// The recorded household has no payment left to check, and the apps' tests want one of each status.
		if _, err := db.Insert(ctx, "recurring_series", db.Values{
			"user_id": userID, "key": "tax-office", "status": "suggested", "edited": true, "name": "Example Tax Office", "cadence": "yearly",
			"currency": "CHF", "amount": -120000, "first_date": "2025-11-02", "last_date": "2026-11-12", "last_amount": -120000, "occurrences": 2,
		}); err != nil {
			t.Fatal(err)
		}
	},
}

// cancelRentSoon gives a confirmed payment of the household a date to cancel it by.
func cancelRentSoon(ctx context.Context, t *testing.T, userID string) {
	n, err := db.Update(ctx, "recurring_series", db.Values{"cancel_by": dates.AddDays(clock.Today(), 10)},
		"user_id = ? AND status = 'confirmed' AND amount < 0", userID)
	if err != nil || n == 0 {
		t.Fatal(err, n)
	}
}

// byID are objects whose keys are ids: their values are compared, not their keys. By the start of the capture's name.
var byID = map[string][]string{
	"accounts.id.":        {"data.portfolioValues", "data.receipts", "data.transactionLinks"},
	"accounts.id.imports": {"data.impacts"},
}

var (
	// A field with such a name needs a look before it may be in a capture.
	secretName  = regexp.MustCompile(`(?i)^(password|passwordHash|hash|tokenHash|token|webhookToken|secret|webhookSecret|secretHash|tokenEncrypted|configEncrypted|recoveryCodes?|totpSecret|apiKey|privateKey)$`)
	secretValue = regexp.MustCompile(`OTHER-USER|example-ntfy-token|example-webhook-secret|kept_[A-Za-z0-9_-]{20,}`)
)

// shape is what is known of the values at one path of an answer.
type shape struct {
	kinds map[string]bool
	null  bool
	// objects counts the objects seen here, times in how many of its parents a field was.
	objects, times int
	fields         map[string]*shape
	items          *shape
}

func (s *shape) add(v any, path string, byID []string) {
	if v == nil {
		s.null = true
		return
	}
	if s.kinds == nil {
		s.kinds, s.fields = map[string]bool{}, map[string]*shape{}
	}
	switch v := v.(type) {
	case []any:
		s.kinds["array"] = true
		for _, item := range v {
			if s.items == nil {
				s.items = &shape{}
			}
			s.items.add(item, path+"[]", byID)
		}
	case map[string]any:
		s.kinds["object"] = true
		s.objects++
		ids := slices.Contains(byID, path)
		if ids && len(v) > 0 && s.fields["*"] == nil {
			s.fields["*"] = &shape{}
		}
		for name, field := range v {
			if ids {
				name = "*"
			}
			if s.fields[name] == nil {
				s.fields[name] = &shape{}
			}
			s.fields[name].times++
			s.fields[name].add(field, strings.TrimPrefix(path+"."+name, "."), byID)
		}
	case string:
		s.kinds["string"] = true
	case bool:
		s.kinds["boolean"] = true
	default:
		s.kinds["number"] = true
	}
}

func kindsOf(s *shape) string { return strings.Join(slices.Sorted(maps.Keys(s.kinds)), " | ") }

// compareShapes lists what an app that reads `was` cannot read any more, and the fields that are new.
func compareShapes(was, now *shape, path string) (broken, added []string) {
	if len(was.kinds) > 0 && !was.null && now.null {
		broken = append(broken, path+" can now be null")
	}
	// Null or an empty list says nothing about the type.
	if len(was.kinds) == 0 || len(now.kinds) == 0 {
		return broken, nil
	}
	for kind := range now.kinds {
		if !was.kinds[kind] {
			return append(broken, fmt.Sprintf("%s was %s, is now %s", path, kindsOf(was), kindsOf(now))), nil
		}
	}
	for _, name := range slices.Sorted(maps.Keys(was.fields)) {
		old, field, at := was.fields[name], now.fields[name], strings.TrimPrefix(path+"."+name, ".")
		switch {
		case name == "*" && field == nil:
		case field == nil:
			broken = append(broken, at+" was removed")
		default:
			if name != "*" && old.times == was.objects && field.times < now.objects {
				broken = append(broken, at+" can now be missing")
			}
			b, a := compareShapes(old, field, at)
			broken, added = append(broken, b...), append(added, a...)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(now.fields)) {
		if was.fields[name] == nil && name != "*" {
			added = append(added, strings.TrimPrefix(path+"."+name, "."))
		}
	}
	if was.items != nil && now.items != nil {
		b, a := compareShapes(was.items, now.items, path+"[]")
		broken, added = append(broken, b...), append(added, a...)
	}
	return broken, added
}

func shapeOf(t *testing.T, file string, body []byte) *shape {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	var ids []string
	for start, paths := range byID {
		if strings.HasPrefix(file, start) {
			ids = append(ids, paths...)
		}
	}
	s := &shape{}
	s.add(v, "", ids)
	return s
}

func fieldNames(v any) []string {
	var out []string
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			out = append(out, fieldNames(item)...)
		}
	case map[string]any:
		for name, field := range v {
			out = append(append(out, name), fieldNames(field)...)
		}
	}
	return out
}

func TestContract(t *testing.T) {
	dir := filepath.Join(fixtures, "app-contract")
	update := os.Getenv("UPDATE_APP_CONTRACT") != ""
	known := map[string]bool{}
	pages := map[*web.Page]bool{}

	check := func(file string, answer *web.Response, err error) {
		t.Run(file, func(t *testing.T) {
			if known[file] {
				t.Fatal("two captures have this name")
			}
			known[file] = true
			if err != nil || answer.Status != 200 {
				t.Fatalf("%v %+v", err, answer)
			}
			if file == "import" {
				// Where the watch folder is on the machine of the test.
				answer.Body = regexp.MustCompile(`"folder":"[^"]*"`).ReplaceAll(answer.Body, []byte(`"folder":"/var/lib/kept/inbox/alice"`))
			}
			now := shapeOf(t, file, answer.Body)
			if !slices.Contains([]string{"session", "server", "reminders"}, file) && (now.fields["data"] == nil || len(now.fields) != 1) {
				t.Fatalf("not a page: %.300s", answer.Body)
			}
			var body any
			if err := json.Unmarshal(answer.Body, &body); err != nil {
				t.Fatal(err)
			}
			for _, name := range fieldNames(body) {
				if secretName.MatchString(name) {
					t.Errorf("a field is named %q: make sure that it carries no secret", name)
				}
			}
			if found := secretValue.Find(answer.Body); found != nil {
				t.Errorf("%s is in the answer", found)
			}

			path := filepath.Join(dir, file+".json")
			committed, err := os.ReadFile(path)
			var added []string
			switch {
			case errors.Is(err, fs.ErrNotExist):
				added = []string{"everything"}
			case err != nil:
				t.Fatal(err)
			default:
				var broken []string
				broken, added = compareShapes(shapeOf(t, file, committed), now, "")
				for _, problem := range broken {
					t.Errorf("released apps read %s", problem)
				}
			}
			switch {
			case len(added) == 0 || t.Failed():
			case !update:
				t.Errorf("%s does not have %s yet: run UPDATE_APP_CONTRACT=1 go test ./internal/compat -run TestContract",
					path, strings.Join(added, ", "))
			default:
				var out bytes.Buffer
				if err := json.Indent(&out, answer.Body, "", "  "); err != nil {
					t.Fatal(err)
				}
				out.WriteByte('\n')
				if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	page := func(file string, e *web.Event) {
		if p := web.AppPage(e.Params["path"]); p != nil {
			pages[p] = true
		}
		answer, err := web.Endpoints()["api/app/v1/pages/[...path]"].Methods["GET"](e)
		check(file, answer, err)
	}

	at := 0
	parity.Visit(t, "endpoint:api/app/v1/pages/[...path]#GET", recordedCaptures, func(e *web.Event) {
		file := captures[at]
		at++
		if file == "import" {
			t.Setenv("KEPT_INBOX_DIR", t.TempDir())
			inbox.SetLastScan(&inbox.ScanSummary{At: int64(clock.Now()), Imported: 1, Review: 1, Failed: 1, Duplicate: 1})
			defer inbox.SetLastScan(nil)
		}
		if seed := added[file]; seed != nil {
			seed(e.Ctx, t, e.User.ID)
		}
		page(file, e)
		if at < len(captures) {
			return
		}
		for _, c := range later {
			added := *e
			address, err := url.Parse("http://localhost/api/app/v1/pages/" + c.path)
			if err != nil {
				t.Fatal(err)
			}
			added.URL, added.Params = address, map[string]string{"path": strings.TrimPrefix(address.Path, "/api/app/v1/pages/")}
			if c.seed != nil {
				c.seed(e.Ctx, t, e.User.ID)
			}
			page(c.file, &added)
		}
	})
	if at != len(captures) {
		t.Fatalf("%d of %d recorded captures", at, len(captures))
	}
	for _, name := range []string{"session", "server", "reminders"} {
		parity.Visit(t, "endpoint:api/app/v1/"+name+"#GET", recordedCaptures, func(e *web.Event) {
			answer, err := web.Endpoints()["api/app/v1/"+name].Methods["GET"](e)
			check(name, answer, err)
		})
	}

	for route, p := range web.Pages() {
		if p.App != "" && p.Load != nil && !pages[p] {
			t.Errorf("%s has no capture: add one to `later`", route)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if !known[strings.TrimSuffix(filepath.Base(file), ".json")] {
			t.Errorf("%s is not captured any more", file)
		}
	}
}

func TestParity(t *testing.T) {
	const oneLayerUp = "the recorded handler answers a refusal itself; here the gate around it does, for every handler"
	parity.RunRoutes(t, parity.Skip{
		"endpoint:api/app/v1/pages/[...path]#GET @ " + recordedCaptures + " #25":                                                                        "the last scan of the watch folder is kept in the process; TestContract makes one",
		"app API: pages > passes an endpoint through and keeps its errors JSON":                                                                         oneLayerUp,
		"app API: pages > builds the caller's year-end folder, and only for a session":                                                                  oneLayerUp,
		"app API: pages > passes route parameters, and a missing row is a JSON 404":                                                                     oneLayerUp,
		"app API: bridge details > route parameters with an encoded slash, a NUL or a double-encoded slash reach no row":                                oneLayerUp,
		"endpoint:api/app/v1/endpoints/[...path]#POST @ app API: bridge details > accepts a bridged POST to the import mapping preview #2":              oneLayerUp,
		"endpoint:api/app/v1/endpoints/[...path]#POST @ app API: bridge details > reads the text of a QR-bill for a session, and says why it cannot #2": oneLayerUp,
	}, "api/app/v1/pages/*", "api/app/v1/endpoints/*")
}

func TestCompareShapes(t *testing.T) {
	for _, c := range []struct{ was, now, broken, added string }{
		{`{"a":1,"l":[{"x":1}]}`, `{"a":2,"l":[{"x":7},{"x":8}]}`, "", ""},
		{`{"a":1,"b":{"c":"x"}}`, `{"a":1,"b":{}}`, "b.c was removed", ""},
		{`{"l":[{"id":"a","n":5}]}`, `{"l":[{"id":"b"}]}`, "l[].n was removed", ""},
		{`{"a":1}`, `{"a":"1"}`, "a was number, is now string", ""},
		{`{"l":[1]}`, `{"l":{"x":1}}`, "l was array, is now object", ""},
		{`{"a":1}`, `{"a":2,"b":"new"}`, "", "b"},
		{`{"l":[{"a":1}]}`, `{"l":[{"a":1,"b":[1]}]}`, "", "l[].b"},
		{`{"a":null}`, `{"a":"text"}`, "", ""},
		{`{"a":"text"}`, `{"a":null}`, "a can now be null", ""},
		{`{"l":[{"a":1},{"a":null}]}`, `{"l":[{"a":null}]}`, "", ""},
		{`{"l":[{"a":1},{"a":2}]}`, `{"l":[{"a":1},{}]}`, "l[].a can now be missing", ""},
		{`{"l":[]}`, `{"l":[{"a":1}]}`, "", ""},
		{`{"data":{"impacts":{"id-1":{"n":1}}}}`, `{"data":{"impacts":{"id-9":{"n":"x"}}}}`, "data.impacts.*.n was number, is now string", ""},
		{`{"data":{"impacts":{"id-1":{"n":1}}}}`, `{"data":{"impacts":{}}}`, "", ""},
	} {
		broken, added := compareShapes(shapeOf(t, "accounts.id.imports", []byte(c.was)), shapeOf(t, "accounts.id.imports", []byte(c.now)), "")
		if strings.Join(broken, "; ") != c.broken || strings.Join(added, "; ") != c.added {
			t.Errorf("%s to %s: %q %q", c.was, c.now, broken, added)
		}
	}
}
