package notifications

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
)

func TestChannelAnswers(t *testing.T) {
	var signature, body, auth string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		signature, body, auth = r.Header.Get(SignatureHeader), string(b), r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "/", http.StatusFound)
		case "/denied":
			w.WriteHeader(403)
		case "/broken":
			w.WriteHeader(502)
		case "/slow":
			time.Sleep(200 * time.Millisecond)
		}
	}))
	defer s.Close()
	ctx := context.Background()
	if err := sendWebhook(ctx, ChannelConfig{URL: s.URL, Secret: "s3cret"}, TestMessage, true); err != nil {
		t.Fatal(err)
	}
	if signature != SignBody("s3cret", body) || !strings.HasPrefix(body, `{"source":"kept","title":"Kept test notification","message":`) {
		t.Error(signature, body)
	}
	if err := sendNtfy(ctx, ChannelConfig{ServerURL: s.URL, Topic: "kept", Token: "tk"}, TestMessage, true); err != nil || auth != "Bearer tk" ||
		!strings.HasPrefix(body, `{"topic":"kept","title":`) {
		t.Error(err, auth, body)
	}
	for path, want := range map[string]string{"/moved": "redirect", "/denied": "unauthorized", "/broken": "http", "/slow": "timeout"} {
		ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		failed := ChannelFailure(sendWebhook(ctx, ChannelConfig{URL: s.URL + path}, TestMessage, true))
		cancel()
		if failed == nil || failed.Code != want {
			t.Errorf("%s: %+v", path, failed)
		}
	}
	if failed := ChannelFailure(sendWebhook(ctx, ChannelConfig{URL: s.URL}, TestMessage, false)); failed == nil || failed.Code != "blocked_address" {
		t.Errorf("%+v", failed)
	}
}

func TestRunNotifications(t *testing.T) {
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	previous := db.Use(d)
	defer func() { db.Use(previous); _ = d.Close() }()
	t.Setenv("KEPT_ALLOW_INSECURE_KEY", "true")

	status, received := 500, 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received++
		w.WriteHeader(status)
	}))
	defer s.Close()
	user, err := db.Insert(ctx, "users", db.Values{"username": "admin", "password_hash": "x", "role": "admin"})
	if err != nil {
		t.Fatal(err)
	}
	on := true
	if err := SaveSettings(ctx, user, SettingsInput{Pillar3aEnabled: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveChannel(ctx, user, "webhook", ChannelConfig{URL: s.URL}, SaveChannelOptions{}); err != nil {
		t.Fatal(err)
	}
	gather := func(context.Context, string, TriggerSettings) (Facts, error) {
		return Facts{Today: "2026-12-01", Pillar3a: &Pillar3aFact{Year: 2026, Left: 100}}, nil
	}
	pass := func(wantReceived, wantSent int) {
		t.Helper()
		if err := RunNotifications(ctx, nil, gather); err != nil {
			t.Fatal(err)
		}
		sent, err := SentKeys(ctx, user)
		if err != nil || received != wantReceived || len(sent) != wantSent {
			t.Fatal(err, received, len(sent))
		}
	}
	// A failing channel is tried again; an event is told once.
	pass(1, 0)
	channels, err := ListChannels(ctx, user)
	if err != nil || channels[0].LastError == nil || *channels[0].LastError != "The server answered with a 5xx status." {
		t.Fatal(err, channels)
	}
	status = 200
	pass(2, 1)
	pass(2, 1)
	// A secret key that changed leaves the channel to be entered again.
	t.Setenv("KEPT_SECRET_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	result, err := SendTest(ctx, user, "webhook", nil)
	if err != nil || result.OK || !strings.HasPrefix(result.Reason, "The saved settings cannot be read") {
		t.Fatal(err, result)
	}
}

func TestCancelByIsOnFromTheStart(t *testing.T) {
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	previous := db.Use(d)
	defer func() { db.Use(previous); _ = d.Close() }()
	t.Setenv("KEPT_ALLOW_INSECURE_KEY", "true")
	user, err := db.Insert(ctx, "users", db.Values{"username": "someone", "password_hash": "x", "role": "member"})
	if err != nil {
		t.Fatal(err)
	}
	triggers := func() []TriggerSettings {
		t.Helper()
		users, err := UsersWithTriggers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := []TriggerSettings{}
		for _, u := range users {
			out = append(out, u.Settings)
		}
		return out
	}
	if got := triggers(); len(got) != 0 {
		t.Fatalf("without a channel: %+v", got)
	}
	// The triggers were never saved.
	if _, err := SaveChannel(ctx, user, "webhook", ChannelConfig{URL: "https://hooks.example.org/kept"}, SaveChannelOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := triggers(); len(got) != 1 || got[0] != DefaultSettings || !got[0].CancelByEnabled {
		t.Fatalf("%+v", got)
	}
	save := func(fields map[string]any) TriggerSettings {
		t.Helper()
		sent := map[string]any{"billDueDays": "3", "budgetPercent": "100", "staleImportDays": "14"}
		for k, v := range fields {
			sent[k] = v
		}
		p := form.ParseJSON(sent)
		in := ParseSettings(p)
		if !p.OK() {
			t.Fatal(p.Issues())
		}
		if err := SaveSettings(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		got, err := GetSettings(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := save(map[string]any{"cancelByEnabled": "on", "cancelByDays": "30"}); !got.CancelByEnabled || got.CancelByDays != 30 {
		t.Fatalf("%+v", got)
	}
	// An app of 0.10.0 does not send them.
	if got := save(nil); !got.CancelByEnabled || got.CancelByDays != 30 {
		t.Fatalf("%+v", got)
	}
	if got := save(map[string]any{"cancelByEnabled": "off", "cancelByDays": "30"}); got.CancelByEnabled {
		t.Fatalf("%+v", got)
	}
	if got := triggers(); len(got) != 0 {
		t.Fatalf("all off: %+v", got)
	}
	p := form.ParseJSON(map[string]any{"billDueDays": "3", "budgetPercent": "100", "staleImportDays": "14", "cancelByDays": "91"})
	if ParseSettings(p); !p.Failed("cancelByDays") {
		t.Fatal(p.Issues())
	}
}
