// Package investments keeps securities, trades, prices and exchange rates, and
// values what an account holds.
package investments

import (
	"cmp"
	"math/big"
	"slices"
	"sort"

	"github.com/OrellBuehler/kept/server/internal/quantity"
)

// Holdings model
//
//   - Pure: no database access. load.go fills HoldingsInput from the database.
//   - Trades on the same date apply splits first, then buys, then sells. A
//     trade dated D counts in the holdings of D (end-of-day, like transactions);
//     a split dated D is the ex-date, so that day's buys and sells are already
//     in post-split shares.
//   - A split multiplies the held quantity by new / old, keeps the total cost
//     basis (so the average cost per share is divided) and adjusts the
//     trade-price fallback by the same ratio. The ratio is exact when the trade
//     carries SplitNew and SplitOld (integer math, so 3 shares after a 1:3
//     reverse split are exactly 1); otherwise Quantity (scaled by 1e8) is the
//     ratio. Rounding is half away from zero at 1e-8.
//   - Split-adjusted provider prices: a provider's daily close is adjusted
//     retroactively for every split, so a quote is in post-split terms of the
//     latest split the provider knew about. Valuing a date D therefore uses
//     quantity at D * (ratio of every split dated after D) * provider price,
//     i.e. the quantity restated in the units the quote is in. Splits dated on
//     or before D are already in the quantity, so a provider quote dated before
//     a split still applies after it, to the larger quantity. This only holds
//     for quotes fetched after the split was recorded, which is why recording,
//     changing or deleting a split discards the security's provider prices (see
//     trades.go); the next refresh backfills them.
//   - Manual prices and trade prices stay as recorded (in the units of their own
//     date) and always use the quantity at D. A manual price dated before a split
//     is stale after it, as is a trade price, and falls back to the adjusted
//     trade price; a provider price is not stale because of a split.
//   - Cost basis uses the average-cost method: a sell removes basis in
//     proportion to the quantity sold. A buy adds its amount (cash paid
//     including fees, in the account currency).
//   - Price on D: the latest price dated <= D (a manual price wins over a
//     fetched one on the same date), or the latest trade price when a buy or
//     sell (or, for a manual price, a split) is newer than every price (or there
//     is no price at all).
//   - Exchange rate from the security's currency to the account currency: 1 for
//     the same currency, otherwise the latest rate dated <= D, direct or inverse
//     pair. Without any rate the position is valued at its cost basis and
//     flagged as estimated.
//
// Amounts too large for a safe integer panic with quantity's range error, which
// the callers' boundaries (requests, jobs) turn into a failure.

const (
	Buy   = "buy"
	Sell  = "sell"
	Split = "split"

	Manual    = "manual"
	Provider  = "provider"
	FromTrade = "trade"
)

type HoldingSecurity struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

type HoldingTrade struct {
	SecurityID string `db:"security_id" json:"securityId"`
	Date       string `db:"date" json:"date"`
	Side       string `db:"side" json:"side"`
	Quantity   int64  `db:"quantity" json:"quantity"`
	// Price per unit, in the security's currency.
	Price int64 `db:"price" json:"price"`
	// Amount in the account currency, positive; 0 for a split.
	Amount int64 `db:"amount" json:"amount"`
	// SplitNew : SplitOld is the exact ratio of a split; Quantity is used without it.
	SplitNew *int64 `db:"split_new" json:"splitNew"`
	SplitOld *int64 `db:"split_old" json:"splitOld"`
}

type HoldingPrice struct {
	SecurityID string `db:"security_id" json:"securityId"`
	Date       string `db:"date" json:"date"`
	Price      int64  `db:"price" json:"price"`
	Source     string `db:"source" json:"source"`
}

type HoldingFxRate struct {
	Base   string `db:"base" json:"base"`
	Quote  string `db:"quote" json:"quote"`
	Date   string `db:"date" json:"date"`
	Rate   int64  `db:"rate" json:"rate"`
	Source string `db:"source" json:"source"`
}

type HoldingsInput struct {
	AccountCurrency string            `json:"accountCurrency"`
	Securities      []HoldingSecurity `json:"securities"`
	Trades          []HoldingTrade    `json:"trades"`
	Prices          []HoldingPrice    `json:"prices"`
	Fx              []HoldingFxRate   `json:"fx"`
}

type Position struct {
	SecurityID string `json:"securityId"`
	Name       string `json:"name"`
	// Currency of Price.
	Currency  string `json:"currency"`
	Quantity  int64  `json:"quantity"`
	Price     int64  `json:"price"`
	PriceDate string `json:"priceDate"`
	// PriceSource is Manual, Provider or FromTrade.
	PriceSource string `json:"priceSource"`
	// FxRate from the security's to the account's currency; nil when none is known.
	FxRate *int64 `json:"fxRate"`
	// Value, Cost (the remaining cost basis) and Gain in the account currency.
	Value int64 `json:"value"`
	Cost  int64 `json:"cost"`
	Gain  int64 `json:"gain"`
	// Estimated: valued at the cost basis because an exchange rate is missing.
	Estimated bool `json:"estimated"`
}

type HoldingsValue struct {
	Value     int64      `json:"value"`
	Cost      int64      `json:"cost"`
	Positions []Position `json:"positions"`
	Estimated bool       `json:"estimated"`
}

func must(v int64, err error) int64 {
	if err != nil {
		panic(err)
	}
	return v
}

// upperBound counts the entries dated <= target.
func upperBound[T any](sorted []T, date func(T) string, target string) int {
	return sort.Search(len(sorted), func(i int) bool { return date(sorted[i]) > target })
}

func latestAt[T any](sorted []T, date func(T) string, target string) *T {
	if i := upperBound(sorted, date, target); i > 0 {
		return &sorted[i-1]
	}
	return nil
}

// dedupe keeps one value per date, sorted; a manual one beats another source.
func dedupe[T any](rows []T, date, source func(T) string) []T {
	at := map[string]int{}
	out := []T{}
	for _, r := range rows {
		i, ok := at[date(r)]
		if !ok {
			at[date(r)] = len(out)
			out = append(out, r)
		} else if source(r) == Manual && source(out[i]) != Manual {
			out[i] = r
		}
	}
	slices.SortStableFunc(out, func(a, b T) int { return cmp.Compare(date(a), date(b)) })
	return out
}

func sideOrder(side string) int {
	switch side {
	case Split:
		return 0
	case Buy:
		return 1
	}
	return 2
}

func sortTrades(trades []HoldingTrade) []HoldingTrade {
	sorted := slices.Clone(trades)
	slices.SortStableFunc(sorted, func(a, b HoldingTrade) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(sideOrder(a.Side), sideOrder(b.Side)))
	})
	return sorted
}

type step struct {
	date string
	// tradeDate is the date of the latest buy or sell; splits do not count.
	tradeDate                  string
	quantity, cost, tradePrice int64
}

func stepDate(s step) string { return s.date }

var scale = big.NewInt(100_000_000)

// ratio is a split as an exact fraction: new / old, else the scaled quantity over 1e8.
func (t HoldingTrade) ratio() (num, den *big.Int) {
	if t.SplitNew != nil && t.SplitOld != nil && *t.SplitNew > 0 && *t.SplitOld > 0 {
		return big.NewInt(*t.SplitNew), big.NewInt(*t.SplitOld)
	}
	return big.NewInt(t.Quantity), scale
}

func timeline(trades []HoldingTrade) []step {
	var steps []step
	var s step
	for _, t := range sortTrades(trades) {
		s.date = t.Date
		switch {
		case t.Side == Split:
			if s.quantity > 0 {
				num, den := t.ratio()
				s.quantity = must(quantity.ScaleBy(s.quantity, num, den))
				s.tradePrice = must(quantity.ScaleBy(s.tradePrice, den, num))
			}
			steps = append(steps, s)
			continue
		case t.Side == Buy:
			s.quantity += t.Quantity
			s.cost += t.Amount
		case t.Quantity >= s.quantity:
			s.quantity, s.cost = 0, 0
		default:
			s.cost -= must(quantity.ProportionOf(s.cost, t.Quantity, s.quantity))
			s.quantity -= t.Quantity
		}
		s.tradeDate, s.tradePrice = t.Date, t.Price
		steps = append(steps, s)
	}
	return steps
}

type fraction struct{ num, den *big.Int }

// splitTail is the splits of one security by date, with the product of all
// ratios from each split onwards; the last entry of tails is 1 / 1.
type splitTail struct {
	dates []string
	tails []fraction
}

func splitTailOf(trades []HoldingTrade) splitTail {
	var splits []HoldingTrade
	for _, t := range sortTrades(trades) {
		if t.Side == Split {
			splits = append(splits, t)
		}
	}
	out := splitTail{tails: make([]fraction, len(splits)+1)}
	out.tails[len(splits)] = fraction{big.NewInt(1), big.NewInt(1)}
	for i := len(splits) - 1; i >= 0; i-- {
		num, den := splits[i].ratio()
		next := out.tails[i+1]
		out.tails[i] = fraction{new(big.Int).Mul(next.num, num), new(big.Int).Mul(next.den, den)}
	}
	for _, s := range splits {
		out.dates = append(out.dates, s.Date)
	}
	return out
}

const one = 100_000_000

// HoldingsAt values holdings on a date.
type HoldingsAt func(date string) HoldingsValue

func priceDate(p HoldingPrice) string   { return p.Date }
func priceSource(p HoldingPrice) string { return p.Source }
func rateDate(r HoldingFxRate) string   { return r.Date }
func rateSource(r HoldingFxRate) string { return r.Source }

// MakeHoldingsAt prepares a lookup: O(n log n) once, O(securities * log n) per date.
func MakeHoldingsAt(in HoldingsInput) HoldingsAt {
	securities := map[string]HoldingSecurity{}
	for _, s := range in.Securities {
		securities[s.ID] = s
	}
	var ids []string
	trades := map[string][]HoldingTrade{}
	for _, t := range in.Trades {
		if trades[t.SecurityID] == nil {
			ids = append(ids, t.SecurityID)
		}
		trades[t.SecurityID] = append(trades[t.SecurityID], t)
	}
	steps := map[string][]step{}
	tails := map[string]splitTail{}
	for id, list := range trades {
		steps[id], tails[id] = timeline(list), splitTailOf(list)
	}
	prices := map[string][]HoldingPrice{}
	for _, p := range in.Prices {
		prices[p.SecurityID] = append(prices[p.SecurityID], p)
	}
	for id, list := range prices {
		prices[id] = dedupe(list, priceDate, priceSource)
	}
	rates := map[string][]HoldingFxRate{}
	for _, r := range in.Fx {
		if r.Rate > 0 {
			rates[r.Base+"/"+r.Quote] = append(rates[r.Base+"/"+r.Quote], r)
		}
	}
	for pair, list := range rates {
		rates[pair] = dedupe(list, rateDate, rateSource)
	}
	fxAt := func(currency, date string) (rate int64, inverse, ok bool) {
		if currency == in.AccountCurrency {
			return one, false, true
		}
		direct := latestAt(rates[currency+"/"+in.AccountCurrency], rateDate, date)
		inv := latestAt(rates[in.AccountCurrency+"/"+currency], rateDate, date)
		if direct != nil && (inv == nil || direct.Date >= inv.Date) {
			return direct.Rate, false, true
		}
		if inv != nil {
			return inv.Rate, true, true
		}
		return 0, false, false
	}

	return func(date string) HoldingsValue {
		out := HoldingsValue{Positions: []Position{}}
		for _, id := range ids {
			security, known := securities[id]
			s := latestAt(steps[id], stepDate, date)
			if !known || s == nil || s.quantity <= 0 {
				continue
			}
			p := Position{SecurityID: id, Name: security.Name, Currency: security.Currency, Quantity: s.quantity, Cost: s.cost,
				Price: s.tradePrice, PriceDate: s.date, PriceSource: FromTrade}
			priced := s.quantity
			if market := latestAt(prices[id], priceDate, date); market != nil {
				manual := market.Source == Manual
				// A manual quote is in the units of its own date, so any later step, a
				// split included, makes it stale. A provider quote is split-adjusted:
				// only a later buy or sell does.
				staleBefore := s.tradeDate
				if manual {
					staleBefore = s.date
				}
				if market.Date >= staleBefore {
					p.Price, p.PriceDate, p.PriceSource = market.Price, market.Date, Provider
					if manual {
						p.PriceSource = Manual
					} else {
						// A provider quote is in the units after every split, so restate the quantity in them.
						tail := tails[id]
						f := tail.tails[upperBound(tail.dates, func(d string) string { return d }, date)]
						if f.num.Cmp(f.den) != 0 {
							priced = must(quantity.ScaleBy(s.quantity, f.num, f.den))
						}
					}
				}
			}
			rate, inverse, ok := fxAt(security.Currency, date)
			if ok {
				p.Value = must(quantity.ValueOf(priced, p.Price, rate, in.AccountCurrency, inverse))
				if inverse {
					rate = must(quantity.Invert(rate))
				}
				p.FxRate = &rate
			} else {
				p.Value, p.Estimated = p.Cost, true
			}
			p.Gain = p.Value - p.Cost
			out.Value += p.Value
			out.Cost += p.Cost
			out.Estimated = out.Estimated || p.Estimated
			out.Positions = append(out.Positions, p)
		}
		slices.SortFunc(out.Positions, func(a, b Position) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.SecurityID, b.SecurityID))
		})
		return out
	}
}

// running calls visit with the quantity held before and after each trade, in
// order (splits first, buys before sells on a date), until it returns false.
func running(trades []HoldingTrade, visit func(t HoldingTrade, before, after int64) bool) error {
	var held int64
	for _, t := range sortTrades(trades) {
		before := held
		switch t.Side {
		case Split:
			num, den := t.ratio()
			v, err := quantity.ScaleBy(held, num, den)
			if err != nil {
				return err
			}
			held = v
		case Buy:
			held += t.Quantity
		default:
			held -= t.Quantity
		}
		if !visit(t, before, held) {
			return nil
		}
	}
	return nil
}

// FirstOversell is the first date on which the running quantity of a
// security's trades goes negative, or nil. The error means a split makes the
// quantity too large to represent.
func FirstOversell(trades []HoldingTrade) (*string, error) {
	var found *string
	err := running(trades, func(t HoldingTrade, _, after int64) bool {
		if after < 0 {
			found = &t.Date
		}
		return found == nil
	})
	return found, err
}

// FirstEmptySplit is the first date of a split that finds no shares to split, or nil.
func FirstEmptySplit(trades []HoldingTrade) (*string, error) {
	var found *string
	err := running(trades, func(t HoldingTrade, before, _ int64) bool {
		if t.Side == Split && before <= 0 {
			found = &t.Date
		}
		return found == nil
	})
	return found, err
}

// HeldQuantity is the quantity held after all of a security's trades.
func HeldQuantity(trades []HoldingTrade) (int64, error) {
	var held int64
	err := running(trades, func(_ HoldingTrade, _, after int64) bool { held = after; return true })
	return held, err
}
