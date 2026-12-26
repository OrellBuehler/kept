package investments

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
)

type fake struct {
	currency string
	history  func(symbol, from, to string) (History, error)
	fx       func(from, to string) ([]FxPoint, error)
	calls    []string
}

func (f *fake) History(_ context.Context, symbol, from, to string) (History, error) {
	f.calls = append(f.calls, symbol+" "+from+" "+to)
	if f.history != nil {
		return f.history(symbol, from, to)
	}
	return History{f.currency, []PriceRow{{from, 100e8}, {to, 101e8}}}, nil
}

func (f *fake) Fx(_ context.Context, base, quote, from, to string) ([]FxPoint, error) {
	f.calls = append(f.calls, base+"/"+quote+" "+from+" "+to)
	if f.fx != nil {
		return f.fx(from, to)
	}
	return []FxPoint{{to, 9e7}}, nil
}

func (f *fake) Search(context.Context, string) ([]SecurityMatch, error) { return nil, nil }

func TestRefreshPrices(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(db.Config{Path: filepath.Join(t.TempDir(), "kept.db"), TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	t.Cleanup(func() { d.Close(); SetQuoteProvider(nil) })
	insert := func(table string, v db.Values) string {
		t.Helper()
		id, err := db.Insert(ctx, table, v)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	user := insert("users", db.Values{"username": "u", "password_hash": "x", "role": "member"})
	account := insert("accounts", db.Values{"user_id": user, "name": "Depot", "type": "brokerage", "currency": "CHF"})
	trade := func(symbol, currency string) string {
		security := insert("securities", db.Values{"user_id": user, "name": symbol, "kind": "etf", "symbol": symbol, "currency": currency})
		insert("trades", db.Values{"user_id": user, "account_id": account, "security_id": security, "date": "2024-01-10", "side": "buy", "quantity": 1e8, "price": 1e8, "fees": 0, "amount": 100})
		return security
	}
	first := trade("AAA.SW", "CHF")
	trade("BBB", "USD")
	if _, err := SetMarketDataEnabled(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	run := func(f *fake, errorsWant ...string) RefreshResult {
		t.Helper()
		SetQuoteProvider(f)
		r, err := RefreshPrices(ctx, user, "2024-02-01", 0)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(r.Errors)
		if !slices.Equal(r.Errors, errorsWant) {
			t.Fatalf("errors %q, want %q", r.Errors, errorsWant)
		}
		return r
	}

	run(&fake{currency: "CHF", history: func(symbol, from, to string) (History, error) {
		if symbol == "AAA.SW" {
			return History{}, &ProviderError{Message: "HTTP 503"}
		}
		return History{"USD", []PriceRow{{"2024-13-40", 1}}}, nil
	}, fx: func(string, string) ([]FxPoint, error) { return nil, errors.New("secret") }},
		"AAA.SW: HTTP 503", "BBB: The provider returned an invalid date.", "USD/CHF: errors.errorString")
	run(&fake{currency: "CHF"}, "BBB: quoted in CHF, expected USD")
	prices, err := ListPrices(ctx, user, first, 0)
	if err != nil || len(prices) != 2 {
		t.Fatalf("prices %v %v", prices, err)
	}

	again := &fake{currency: "CHF", history: func(symbol, from, to string) (History, error) {
		currency := "CHF"
		if symbol == "BBB" {
			currency = "usd"
		}
		return History{currency, []PriceRow{{"2023-01-01", 1}, {to, 0}, {from, 2}}}, nil
	}, fx: func(_, to string) ([]FxPoint, error) { return []FxPoint{{to, 0}}, nil }}
	r := run(again)
	if r.FxRates != 0 || r.Securities != 2 || r.FxPairs != 1 {
		t.Fatalf("result %+v", r)
	}
	// History continues from the last fetched day; the pair, whose history starts late, from the first trade.
	if !slices.Contains(again.calls, "AAA.SW 2024-02-01 2024-02-01") || !slices.Contains(again.calls, "USD/CHF 2024-01-10 2024-02-01") {
		t.Fatalf("calls %q", again.calls)
	}
	settings, err := GetMarketDataSettings(ctx, user)
	if err != nil || settings.LastError != nil || settings.LastRunAt == nil || !settings.Enabled {
		t.Fatalf("settings %+v %v", settings, err)
	}
}
