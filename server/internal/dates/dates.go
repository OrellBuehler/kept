// Package dates does calendar arithmetic on YYYY-MM-DD and YYYY-MM strings.
package dates

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/errs"
)

const (
	Day   = "day"
	Week  = "week"
	Month = "month"
)

func number(s string) int { n, _ := strconv.Atoi(s); return n }

// Parse reads a date; days past the end of a month roll over.
func Parse(date string) time.Time {
	p := strings.SplitN(date, "-", 3)
	for len(p) < 3 {
		p = append(p, "1")
	}
	return time.Date(number(p[0]), time.Month(number(p[1])), number(p[2]), 0, 0, 0, 0, time.UTC)
}

func Format(t time.Time) string { return t.Format(time.DateOnly) }

func AddDays(date string, days int) string { return Format(Parse(date).AddDate(0, 0, days)) }

// AddMonths is the same day of the month `months` earlier or later, clamped to the month's last day.
func AddMonths(date string, months int) string {
	t := Parse(date)
	first := time.Date(t.Year(), t.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return Format(first.AddDate(0, 0, min(t.Day(), last)-1))
}

// Between is the number of days from one date to another.
func Between(from, to string) int {
	return int(math.Round(Parse(to).Sub(Parse(from)).Hours() / 24))
}

// MonthBounds is the first and last day of a YYYY-MM month.
func MonthBounds(month string) (first, last string) {
	first = month + "-01"
	return first, Format(Parse(first).AddDate(0, 1, -1))
}

func PreviousMonth(month string) string { return AddMonths(month+"-01", -1)[:7] }

// AddMonth is a YYYY-MM month n months later.
func AddMonth(month string, n int) string { return AddMonths(month+"-01", n)[:7] }

const MaxSeriesPoints = 3700

// Series is the dates of a chart: every day in [from, to], or the last day of
// each month from the month of `from` up to `to` (the final point is `to`).
func Series(from, to, step string) ([]string, error) {
	out := []string{}
	if from > to {
		return out, nil
	}
	if step == Day {
		end := Parse(to)
		for d := Parse(from); !d.After(end) && len(out) <= MaxSeriesPoints; d = d.AddDate(0, 0, 1) {
			out = append(out, Format(d))
		}
	} else {
		start := Parse(from)
		for m := 1; len(out) <= MaxSeriesPoints; m++ {
			end := Format(time.Date(start.Year(), start.Month()+time.Month(m), 0, 0, 0, 0, 0, time.UTC))
			if end >= to {
				out = append(out, to)
				break
			}
			out = append(out, end)
		}
	}
	if len(out) > MaxSeriesPoints {
		return nil, errs.New(errs.Invalid, "The requested range has too many points.")
	}
	return out, nil
}

// Steps is Series with weeks too: weekly points count back from `to`, so the last one is always `to`.
func Steps(from, to, step string) ([]string, error) {
	if step != Week {
		return Series(from, to, step)
	}
	out := []string{}
	for d := to; d >= from; d = AddDays(d, -7) {
		out = append(out, d)
	}
	slices.Reverse(out)
	return out, nil
}
