package marketdata

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/investments"
)

type answer func(*http.Request) (int, string)

func (a answer) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := a(r)
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func yahoo(status int, body string) Yahoo {
	return Yahoo{&http.Client{Transport: answer(func(*http.Request) (int, string) { return status, body })}}
}

func TestHistory(t *testing.T) {
	// 22:30 UTC is already the next day in Sydney; the second bar of a day wins.
	body := `{"chart":{"result":[{"meta":{"currency":"GBp","exchangeTimezoneName":"Australia/Sydney"},
		"timestamp":[1704493800,1704672000,1704675600,1704758400],
		"indicators":{"quote":[{"close":[773.38000488,100,12345.678,null]}]}}],"error":null}}`
	h, err := yahoo(200, body).History(context.Background(), "A B", "2024-01-01", "2024-01-31")
	if err != nil {
		t.Fatal(err)
	}
	want := []investments.PriceRow{{Date: "2024-01-06", Price: 773380000}, {Date: "2024-01-08", Price: 12345680000}}
	if h.Currency != "GBP" || !slices.Equal(h.Points, want) {
		t.Fatalf("%+v", h)
	}
}

func TestFailures(t *testing.T) {
	for _, c := range []struct {
		status     int
		body, want string
	}{
		{200, "<html>", "Yahoo Finance sent an unreadable response."},
		{429, "slow down", "Yahoo Finance is limiting requests. Try again later."},
		{404, `{"chart":{"result":null,"error":{"description":"No data found"}}}`, "Yahoo Finance: No data found"},
		{500, "", "Yahoo Finance answered with HTTP 500."},
		{200, `{}`, unexpected},
		{200, `{"chart":{"result":[]}}`, noData},
		{200, `{"chart":{"result":[{"meta":{}}]}}`, "Yahoo Finance did not name a currency."},
	} {
		_, err := yahoo(c.status, c.body).History(context.Background(), "A", "2024-01-01", "2024-01-31")
		if err == nil || err.Error() != c.want {
			t.Errorf("%d %s: %v", c.status, c.body, err)
		}
	}
}

func TestSearch(t *testing.T) {
	got, err := yahoo(200, `{"quotes":[{"symbol":"AAA.SW","shortname":"Alpha","quoteType":"ETF"},{"shortname":"none"}]}`).Search(context.Background(), "al")
	if err != nil || len(got) != 1 || got[0].Name != "Alpha" || *got[0].Kind != "etf" || got[0].Currency != nil || got[0].Isin != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestRunRefresh(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(db.Config{Path: filepath.Join(t.TempDir(), "kept.db"), TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	var asked []string
	investments.SetQuoteProvider(Yahoo{&http.Client{Transport: answer(func(r *http.Request) (int, string) {
		asked = append(asked, r.URL.Path)
		return 500, ""
	})}})
	t.Cleanup(func() { d.Close(); investments.SetQuoteProvider(nil) })
	insert := func(table string, v db.Values) string {
		t.Helper()
		id, err := db.Insert(ctx, table, v)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	for _, u := range []struct {
		name    string
		enabled bool
	}{{"a", true}, {"b", false}, {"c", true}} {
		user := insert("users", db.Values{"username": u.name, "password_hash": "x", "role": "member"})
		account := insert("accounts", db.Values{"user_id": user, "name": "Depot", "type": "brokerage", "currency": "CHF"})
		security := insert("securities", db.Values{"user_id": user, "name": u.name, "kind": "etf", "symbol": u.name, "currency": "CHF"})
		insert("trades", db.Values{"user_id": user, "account_id": account, "security_id": security, "date": "2024-01-10", "side": "buy", "quantity": 1, "price": 1, "fees": 0, "amount": 1})
		if _, err := investments.SetMarketDataEnabled(ctx, user, u.enabled); err != nil {
			t.Fatal(err)
		}
	}
	if err := RunRefresh(ctx, 0); err != nil {
		t.Fatal(err)
	}
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"/v8/finance/chart/a", "/v8/finance/chart/c"}) {
		t.Fatalf("asked %q", asked)
	}
}
