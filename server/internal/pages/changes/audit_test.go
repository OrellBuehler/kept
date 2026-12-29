package changes_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/db"
	_ "github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	_ "github.com/OrellBuehler/kept/server/internal/mcp"
	_ "github.com/OrellBuehler/kept/server/internal/oauth"
	_ "github.com/OrellBuehler/kept/server/internal/pages/auth"
	_ "github.com/OrellBuehler/kept/server/internal/pages/changes"
	_ "github.com/OrellBuehler/kept/server/internal/pages/tokens"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const (
	site     = "http://kept.test"
	password = "correct horse battery"
	firefox  = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:145.0) Gecko/20100101 Firefox/145.0"
)

type actor struct{ Kind, TokenID, Label, Session, Address, Client string }

type entry struct {
	ID, Action, EntityType, EntityID, Summary string
	Before, After                             map[string]any
	Blocked                                   string
	Actor                                     actor
}

type answer struct {
	Filters    map[string]any
	Items      []entry
	NextCursor string
	Actors     []struct {
		TokenID, Label, Prefix string
		Active                 bool
	}
}

type client struct {
	t       *testing.T
	url     string
	agent   string
	address string
	cookie  string
	bearer  string
}

func (c client) do(method, path, contentType, body string) *http.Response {
	c.t.Helper()
	req, err := http.NewRequest(method, c.url+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Origin", site)
	req.Header.Set("X-Sveltekit-Action", "true")
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("X-Forwarded-For", c.address)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", auth.SessionCookie+"="+c.cookie)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
		req.Header.Del("Origin")
		req.Header.Set("Accept", "application/json, text/event-stream")
	}
	noRedirect := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noRedirect.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { res.Body.Close() })
	return res
}

func (c client) form(path string, fields url.Values) *http.Response {
	c.t.Helper()
	return c.do("POST", path, "application/x-www-form-urlencoded", fields.Encode())
}

func (c client) signIn(username, with string) client {
	c.t.Helper()
	res := c.form("/login", url.Values{"username": {username}, "password": {with}})
	for _, cookie := range res.Cookies() {
		if cookie.Name == auth.SessionCookie {
			c.cookie = cookie.Value
		}
	}
	return c
}

// unpack reads what jsonx.Devalue wrote: a list of values that name their parts by position.
func unpack(values []any, at float64) any {
	if at < 0 {
		return nil
	}
	switch v := values[int(at)].(type) {
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = unpack(values, x.(float64))
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, x := range v {
			out[k] = unpack(values, x.(float64))
		}
		return out
	default:
		return v
	}
}

func (c client) page(query string) (kind string, data any) {
	c.t.Helper()
	var out struct{ Type, Data string }
	if err := json.NewDecoder(c.do("GET", "/api/web/page/settings/changes?"+query, "", "").Body).Decode(&out); err != nil {
		c.t.Fatal(err)
	}
	if out.Data == "" {
		return out.Type, nil
	}
	var values []any
	if err := json.Unmarshal([]byte(out.Data), &values); err != nil {
		c.t.Fatal(err)
	}
	return out.Type, unpack(values, 0)
}

// log is what the page shows for a query string.
func (c client) log(query string) (out answer) {
	c.t.Helper()
	kind, data := c.page(query)
	raw, err := json.Marshal(data)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil || kind != "success" {
		c.t.Fatalf("?%s: %s %v", query, kind, err)
	}
	return out
}

func actions(a answer) []string {
	out := []string{}
	for _, e := range a.Items {
		out = append(out, e.Action)
	}
	return out
}

// open gives a test a database of its own, on PostgreSQL when the environment names a server.
func open(t *testing.T) {
	t.Helper()
	config := db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000}
	if address := os.Getenv("KEPT_PARITY_POSTGRES"); address != "" {
		const name = "kept_audit_test"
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
	auth.LoginLimiter.Reset()
	t.Cleanup(func() {
		bg.Drain(5 * time.Second)
		db.Use(previous)
		d.Close()
	})
}

func start(t *testing.T) (client, context.Context) {
	t.Helper()
	open(t)
	server := httptest.NewServer(&web.Server{Config: web.Config{Origin: site, AddressHeader: "X-Forwarded-For", XFFDepth: 1, BodyLimit: -1}})
	t.Cleanup(server.Close)
	return client{t: t, url: server.URL, agent: firefox, address: "203.0.113.7"}, context.Background()
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

// Who did what, from the first sign-in to a change by an API token.
func TestWho(t *testing.T) {
	anyone, ctx := start(t)
	must[auth.SessionUser](t)(auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alice", Password: password}))

	stranger := anyone
	stranger.agent, stranger.address = "curl/8.10.1", "2001:db8::17"
	stranger.signIn("alice", "wrong password")
	bg.Drain(5 * time.Second)
	alice := anyone.signIn("alice", password)

	refused := alice.log("op=other&type=security_events").Items
	if len(refused) != 1 || refused[0].Action != "session.refuse" || refused[0].Actor.Address != "2001:db8::17" ||
		refused[0].Actor.Client != "curl/8.10.1" || refused[0].Actor.Session != "" || refused[0].After["refused"] != "password" {
		t.Fatalf("refused sign-in: %+v", refused)
	}
	signedIn := alice.log("type=session&op=create").Items
	if len(signedIn) != 1 || signedIn[0].Actor != (actor{Kind: "web", Session: signedIn[0].EntityID, Address: "203.0.113.7", Client: firefox}) ||
		signedIn[0].After["signInMethod"] != "password" {
		t.Fatalf("sign-in: %+v", signedIn)
	}
	if hash := auth.HashToken(alice.cookie); len(signedIn[0].EntityID) != 16 || !strings.HasPrefix(hash, signedIn[0].EntityID) {
		t.Errorf("session %q is not the start of the session's id", signedIn[0].EntityID)
	}

	res := alice.form("/settings/api-tokens?/create", url.Values{"name": {"Budget script"}, "scope": {"links:write"},
		"adminPassword": {password}})
	if body := string(must[[]byte](t)(io.ReadAll(res.Body))); res.StatusCode != 200 || !strings.Contains(body, "kept_") {
		t.Fatalf("creating a token: %d %s", res.StatusCode, body)
	}
	made := alice.log("type=api_token").Items
	if len(made) != 1 || made[0].Summary != "Budget script" || made[0].After["prefix"] == nil || made[0].After["tokenHash"] != nil ||
		made[0].Actor.Session != signedIn[0].EntityID || made[0].Blocked == "" {
		t.Fatalf("created token: %+v", made)
	}
	same(t, "of the session", actions(alice.log("session="+signedIn[0].EntityID)), []string{"api_token.create", "session.create"})

	alice.form("/logout", nil)
	again := anyone.signIn("alice", password)
	same(t, "after signing out", actions(again.log("type=session")), []string{"session.create", "session.delete", "session.create", "session.refuse"})
}

// A token is named with every change it makes, also after it is gone.
func TestToken(t *testing.T) {
	anyone, ctx := start(t)
	user := must[auth.SessionUser](t)(auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alice", Password: password}))
	alice := anyone.signIn("alice", password)
	bill := must[string](t)(db.Insert(ctx, "bills", db.Values{"user_id": user.ID, "creditor_name": "Example Power", "currency": "CHF"}))
	token := must[*auth.CreatedAPIToken](t)(auth.CreateAPIToken(ctx, user.ID, auth.NewAPIToken{Name: "Budget script", Scopes: []string{"links:write"}}))

	script := anyone
	script.agent, script.address, script.bearer = "python-requests/2.32", "198.51.100.4", token.Token
	res := script.do("POST", "/api/external/v1/bills/"+bill+"/links", "application/json", `{"source":"script","label":"Receipt","url":"https://example.com/r/1"}`)
	if res.StatusCode >= 300 {
		t.Fatalf("adding a link: %d %s", res.StatusCode, must[[]byte](t)(io.ReadAll(res.Body)))
	}
	check := func(active bool) {
		t.Helper()
		page := alice.log("token=" + token.Info.ID)
		if len(page.Items) != 1 || page.Items[0].Action != "external_link.create" ||
			page.Items[0].Actor != (actor{"api", token.Info.ID, "Budget script", "", "198.51.100.4", "python-requests/2.32"}) {
			t.Fatalf("by the token: %+v", page.Items)
		}
		if len(page.Actors) != 1 || page.Actors[0].Prefix != token.Info.Prefix || page.Actors[0].Active != active {
			t.Errorf("tokens: %+v", page.Actors)
		}
	}
	check(true)
	if err := auth.RevokeAPIToken(ctx, user.ID, token.Info.ID); err != nil {
		t.Fatal(err)
	}
	check(false)
	for _, q := range []string{"budget", "198.51.100.4", "PYTHON", token.Info.Prefix, "example.com/r/1"} {
		if got := actions(alice.log("type=external_link&q=" + url.QueryEscape(q))); len(got) != 1 {
			t.Errorf("searching %q: %v", q, got)
		}
	}
}

// Allowing an app is the owner's, from their sign-in; connecting and every change is the app's.
func TestConnectedApp(t *testing.T) {
	anyone, ctx := start(t)
	user := must[auth.SessionUser](t)(auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alice", Password: password}))
	alice := anyone.signIn("alice", password)
	category := must[*ledger.CategoryView](t)(ledger.CreateCategory(ctx, user.ID, ledger.CategoryInput{Name: "Food", Kind: "expense"}))

	app := anyone
	app.agent, app.address = "example-assistant/1.4", "198.51.100.8"
	read := func(res *http.Response, into any) {
		t.Helper()
		body := must[[]byte](t)(io.ReadAll(res.Body))
		if err := json.Unmarshal(body, into); err != nil || res.StatusCode >= 300 {
			t.Fatalf("%s: %d %s", res.Request.URL, res.StatusCode, body)
		}
	}
	const back, verifier = "http://127.0.0.1:9999/callback", "a-code-verifier-that-is-long-enough-for-the-rfc"
	var registered struct {
		ID string `json:"client_id"`
	}
	read(app.do("POST", "/oauth/register", "application/json",
		`{"client_name":"Example Assistant","redirect_uris":["`+back+`"],"token_endpoint_auth_method":"none"}`), &registered)
	challenge := sha256.Sum256([]byte(verifier))
	begun := alice.do("GET", "/api/web/page/oauth/authorize?"+url.Values{"client_id": {registered.ID}, "redirect_uri": {back}, "response_type": {"code"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
		"resource": {site + "/api/mcp"}, "scope": {"categories:write changes:read"}}.Encode(), "", "")
	var redirect struct{ Location string }
	read(begun, &redirect)
	consent := must[*url.URL](t)(url.Parse(redirect.Location)).Query().Get("consent")
	var approved struct{ Data string }
	read(alice.form("/oauth/authorize?/approve", url.Values{"consent": {consent}, "scope": {"categories:write", "changes:read"}, "adminPassword": {password}}), &approved)
	var values []any
	if err := json.Unmarshal([]byte(approved.Data), &values); err != nil {
		t.Fatal(err)
	}
	to, _ := unpack(values, 0).(map[string]any)["redirectTo"].(string)
	var issued struct {
		Token string `json:"access_token"`
	}
	read(app.form("/oauth/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {registered.ID}, "redirect_uri": {back},
		"code": {must[*url.URL](t)(url.Parse(to)).Query().Get("code")}, "code_verifier": {verifier}, "resource": {site + "/api/mcp"}}), &issued)

	app.bearer = issued.Token
	var called struct {
		Result struct{ IsError bool }
	}
	read(app.do("POST", "/api/mcp", "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delete_category","arguments":{"categoryId":"`+
		category.ID+`"}}}`), &called)

	log := alice.log("").Items
	same(t, "of the app", actions(answer{Items: log})[:3], []string{"category.delete", "mcp_connection.create", "mcp_connection.allow"})
	connection := log[1].EntityID
	by := actor{Kind: "mcp", TokenID: connection, Label: "Example Assistant", Address: "198.51.100.8", Client: "example-assistant/1.4"}
	if log[0].Actor != by || log[1].Actor != by {
		t.Errorf("made by the app: %+v", log[:2])
	}
	if owner := (actor{Kind: "web", Session: log[2].Actor.Session, Address: "203.0.113.7", Client: firefox}); log[2].Actor != owner || owner.Session == "" {
		t.Errorf("allowed: %+v", log[2])
	}
	res := app.do("POST", "/api/mcp", "application/json", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_changes","arguments":{}}}`)
	if body := string(must[[]byte](t)(io.ReadAll(res.Body))); !strings.Contains(body, "category.delete") || strings.Contains(body, "mcp_connection") {
		t.Errorf("the app's own list: %s", body)
	}
	same(t, "of the connection", actions(alice.log("token="+connection)), []string{"category.delete", "mcp_connection.create"})
}

// What an administrator does to an account is in both logs, and only the
// administrator's own says from where.
func TestAdministrator(t *testing.T) {
	anyone, ctx := start(t)
	must[auth.SessionUser](t)(auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alice", Password: password}))
	bob := must[auth.SessionUser](t)(auth.CreateUser(ctx, auth.NewUser{Username: "bob", Password: password, Role: "member"}, nil))
	alice := anyone.signIn("alice", password)
	res := alice.form("/admin/users?/resetTwoFactor", url.Values{"userId": {bob.ID}, "adminPassword": {password}})
	if res.StatusCode != 200 {
		t.Fatalf("reset: %d", res.StatusCode)
	}
	own := alice.log("type=user").Items
	if len(own) != 1 || own[0].Action != "user.reset_two_factor" || own[0].Summary != "bob" || own[0].Actor.Address != "203.0.113.7" {
		t.Fatalf("the administrator's log: %+v", own)
	}
	theirs := anyone.signIn("bob", password).log("type=two_factor").Items
	if len(theirs) != 1 || theirs[0].Action != "two_factor.reset" || theirs[0].Actor != (actor{Kind: "admin", Label: "alice"}) {
		t.Fatalf("the member's log: %+v", theirs)
	}
}

func TestSearch(t *testing.T) {
	anyone, ctx := start(t)
	user := must[auth.SessionUser](t)(auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alice", Password: password}))
	alice := anyone.signIn("alice", password)
	as := audit.As(ctx, audit.Actor{Kind: audit.Web, UserID: user.ID})
	food := must[*ledger.CategoryView](t)(ledger.CreateCategory(as, user.ID, ledger.CategoryInput{Name: "Müesli", Kind: "expense"}))
	record := func(id string, before, after audit.Snapshot) {
		t.Helper()
		if err := db.Tx(as, func(ctx context.Context) error {
			_, err := audit.Record(ctx, audit.Entry{UserID: user.ID, Action: "transaction.update", EntityID: id, Before: before, After: after})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	record("a", audit.Snapshot{"categoryId": nil}, audit.Snapshot{"categoryId": food.ID})
	record("b", audit.Snapshot{"amount": -125050, "currency": "CHF"}, audit.Snapshot{"amount": -130000, "currency": "CHF"})
	record("c", audit.Snapshot{"counterpartyIban": nil, "note": nil}, audit.Snapshot{"counterpartyIban": "CH" + "9300762011623852957", "note": `the "big" one, 100%`})
	record("d", audit.Snapshot{"taxYear": 2024}, audit.Snapshot{"taxYear": 2025})
	record("e", nil, audit.Snapshot{"transferId": "bd661fc8-21ac-41c1-8612-fa2404cd2881"})

	for q, want := range map[string]string{
		"MÜESLI":                               "a", // the name behind an id, in any case
		"1'250.50":                             "b",
		"1300":                                 "b",
		"ch93 0076 2011 6238 5295 7":           "c",
		`"BIG"`:                                "c",
		"100%":                                 "c",
		"2025":                                 "d",
		"categoryId":                           "", // the name of a field is not what an entry shows
		"nothing like this":                    "",
		"8612":                                 "", // an id is found whole or not at all
		"bd661fc8-21ac-41c1-8612-fa2404cd2881": "e",
	} {
		got := ""
		for _, e := range alice.log("type=transaction&q=" + url.QueryEscape(q)).Items {
			got += e.EntityID
		}
		if got != want {
			t.Errorf("searching %q: got %q, want %q", q, got, want)
		}
	}

	for i := range 70 {
		record(strings.Repeat("x", i%3+1), audit.Snapshot{"note": "old"}, audit.Snapshot{"note": "needle"})
		record("other", audit.Snapshot{"note": "old"}, audit.Snapshot{"note": "hay"})
	}
	seen, cursor := map[string]bool{}, ""
	for range 3 {
		page := alice.log("q=needle&before=" + cursor)
		for _, e := range page.Items {
			seen[e.ID] = true
		}
		cursor = page.NextCursor
	}
	if len(seen) != 70 || cursor != "" {
		t.Errorf("paging through a search found %d of 70, cursor %q", len(seen), cursor)
	}
}

func TestDaysAndHalves(t *testing.T) {
	anyone, ctx := start(t)
	user := must[auth.SessionUser](t)(auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alice", Password: password}))
	alice := anyone.signIn("alice", password)
	must[*ledger.CategoryView](t)(ledger.CreateCategory(ctx, user.ID, ledger.CategoryInput{Name: "Food", Kind: "expense"}))
	day := func(d int) db.Instant {
		return db.Instant(time.Date(2026, 3, d, 23, 59, 59, 0, time.Local).UnixMilli())
	}
	must[int64](t)(db.Update(ctx, "change_log", db.Values{"created_at": day(10)}, "action = 'category.create'"))

	same(t, "the day", actions(alice.log("from=2026-03-10&to=2026-03-10")), []string{"category.create"})
	same(t, "until the day before", actions(alice.log("to=2026-03-09")), []string{})
	same(t, "from the day after", actions(alice.log("from=2026-03-11")), []string{"session.create"})
	same(t, "data", actions(alice.log("type=data")), []string{"category.create"})
	same(t, "security", actions(alice.log("type=security_events")), []string{"session.create"})
	if kind, _ := alice.page("from=2026-13-01"); kind != "error" {
		t.Errorf("an impossible day: %s", kind)
	}
}

// Someone who guesses passwords does not fill the log.
func TestRefusedSignInsAreBounded(t *testing.T) {
	anyone, ctx := start(t)
	user := must[auth.SessionUser](t)(auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alice", Password: password}))
	for range 25 {
		auth.LoginLimiter.Reset()
		anyone.signIn("alice", "wrong password")
		bg.Drain(5 * time.Second)
	}
	n := must[int64](t)(db.Value[int64](ctx, "SELECT count(*) FROM change_log WHERE user_id = ? AND action = 'session.refuse'", user.ID))
	if n != 20 {
		t.Errorf("%d refused sign-ins recorded, want 20", n)
	}
}
