// Package reports builds the PDF reports.
package reports

import (
	"strings"

	"github.com/OrellBuehler/kept/server/internal/money"
)

// symbols are the currencies that are not written as their code in de-CH.
var symbols = map[string]string{
	"ATS": "öS", "AUD": "AU$", "BGM": "BGK", "BGO": "BGJ", "BRL": "R$", "CAD": "CA$", "CNY": "CN¥", "DEM": "DM",
	"GBP": "£", "HKD": "HK$", "ILS": "₪", "INR": "₹", "JPY": "¥", "KRW": "₩", "MXN": "MX$", "NZD": "NZ$",
	"THB": "฿", "TWD": "NT$", "USD": "$", "VND": "₫", "XAF": "FCFA", "XCD": "EC$", "XCG": "Cg.", "XOF": "F\u202fCFA",
	"XPF": "CFPF",
}

// Money writes an amount as the reports show it, in Swiss German: "CHF 1'234.50"
// with a no-break space, "CHF-1'234.50" when negative.
func Money(value int64, currency string) string {
	code := strings.ToUpper(currency)
	symbol, ok := symbols[code]
	if !ok {
		symbol = code
	}
	number, negative := strings.CutPrefix(money.Decimal(value, money.Exponent(code)), "-")
	whole, fraction, decimals := strings.Cut(number, ".")
	number = money.Group(whole, "'")
	if decimals {
		number += "." + fraction
	}
	if negative {
		return symbol + "-" + number
	}
	return symbol + "\u00a0" + number
}

// details joins what there is to say about an account.
func details(parts ...*string) string {
	var out []string
	for _, p := range parts {
		if p != nil && *p != "" {
			out = append(out, *p)
		}
	}
	return strings.Join(out, "  ·  ")
}

func header(text string) cell { return one(para{text: text, face: bold, size: 9, color: muted}) }

func headerRight(text string) cell {
	c := header(text)
	c.right = true
	return c
}

// listing is a table with a header, in the smaller size of the long lists.
func listing(widths []float64, rows ...[]cell) table {
	return table{widths: widths, rows: rows, header: true, size: 9}
}
