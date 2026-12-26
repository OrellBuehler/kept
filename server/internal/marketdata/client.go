// Package marketdata fetches daily prices and exchange rates from Yahoo Finance
// and keeps them up to date.
package marketdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // exchange time zones on hosts without a zone database

	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/quantity"
)

const (
	chartURL  = "https://query1.finance.yahoo.com/v8/finance/chart"
	searchURL = "https://query2.finance.yahoo.com/v1/finance/search"
	timeout   = 15 * time.Second
	userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"
	// Far above any answer of the two endpoints.
	maxBody = 32 << 20
)

// Quoted in a minor unit (pence, cents): the major-unit currency, the divisor being 100.
var minorUnitCurrencies = map[string]string{"GBp": "GBP", "GBX": "GBP", "ZAc": "ZAR", "ILA": "ILS"}

var kinds = map[string]string{"ETF": "etf", "EQUITY": "stock", "MUTUALFUND": "fund"}

var currencyCode = regexp.MustCompile(`^[A-Za-z]{3}$`)

func failure(message string, cause error) error {
	return &investments.ProviderError{Message: message, Cause: cause}
}

const (
	unexpected = "Yahoo Finance sent an unexpected response."
	noData     = "Yahoo Finance has no data."
)

// Yahoo is the quote provider; a nil Client is http.DefaultClient.
type Yahoo struct{ Client *http.Client }

func (y Yahoo) getJSON(ctx context.Context, address string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return failure("Could not reach Yahoo Finance.", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	client := y.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return failure("Yahoo Finance did not answer in time.", err)
		}
		return failure("Could not reach Yahoo Finance.", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	ok := res.StatusCode >= 200 && res.StatusCode < 300
	if err == nil && !json.Valid(body) {
		err = errors.New("not JSON")
	}
	switch {
	case err != nil && ok:
		return failure("Yahoo Finance sent an unreadable response.", err)
	case res.StatusCode == http.StatusTooManyRequests:
		return failure("Yahoo Finance is limiting requests. Try again later.", nil)
	case !ok:
		var detail struct {
			Chart struct {
				Error struct {
					Description *string `json:"description"`
				} `json:"error"`
			} `json:"chart"`
		}
		if json.Unmarshal(body, &detail) == nil && detail.Chart.Error.Description != nil {
			return failure("Yahoo Finance: "+*detail.Chart.Error.Description, nil)
		}
		return failure(fmt.Sprintf("Yahoo Finance answered with HTTP %d.", res.StatusCode), nil)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return failure(unexpected, err)
	}
	return nil
}

type series struct {
	Meta *struct {
		Currency             *string  `json:"currency"`
		ExchangeTimezoneName string   `json:"exchangeTimezoneName"`
		Gmtoffset            *float64 `json:"gmtoffset"`
	} `json:"meta"`
	Timestamp  []float64 `json:"timestamp"`
	Indicators *struct {
		Quote []struct {
			Close *[]*float64 `json:"close"`
		} `json:"quote"`
	} `json:"indicators"`
}

// roundSignificant keeps seven significant digits, what float32 carries: closes
// arrive as float32-ish values (773.38000488) and this recovers the quoted price.
func roundSignificant(n float64) float64 {
	_, exponent, _ := strings.Cut(strconv.FormatFloat(n, 'e', -1, 64), "e")
	e, _ := strconv.Atoi(exponent)
	shift := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(max(6-e, e-6))), nil))
	if e > 6 {
		shift.Inv(shift)
	}
	scaled := new(big.Rat).SetFloat64(n)
	scaled.Mul(scaled, shift).Add(scaled, big.NewRat(1, 2))
	rounded := new(big.Rat).SetInt(new(big.Int).Quo(scaled.Num(), scaled.Denom()))
	f, _ := rounded.Quo(rounded, shift).Float64()
	return f
}

func unixAt(date string, shiftDays int) string {
	t, _ := time.Parse(time.DateOnly, date)
	return strconv.FormatInt(t.AddDate(0, 0, shiftDays).Unix(), 10)
}

// localDate maps a Unix time to the exchange's calendar day. The named zone is
// preferred because it follows daylight saving; gmtoffset is the fallback.
func localDate(timestamp float64, zone *time.Location, offset float64) string {
	ms := int64(math.Trunc(timestamp * 1000))
	if zone == nil {
		ms += int64(offset * 1000)
		zone = time.UTC
	}
	return time.UnixMilli(ms).In(zone).Format(time.DateOnly)
}

func (y Yahoo) chart(ctx context.Context, symbol, from, to string) (*string, []investments.PriceRow, error) {
	// A day of margin on each side so the exchange-local day is never cut off.
	query := url.Values{"period1": {unixAt(from, -1)}, "period2": {unixAt(to, 2)}, "interval": {"1d"}}
	var body struct {
		Chart *struct {
			Result []series `json:"result"`
			Error  *struct {
				Description *string `json:"description"`
			} `json:"error"`
		} `json:"chart"`
	}
	if err := y.getJSON(ctx, chartURL+"/"+js.EncodeURIComponent(symbol)+"?"+query.Encode(), &body); err != nil {
		return nil, nil, err
	}
	if body.Chart == nil {
		return nil, nil, failure(unexpected, nil)
	}
	for _, s := range body.Chart.Result {
		if s.Meta == nil {
			return nil, nil, failure(unexpected, nil)
		}
		if s.Indicators != nil {
			for _, q := range s.Indicators.Quote {
				if q.Close == nil {
					return nil, nil, failure(unexpected, nil)
				}
			}
		}
	}
	if e := body.Chart.Error; e != nil {
		detail := "no data"
		if e.Description != nil {
			detail = *e.Description
		}
		return nil, nil, failure("Yahoo Finance: "+detail, nil)
	}
	if len(body.Chart.Result) == 0 {
		return nil, nil, failure(noData, nil)
	}
	s := body.Chart.Result[0]

	// close is adjusted retroactively for splits (but not for dividends), so these
	// quotes are in the units after every split; the valuation relies on that.
	var closes []*float64
	if s.Indicators != nil && len(s.Indicators.Quote) > 0 {
		closes = *s.Indicators.Quote[0].Close
	}
	var zone *time.Location
	if name := s.Meta.ExchangeTimezoneName; name != "" && name != "Local" {
		zone, _ = time.LoadLocation(name) // unknown zone: use gmtoffset
	}
	var offset float64
	if s.Meta.Gmtoffset != nil {
		offset = *s.Meta.Gmtoffset
	}
	// The last bar can repeat the previous day while the market is open; the later one wins.
	byDate := map[string]int64{}
	for i, timestamp := range s.Timestamp {
		if i >= len(closes) || closes[i] == nil || !(*closes[i] > 0) {
			continue
		}
		date := localDate(timestamp, zone, offset)
		if date < from || date > to {
			continue
		}
		price, err := quantity.FromProvider(roundSignificant(*closes[i]))
		if err != nil {
			return nil, nil, err
		}
		byDate[date] = price
	}
	points := make([]investments.PriceRow, 0, len(byDate))
	for date, price := range byDate {
		points = append(points, investments.PriceRow{Date: date, Price: price})
	}
	slices.SortFunc(points, func(a, b investments.PriceRow) int { return strings.Compare(a.Date, b.Date) })
	return s.Meta.Currency, points, nil
}

func (y Yahoo) History(ctx context.Context, symbol, from, to string) (investments.History, error) {
	currency, points, err := y.chart(ctx, symbol, from, to)
	if err != nil {
		return investments.History{}, err
	}
	if currency == nil || *currency == "" {
		return investments.History{}, failure("Yahoo Finance did not name a currency.", nil)
	}
	major, ok := minorUnitCurrencies[*currency]
	if !ok {
		return investments.History{Currency: js.Upper(*currency), Points: points}, nil
	}
	// Prices are positive: round half up.
	for i := range points {
		points[i].Price = (points[i].Price + 50) / 100
	}
	return investments.History{Currency: major, Points: points}, nil
}

func (y Yahoo) Fx(ctx context.Context, base, quote, from, to string) ([]investments.FxPoint, error) {
	if !currencyCode.MatchString(base) || !currencyCode.MatchString(quote) {
		return nil, failure("Not a currency code.", nil)
	}
	currency, points, err := y.chart(ctx, js.Upper(base)+js.Upper(quote)+"=X", from, to)
	if err != nil {
		return nil, err
	}
	if currency != nil && *currency != "" && js.Upper(*currency) != js.Upper(quote) {
		return nil, failure("Yahoo Finance quoted the pair in a different currency.", nil)
	}
	out := make([]investments.FxPoint, len(points))
	for i, p := range points {
		out[i] = investments.FxPoint{Date: p.Date, Rate: p.Price}
	}
	return out, nil
}

func (y Yahoo) Search(ctx context.Context, query string) ([]investments.SecurityMatch, error) {
	params := url.Values{"q": {query}, "quotesCount": {"10"}, "newsCount": {"0"}}
	var body struct {
		Quotes []struct {
			Symbol    string  `json:"symbol"`
			Shortname *string `json:"shortname"`
			Longname  *string `json:"longname"`
			QuoteType string  `json:"quoteType"`
			Isin      *string `json:"isin"`
		} `json:"quotes"`
	}
	if err := y.getJSON(ctx, searchURL+"?"+params.Encode(), &body); err != nil {
		return nil, err
	}
	out := []investments.SecurityMatch{}
	for _, q := range body.Quotes {
		if q.Symbol == "" {
			continue
		}
		m := investments.SecurityMatch{Symbol: q.Symbol, Name: q.Symbol, Isin: q.Isin}
		if q.Longname != nil {
			m.Name = *q.Longname
		} else if q.Shortname != nil {
			m.Name = *q.Shortname
		}
		if kind, ok := kinds[q.QuoteType]; ok {
			m.Kind = &kind
		}
		out = append(out, m)
	}
	return out, nil
}
