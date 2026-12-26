package investments

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
)

type FxPoint struct {
	Date string `json:"date"`
	Rate int64  `json:"rate"`
}

type History struct {
	// Currency the points are quoted in, after any minor-unit normalisation.
	Currency string     `json:"currency"`
	Points   []PriceRow `json:"points"`
}

type SecurityMatch struct {
	Symbol   string  `json:"symbol"`
	Name     string  `json:"name"`
	Currency *string `json:"currency"`
	Kind     *string `json:"kind"`
	Isin     *string `json:"isin"`
}

// QuoteProvider is a source of daily closing prices. Dates are YYYY-MM-DD, from
// and to inclusive.
type QuoteProvider interface {
	History(ctx context.Context, symbol, from, to string) (History, error)
	// Fx is units of quote per one unit of base.
	Fx(ctx context.Context, base, quote, from, to string) ([]FxPoint, error)
	Search(ctx context.Context, query string) ([]SecurityMatch, error)
}

// ProviderError is a failure of a provider whose message is written for the
// user (no secrets, no request data). Anything else a provider returns is
// unexpected and shown as a generic error.
type ProviderError struct {
	Message string
	Cause   error
}

func (e *ProviderError) Error() string { return e.Message }
func (e *ProviderError) Unwrap() error { return e.Cause }

var provider atomic.Pointer[QuoteProvider]

// SetQuoteProvider registers the quote provider; nil unregisters it.
func SetQuoteProvider(p QuoteProvider) {
	if p == nil {
		provider.Store(nil)
		return
	}
	provider.Store(&p)
}

func GetQuoteProvider() QuoteProvider {
	if p := provider.Load(); p != nil {
		return *p
	}
	return nil
}

type MarketDataSettings struct {
	Enabled   bool    `json:"enabled"`
	LastRunAt *int64  `json:"lastRunAt"`
	LastError *string `json:"lastError"`
}

func GetMarketDataSettings(ctx context.Context, userID string) (MarketDataSettings, error) {
	type row struct {
		Enabled   bool        `db:"enabled"`
		LastRunAt *db.Instant `db:"last_run_at"`
		LastError *string     `db:"last_error"`
	}
	r, err := db.First[row](ctx, "SELECT enabled, last_run_at, last_error FROM market_data_settings WHERE user_id = ? LIMIT 1", userID)
	if err != nil || r == nil {
		return MarketDataSettings{}, err
	}
	out := MarketDataSettings{Enabled: r.Enabled, LastError: r.LastError}
	if r.LastRunAt != nil {
		ms := r.LastRunAt.Ms()
		out.LastRunAt = &ms
	}
	return out, nil
}

// SetMarketDataEnabled is one atomic upsert on the unique user id, so
// concurrent calls cannot collide.
func SetMarketDataEnabled(ctx context.Context, userID string, enabled bool) (MarketDataSettings, error) {
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		previous, err := db.Value[bool](ctx, "SELECT enabled FROM market_data_settings WHERE user_id = ? LIMIT 1", userID)
		if err != nil {
			return err
		}
		if _, err := db.InsertOn(ctx, "market_data_settings", db.Values{"user_id": userID, "enabled": enabled},
			"ON CONFLICT (user_id) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at"); err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "market_data_setting.update", EntityID: userID},
			audit.Snapshot{"enabled": previous}, audit.Snapshot{"enabled": enabled})
	})
	if err != nil {
		return MarketDataSettings{}, err
	}
	return GetMarketDataSettings(ctx, userID)
}

// ListMarketDataUserIDs is the users who opted in to market data.
func ListMarketDataUserIDs(ctx context.Context) ([]string, error) {
	return db.All[string](ctx, "SELECT user_id FROM market_data_settings WHERE enabled = ?", true)
}

// recordRun never touches enabled, so a concurrent toggle survives.
func recordRun(ctx context.Context, userID string, now db.Instant, lastError *string) error {
	_, err := db.InsertOn(ctx, "market_data_settings", db.Values{"user_id": userID, "last_run_at": now, "last_error": lastError},
		"ON CONFLICT (user_id) DO UPDATE SET last_run_at = excluded.last_run_at, last_error = excluded.last_error, updated_at = excluded.updated_at")
	return err
}

type RefreshResult struct {
	Securities int `json:"securities"`
	FxPairs    int `json:"fxPairs"`
	Prices     int `json:"prices"`
	FxRates    int `json:"fxRates"`
	// Errors has one entry per failed request; also stored as the last error.
	Errors []string `json:"errors"`
}

const (
	maxErrorLength = 500
	// Fetched history that starts later than this after the first trade is
	// refetched from the first trade.
	backfillGapDays = 7
)

type span struct{ first, last string }

// fetchFrom is the first trade or, when history exists, its last date
// (inclusive, so the most recent close is refreshed), unless that history
// starts well after the first trade.
func fetchFrom(firstTrade string, have span) string {
	if have.first == "" || have.first > dates.AddDays(firstTrade, backfillGapDays) {
		return firstTrade
	}
	return max(have.last, firstTrade)
}

// describe: only a provider error's message is written for the user. Anything
// else (a database error carries SQL text and bound parameters) is described
// without its message.
func describe(err error) string {
	var p *ProviderError
	if errors.As(err, &p) {
		return p.Message
	}
	return errs.Describe(err)
}

var errInvalidDate = &ProviderError{Message: "The provider returned an invalid date."}

// RefreshPrices fetches daily prices for every security with a symbol and every
// security-to-account currency pair in use, from the first trade (or the last
// fetched day) up to today. Only symbols and currency pairs go to the provider.
// Failures of single requests do not stop the run; they are collected. A zero
// now means the current time.
func RefreshPrices(ctx context.Context, userID, today string, now db.Instant) (RefreshResult, error) {
	result := RefreshResult{Errors: []string{}}
	settings, err := GetMarketDataSettings(ctx, userID)
	if err != nil {
		return result, err
	}
	if !settings.Enabled {
		return result, errs.New(errs.Conflict, "Market data is turned off.")
	}
	source := GetQuoteProvider()
	if source == nil {
		return result, errs.New(errs.Invalid, "No market data provider is available.")
	}
	if now == 0 {
		now = clock.Now()
	}
	type use struct {
		SecurityID      string  `db:"security_id"`
		Symbol          *string `db:"symbol"`
		Currency        string  `db:"currency"`
		AccountCurrency string  `db:"account_currency"`
		First           string  `db:"first"`
	}
	uses, err := db.All[use](ctx, `SELECT s.id AS security_id, s.symbol, s.currency, a.currency AS account_currency, min(t.date) AS first
		FROM trades t JOIN securities s ON s.id = t.security_id JOIN accounts a ON a.id = t.account_id
		WHERE t.user_id = ? GROUP BY s.id, s.symbol, s.currency, a.currency`, userID)
	if err != nil {
		return result, err
	}
	type spanRow struct {
		Key   string `db:"key"`
		First string `db:"first"`
		Last  string `db:"last"`
	}
	spans := func(q string) (map[string]span, error) {
		rows, err := db.All[spanRow](ctx, q, userID)
		out := map[string]span{}
		for _, r := range rows {
			out[r.Key] = span{r.First, r.Last}
		}
		return out, err
	}
	priceSpan, err := spans(`SELECT security_id AS key, min(date) AS first, max(date) AS last FROM security_prices
		WHERE user_id = ? AND source = 'provider' GROUP BY security_id`)
	if err != nil {
		return result, err
	}
	fxSpan, err := spans(`SELECT base || '/' || quote AS key, min(date) AS first, max(date) AS last FROM fx_rates
		WHERE user_id = ? AND source = 'provider' GROUP BY base, quote`)
	if err != nil {
		return result, err
	}

	type target struct{ securityID, symbol, currency, firstTrade string }
	type pair struct{ base, quote, firstTrade string }
	var symbols []*target
	var pairs []*pair
	bySecurity := map[string]*target{}
	byPair := map[string]*pair{}
	for _, u := range uses {
		if u.Symbol != nil {
			if t := bySecurity[u.SecurityID]; t == nil {
				t = &target{u.SecurityID, *u.Symbol, u.Currency, u.First}
				bySecurity[u.SecurityID], symbols = t, append(symbols, t)
			} else if u.First < t.firstTrade {
				t.firstTrade = u.First
			}
		}
		if u.Currency != u.AccountCurrency {
			key := u.Currency + "/" + u.AccountCurrency
			if p := byPair[key]; p == nil {
				p = &pair{u.Currency, u.AccountCurrency, u.First}
				byPair[key], pairs = p, append(pairs, p)
			} else if u.First < p.firstTrade {
				p.firstTrade = u.First
			}
		}
	}

	validDates := func(from string, date string) (bool, error) {
		if !form.IsDate(date) {
			return false, errInvalidDate
		}
		return date >= from && date <= today, nil
	}
	refreshSecurity := func(t *target, from string) (int, error) {
		history, err := source.History(ctx, t.symbol, from, today)
		if err != nil {
			return 0, err
		}
		if js.Upper(history.Currency) != t.currency {
			return 0, &ProviderError{Message: "quoted in " + history.Currency + ", expected " + t.currency}
		}
		var points []PriceRow
		for _, p := range history.Points {
			in, err := validDates(from, p.Date)
			if err != nil {
				return 0, err
			}
			if in {
				points = append(points, p)
			}
		}
		return UpsertProviderPrices(ctx, userID, t.securityID, points)
	}
	refreshPair := func(p *pair, from string) (int, error) {
		points, err := source.Fx(ctx, p.base, p.quote, from, today)
		if err != nil {
			return 0, err
		}
		var rows []FxRateRow
		for _, point := range points {
			in, err := validDates(from, point.Date)
			if err != nil {
				return 0, err
			}
			if in && point.Rate > 0 {
				rows = append(rows, FxRateRow{p.base, p.quote, point.Date, point.Rate})
			}
		}
		return UpsertFxRates(ctx, userID, rows)
	}

	for _, t := range symbols {
		from := fetchFrom(t.firstTrade, priceSpan[t.securityID])
		if from > today {
			continue
		}
		n, err := refreshSecurity(t, from)
		if err != nil {
			result.Errors = append(result.Errors, t.symbol+": "+describe(err))
			continue
		}
		result.Prices += n
		result.Securities++
	}
	for _, p := range pairs {
		key := p.base + "/" + p.quote
		from := fetchFrom(p.firstTrade, fxSpan[key])
		if from > today {
			continue
		}
		n, err := refreshPair(p, from)
		if err != nil {
			result.Errors = append(result.Errors, key+": "+describe(err))
			continue
		}
		result.FxRates += n
		result.FxPairs++
	}
	var lastError *string
	if len(result.Errors) > 0 {
		s := js.Slice(strings.Join(result.Errors, "; "), 0, maxErrorLength)
		lastError = &s
	}
	return result, recordRun(ctx, userID, now, lastError)
}
