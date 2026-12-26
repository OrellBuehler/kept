package invest

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type search struct {
	investments.QuoteProvider
	err error
}

func (s search) Search(context.Context, string) ([]investments.SecurityMatch, error) {
	return make([]investments.SecurityMatch, 12), s.err
}

func TestLookup(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(db.Config{Path: filepath.Join(t.TempDir(), "kept.db"), TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	t.Cleanup(func() { d.Close(); investments.SetQuoteProvider(nil) })
	user, err := db.Insert(ctx, "users", db.Values{"username": "u", "password_hash": "x", "role": "member"})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(want string) {
		t.Helper()
		e := &web.Event{Ctx: ctx, Method: http.MethodPost, User: &auth.SessionUser{ID: user}}
		e.SetForm(&form.Form{Entries: []form.Entry{{Name: "q", Value: " example "}}})
		out, err := lookup(e)
		var failed *web.Failure
		if errors.As(err, &failed) {
			out = failed.Data
		}
		if got := jsonx.MarshalString(out); !strings.Contains(got, want) {
			t.Fatalf("%s does not contain %s", got, want)
		}
	}
	investments.SetQuoteProvider(search{})
	ask("Turn on market data")
	if _, err := investments.SetMarketDataEnabled(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	ask(`"success":true`)
	investments.SetQuoteProvider(search{err: &investments.ProviderError{Message: "The provider is busy."}})
	ask("The provider is busy.")
	investments.SetQuoteProvider(search{err: errors.New("secret")})
	ask("The lookup failed. Please try again.")
}
