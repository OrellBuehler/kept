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
	previous := db.Current()
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Use(previous); _ = d.Close() }()
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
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
