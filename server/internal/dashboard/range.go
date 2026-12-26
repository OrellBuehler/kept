package dashboard

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
)

// Ranges are the spans the dashboard can chart.
var Ranges = []string{"3m", "6m", "12m", "all"}

// ParseRange is the range a query names, "12m" for anything else.
func ParseRange(value string) string {
	if slices.Contains(Ranges, value) {
		return value
	}
	return "12m"
}

// MaxAllYears bounds "all", whatever dates the data holds.
const MaxAllYears = 50

type Window struct {
	From string `json:"from"`
	To   string `json:"to"`
	Step string `json:"step"`
}

// RangeWindow is the span of a range: 3m and 6m use weekly points, 12m and all
// monthly ones. earliest ("" without data) is only used by "all".
func RangeWindow(rng, today, earliest string) Window {
	if rng == "all" {
		start := earliest
		if limit := dates.AddMonths(today, -MaxAllYears*12); start != "" && start < limit {
			start = limit
		}
		if start == "" || start >= today {
			start = today
		}
		return Window{start, today, dates.Month}
	}
	switch rng {
	case "3m":
		return Window{dates.AddMonths(today, -3), today, dates.Week}
	case "6m":
		return Window{dates.AddMonths(today, -6), today, dates.Week}
	}
	return Window{dates.AddMonths(today, -12), today, dates.Month}
}
