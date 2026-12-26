package money

import (
	"math/big"
	"strings"
)

// style is how a locale writes amounts. In front of the number (the default) the
// sign goes before the symbol, or with inner between symbol and number.
type style struct {
	group, point string
	// after: the symbol follows the number. inner: "CHF-5.00". A symbol in front
	// of the number has a space where spaced, a code always has one.
	after, inner, spaced bool
	symbols              map[string]string
}

var english = map[string]string{
	"AUD": "A$", "BRL": "R$", "CAD": "CA$", "CNY": "CN¥", "EUR": "€", "GBP": "£", "HKD": "HK$", "ILS": "₪", "INR": "₹", "JPY": "¥", "KRW": "₩",
	"MXN": "MX$", "NZD": "NZ$", "PHP": "₱", "TWD": "NT$", "USD": "$", "VND": "₫", "XAF": "FCFA", "XCD": "EC$", "XCG": "Cg.", "XOF": "F\u202fCFA", "XPF": "CFPF",
}

func with(base map[string]string, changes ...string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for i := 0; i < len(changes); i += 2 {
		if changes[i+1] == "" {
			delete(out, changes[i])
		} else {
			out[changes[i]] = changes[i+1]
		}
	}
	return out
}

var german = with(english, "ATS", "öS", "AUD", "AU$", "BGM", "BGK", "BGO", "BGJ", "DEM", "DM", "PHP", "", "THB", "฿")

var styles = map[string]style{
	"en":    {group: ",", point: ".", symbols: english},
	"en-US": {group: ",", point: ".", symbols: english},
	"en-GB": {group: ",", point: ".", symbols: with(english, "JPY", "JP¥", "USD", "US$")},
	"de-CH": {group: "'", point: ".", inner: true, spaced: true, symbols: with(german, "EUR", "")},
	"de-DE": {group: ".", point: ",", after: true, symbols: german},
	"fr-CH": {group: "'", point: ".", after: true, symbols: map[string]string{
		"ARS": "$AR", "AUD": "$AU", "BEF": "FB", "BMD": "$BM", "BND": "$BN", "BRL": "R$", "BZD": "$BZ", "CAD": "$CA", "CLP": "$CL", "COP": "$CO", "CYP": "£CY",
		"EUR": "€", "FJD": "$FJ", "FKP": "£FK", "FRF": "F", "GBP": "£GB", "GIP": "£GI", "IEP": "£IE", "ILP": "£IL", "ILS": "₪", "INR": "₹", "ITL": "₤IT",
		"KRW": "₩", "LBP": "£LB", "MTP": "£MT", "MXN": "$MX", "NAD": "$NA", "NZD": "$NZ", "RHD": "$RH", "SBD": "$SB", "SGD": "$SG", "SRD": "$SR", "TTD": "$TT",
		"USD": "$US", "UYU": "$UY", "VND": "₫", "WST": "$WS", "XAF": "FCFA", "XCG": "Cg.", "XOF": "F\u202fCFA", "XPF": "FCFP"}},
}

// FormatIn writes an amount the way a person set it up, e.g. "CHF 1'234.50" for
// de-CH. An unknown locale gets the English form.
func FormatIn(value int64, code, locale string) string {
	s, ok := styles[locale]
	if !ok {
		return Format(value, code)
	}
	code = strings.ToUpper(code)
	digits := Exponent(code)
	text := new(big.Int).Abs(big.NewInt(value)).String()
	for len(text) <= digits {
		text = "0" + text
	}
	number := Group(text[:len(text)-digits], s.group)
	if digits > 0 {
		number += s.point + text[len(text)-digits:]
	}
	sign := ""
	if value < 0 {
		sign = "-"
	}
	symbol, known := s.symbols[code]
	if !known {
		symbol = code
	}
	switch {
	case s.after:
		return sign + number + "\u00a0" + symbol
	case s.inner && value < 0:
		return symbol + sign + number
	case s.spaced || !known || strings.HasSuffix(symbol, "A") || strings.HasSuffix(symbol, "F") || strings.HasSuffix(symbol, "."):
		return sign + symbol + "\u00a0" + number
	}
	return sign + symbol + number
}
