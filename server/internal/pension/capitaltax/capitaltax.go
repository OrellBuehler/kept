// Package capitaltax estimates the tax on a capital payout from a Swiss pension
// fund or pillar 3a: the federal tax, and the cantonal and communal tax in the
// main town of the canton, without church tax. The rules, their sources and
// what they are checked against are in docs/pension.md.
package capitaltax

import (
	"math"

	"github.com/OrellBuehler/kept/server/internal/js"
)

// Year is the tax year of the rates.
const Year = 2026

// Tax is in CHF minor units.
type Tax struct {
	Federal int64
	// Cantonal includes the tax of the municipality.
	Cantonal int64
}

func (t Tax) Total() int64 { return t.Federal + t.Cantonal }

// tariff gives the average rate, in percent, of an income in francs.
type tariff interface{ rate(income float64) float64 }

// band is the part of an income up to Limit and the percent it is taxed at.
type band struct{ limit, percent float64 }

// progressive taxes each part of an income at its own percent. From over on,
// where that is set, the whole of it is taxed at whole percent.
type progressive struct {
	bands       []band
	over, whole float64
}

var rest = math.Inf(1)

func (t progressive) rate(income float64) float64 {
	if income <= 0 {
		return 0
	}
	if t.over > 0 && income > t.over {
		return t.whole
	}
	sum, from := 0.0, 0.0
	for _, b := range t.bands {
		if income <= from {
			break
		}
		sum += float64((min(income, b.limit) - from) * b.percent)
		from = b.limit
	}
	return sum / income
}

// upTo is a tariff written as the upper limits of its bands.
func upTo(bands ...band) progressive { return progressive{bands: bands} }

// parts is a tariff written as "for the first" and "for the next".
func parts(widths ...band) progressive {
	from := 0.0
	for i, b := range widths {
		from += b.limit
		widths[i].limit = from
	}
	return progressive{bands: widths}
}

func (t progressive) wholeOver(limit, percent float64) progressive {
	t.over, t.whole = limit, percent
	return t
}

func flat(percent float64) progressive { return upTo(band{rest, percent}) }

// between is a tariff of average rates that rise straight from one income to the next.
type between []band

func (t between) rate(income float64) float64 {
	if income <= t[0].limit {
		return t[0].percent
	}
	for i := 1; i < len(t); i++ {
		if income <= t[i].limit {
			share := (income - t[i-1].limit) / (t[i].limit - t[i-1].limit)
			return t[i-1].percent + float64((t[i].percent-t[i-1].percent)*share)
		}
	}
	return t[len(t)-1].percent
}

// rule is how one authority taxes a payout. Its zero values mean "does not apply".
type rule struct {
	single tariff
	// married is the tariff of its own for married couples.
	married tariff
	// split: the rate of a married couple is that of the payout divided by this.
	split float64
	// yearly: the rate is that of this share of the payout.
	yearly float64
	// share of the tariff's rate that is due.
	share float64
	// highShare is the share of the tariff's tax on the part of the payout above highFrom.
	highShare, highFrom float64
	// least and most bound the rate in percent, before the multiple.
	least, most float64
	// multiple is what the canton and the municipality collect of the simple tax.
	multiple float64
	// mostAfter bounds the rate after the multiple.
	mostAfter float64
	// marriedAllowance is taken off the payout of a married couple.
	marriedAllowance float64
	// marriedDiscount is the percent taken off the tax of a married couple, up to marriedDiscountMost francs.
	marriedDiscount, marriedDiscountMost float64
	// exempt: smaller payouts are free of tax.
	exempt float64
}

func or(v, fallback float64) float64 {
	if v == 0 {
		return fallback
	}
	return v
}

func (r rule) tax(payout float64, married bool) float64 {
	if payout < r.exempt {
		return 0
	}
	t, split := r.single, 1.0
	if married {
		payout -= r.marriedAllowance
		split = or(r.split, 1)
		if r.married != nil {
			t = r.married
		}
	}
	if payout <= 0 {
		return 0
	}
	percent := t.rate(payout*or(r.yearly, 1)/split) * or(r.share, 1)
	if r.highFrom > 0 && payout > r.highFrom {
		low := t.rate(r.highFrom) * r.highFrom
		percent = float64(percent*r.highShare/r.share) - float64((r.highShare-r.share)*low)/payout
	}
	percent = min(max(percent, r.least), or(r.most, rest)) * or(r.multiple, 1)
	tax := payout * min(percent, or(r.mostAfter, rest)) / 100
	if married && r.marriedDiscount > 0 {
		tax -= min(tax*r.marriedDiscount/100, r.marriedDiscountMost)
	}
	return tax
}

// Of is the tax on everything paid out within one calendar year.
func Of(payout int64, canton string, married bool) Tax {
	francs := float64(payout) / 100
	own := 0.0
	for _, r := range cantonal[canton] {
		own += r.tax(francs, married)
	}
	return Tax{Federal: minor(federal.tax(francs, married)), Cantonal: minor(own)}
}

func minor(francs float64) int64 { return int64(js.Round(francs * 100)) }
