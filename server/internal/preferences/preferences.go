// Package preferences keeps how a user wants things shown.
package preferences

import (
	"context"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/money"
)

var (
	IBANDisplays = []string{"full", "masked", "hidden"}
	Locales      = []string{"en-GB", "de-CH", "de-DE", "fr-CH", "en-US"}
	pageSizes    = []int64{25, 50, 100, 200}
)

type Preferences struct {
	IBANDisplay     string `json:"ibanDisplay"`
	BlurAmounts     bool   `json:"blurAmounts"`
	Locale          string `json:"locale"`
	DefaultCurrency string `json:"defaultCurrency"`
	PageSize        int64  `json:"pageSize"`
	// InvestmentCashLiquid counts the cash part of investment accounts as liquid.
	InvestmentCashLiquid bool `json:"investmentCashLiquid"`
}

var Defaults = Preferences{IBANDisplay: "full", Locale: "en-GB", DefaultCurrency: "CHF", PageSize: 50}

func Parse(p *form.Parser) Preferences {
	return Preferences{
		IBANDisplay:     p.Str("ibanDisplay").OneOf(IBANDisplays, "Choose how IBANs are shown.").Get(),
		BlurAmounts:     checkbox(p, "blurAmounts"),
		Locale:          p.Str("locale").OneOf(Locales, "Choose a format.").Get(),
		DefaultCurrency: p.Str("defaultCurrency").OneOf(money.CommonCurrencies, "Choose a currency.").Get(),
		PageSize: func() int64 {
			v, ok := p.Raw("pageSize")
			if !ok {
				p.Abort("pageSize", "Invalid input: expected number, received NaN")
				return 0
			}
			s, _ := v.(string)
			n, err := strconv.ParseInt(js.Trim(s), 10, 64)
			if err != nil || !slices.Contains(pageSizes, n) {
				p.Abort("pageSize", "Choose a page size.")
			}
			return n
		}(),
		InvestmentCashLiquid: checkbox(p, "investmentCashLiquid"),
	}
}

func checkbox(p *form.Parser, name string) bool {
	v, _ := p.Raw(name)
	return v == true || v == "on" || v == "true"
}

// of takes the stored values. They can go stale (a locale that was removed); each falls back on its own.
func of(row *model.UserPreference) Preferences {
	if row == nil {
		return Defaults
	}
	out := Preferences{IBANDisplay: row.IBANDisplay, BlurAmounts: row.BlurAmounts, Locale: row.Locale, DefaultCurrency: row.DefaultCurrency,
		PageSize: row.PageSize, InvestmentCashLiquid: row.InvestmentCashLiquid}
	if !slices.Contains(IBANDisplays, out.IBANDisplay) {
		out.IBANDisplay = Defaults.IBANDisplay
	}
	if !slices.Contains(Locales, out.Locale) {
		out.Locale = Defaults.Locale
	}
	if !slices.Contains(money.CommonCurrencies, out.DefaultCurrency) {
		out.DefaultCurrency = Defaults.DefaultCurrency
	}
	if !slices.Contains(pageSizes, out.PageSize) {
		out.PageSize = Defaults.PageSize
	}
	return out
}

func Get(ctx context.Context, userID string) (Preferences, error) {
	row, err := db.First[model.UserPreference](ctx, "SELECT * FROM user_preferences WHERE user_id = ? LIMIT 1", userID)
	return of(row), err
}

// Update reads, changes and writes in one transaction, so concurrent changes of different settings both survive.
func Update(ctx context.Context, userID string, change func(p *Preferences)) (Preferences, error) {
	return db.TxValue(ctx, locks.Preferences(userID), func(ctx context.Context) (Preferences, error) {
		previous, err := Get(ctx, userID)
		if err != nil {
			return previous, err
		}
		next := previous
		change(&next)
		set := db.Values{"iban_display": next.IBANDisplay, "blur_amounts": next.BlurAmounts, "locale": next.Locale,
			"default_currency": next.DefaultCurrency, "page_size": next.PageSize, "investment_cash_liquid": next.InvestmentCashLiquid}
		n, err := db.Update(ctx, "user_preferences", set, "user_id = ?", userID)
		if err == nil && n == 0 {
			set["user_id"] = userID
			_, err = db.Insert(ctx, "user_preferences", set)
		}
		if err != nil {
			return next, err
		}
		return next, audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "preference.update", EntityID: userID}, audit.Object(previous), audit.Object(next))
	})
}
