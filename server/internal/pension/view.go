package pension

import (
	"cmp"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
)

// Monthly figures are shown to 10 francs.
const shownStep = 1_000

func RoundToTen(value float64) int64 { return int64(js.Round(value/shownStep)) * shownStep }

type Part struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Color  string `json:"color"`
	Amount int64  `json:"amount"`
}

var sources = []struct {
	Part
	of func(Parts) int64
}{
	{Part{Key: "ahv", Label: "AHV", Color: "bg-chart-2"}, func(p Parts) int64 { return p.Ahv }},
	{Part{Key: "pensionFund", Label: "Pension fund", Color: "bg-chart-1"}, func(p Parts) int64 { return p.PensionFund }},
	{Part{Key: "lumpSum", Label: "Lump sum", Color: "bg-chart-4"}, func(p Parts) int64 { return p.LumpSum }},
	{Part{Key: "pillar3a", Label: "Pillar 3a", Color: "bg-chart-3"}, func(p Parts) int64 { return p.Pillar3a }},
}

// PartsOf rounds the parts of a month so that they add up to the rounded total;
// those that round to nothing are left out.
func PartsOf(phase Phase) []Part {
	type share struct {
		part        Part
		steps, rest int64
	}
	shares := make([]*share, len(sources))
	left := RoundToTen(float64(phase.Total)) / shownStep
	for i, s := range sources {
		amount := s.of(phase.Parts)
		steps := amount / shownStep
		if amount%shownStep < 0 {
			steps--
		}
		shares[i] = &share{s.Part, steps, amount % shownStep}
		left -= steps
	}
	byRest := slices.Clone(shares)
	slices.SortStableFunc(byRest, func(a, b *share) int { return cmp.Compare(b.rest, a.rest) })
	for _, s := range byRest {
		if left <= 0 {
			break
		}
		left--
		s.steps++
	}
	out := []Part{}
	for _, s := range shares {
		if s.steps > 0 {
			s.part.Amount = s.steps * shownStep
			out = append(out, s.part)
		}
	}
	return out
}

type Range struct {
	Low  int64 `json:"low"`
	High int64 `json:"high"`
}

// RangeOf is nil when the lower and the higher interest lead to the same rounded figure.
func RangeOf(phase Phase) *Range {
	r := Range{RoundToTen(float64(phase.Low)), RoundToTen(float64(phase.High))}
	if r.Low == r.High {
		return nil
	}
	return &r
}

type Segment struct {
	Part
	Width float64 `json:"width"`
}

type Bar struct {
	Segments []Segment `json:"segments"`
	Marker   *float64  `json:"marker"`
}

// BarOf is the stacked bar in percent of the larger of income and spending, so
// that spending above the income leaves a part of the bar empty.
func BarOf(parts []Part, spending *int64) Bar {
	income := int64(0)
	for _, p := range parts {
		income += p.Amount
	}
	scale := max(income, orZero(spending))
	bar := Bar{Segments: []Segment{}}
	if scale == 0 {
		return bar
	}
	for _, p := range parts {
		bar.Segments = append(bar.Segments, Segment{p, float64(p.Amount) / float64(scale) * 100})
	}
	if spending != nil {
		marker := float64(*spending) / float64(scale) * 100
		bar.Marker = &marker
	}
	return bar
}

type Gap struct {
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
}

// GapOf is how much the monthly spending is above or below the income.
func GapOf(income, spending int64) Gap {
	above := RoundToTen(float64(spending)) - RoundToTen(float64(income))
	switch {
	case above > 0:
		return Gap{"more", above}
	case above < 0:
		return Gap{"less", -above}
	}
	return Gap{"same", 0}
}

// Picked is what the user has changed under "What if"; the rest follows the page.
type Picked struct {
	Age     *int    `json:"age"`
	LumpBps *int64  `json:"lumpBps"`
	BuyIn   *string `json:"buyIn"`
}

type Pick struct {
	Age     int    `json:"age"`
	LumpBps int64  `json:"lumpBps"`
	BuyIn   string `json:"buyIn"`
}

var defaultPick = Pick{Age: ReferenceAge}

func ChoiceOf(picked Picked, ages []int, scenario Scenario) Pick {
	out := Pick{Age: scenario.Age, LumpBps: scenario.LumpBps, BuyIn: defaultPick.BuyIn}
	if picked.Age != nil && slices.Contains(ages, *picked.Age) {
		out.Age = *picked.Age
	}
	if picked.LumpBps != nil {
		out.LumpBps = *picked.LumpBps
	}
	if picked.BuyIn != nil {
		out.BuyIn = *picked.BuyIn
	} else if scenario.BuyIn > 0 {
		out.BuyIn = money.Decimal(scenario.BuyIn, 2)
	}
	return out
}

func IsChanged(choice Pick) bool {
	return choice.Age != defaultPick.Age || choice.LumpBps != defaultPick.LumpBps || js.Trim(choice.BuyIn) != defaultPick.BuyIn
}

type BuyIn struct {
	Value  int64   `json:"value"`
	Error  *string `json:"error"`
	Capped bool    `json:"capped"`
}

// ParseBuyIn reads the typed buy-in, never above the certificate's maximum.
func ParseBuyIn(text string, maximum *int64) BuyIn {
	if maximum == nil || js.Trim(text) == "" {
		return BuyIn{}
	}
	problem := func(m string) BuyIn { return BuyIn{Error: &m} }
	value, err := money.Parse(text, 2)
	switch {
	case err != nil:
		return problem("Enter a valid amount, e.g. 5000.")
	case value < 0:
		return problem("The amount must not be negative.")
	case value > *maximum:
		return BuyIn{Value: *maximum, Capped: true}
	}
	return BuyIn{Value: value}
}

// LumpOptions are quarters, and whatever else a link asked for.
func LumpOptions(current int64) []int64 {
	out := []int64{0, 2_500, 5_000, 7_500, 10_000, current}
	slices.Sort(out)
	return slices.Compact(out)
}

// EarlyNote says why no age but 65 can be tried, when the certificates are the
// reason. ahead: an earlier age is still ahead.
func EarlyNote(ages []int, funds []Fund, ahead bool) *string {
	all := !slices.ContainsFunc(funds, func(f Fund) bool { return len(f.Early) == 0 })
	if !ahead || len(ages) != 1 || all {
		return nil
	}
	note := "Ages before 65 appear once every certificate has its early values."
	if len(funds) == 1 {
		note = "Ages before 65 appear once the certificate's early values are entered."
	}
	return &note
}
