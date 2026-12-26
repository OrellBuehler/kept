package pillar3a

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
)

// The pillar 3a rules (BVV 3), all in CHF minor units:
//
//   - The yearly limit is per person across all 3a accounts: the small deduction
//     (with a pension fund) is 8% of the BVG upper limit, the large one (no
//     pension fund) is 20% of net earned income, capped at 40% of it.
//   - A contribution counts for the year it is credited.
//   - Buy-ins (since 2026) close gaps of years from 2025 on, at most ten years
//     back, each gap year only once. All buy-ins made in one calendar year
//     together may not exceed the small deduction of that year, the ordinary
//     contribution of that year must be paid in full, and no buy-in is possible
//     once an age benefit has been drawn.

const (
	Currency          = "CHF"
	FirstBuyInGapYear = 2025
	MaxBuyInYearsBack = 10
	// A payment booked after this day of December may be credited in January.
	LateDecemberDay = 20
)

var (
	Deductions        = []string{"small", "large", "none"}
	ContributionKinds = []string{"ordinary", "buy_in"}
	CloseReasons      = []string{"age", "wef", "self_employment", "emigration", "transfer", "disability", "death", "other"}
)

type Limits struct {
	BvgUpperLimit int64 `json:"bvgUpperLimit"`
	Small         int64 `json:"small"`
	LargeCap      int64 `json:"largeCap"`
}

var limits = map[int]Limits{
	2024: {8_820_000, 705_600, 3_528_000},
	2025: {9_072_000, 725_800, 3_628_800},
	2026: {9_072_000, 725_800, 3_628_800},
	2027: {9_216_000, 737_300, 3_686_400},
}

type YearLimits struct {
	Year int `json:"year"`
	Limits
	// Unconfirmed: the year is not in the table, the nearest known one is used.
	Unconfirmed bool `json:"unconfirmed"`
}

func LimitFor(year int) YearLimits {
	if l, ok := limits[year]; ok {
		return YearLimits{year, l, false}
	}
	known := slices.Sorted(maps.Keys(limits))
	nearest := known[0]
	if year > known[len(known)-1] {
		nearest = known[len(known)-1]
	}
	return YearLimits{year, limits[nearest], true}
}

type YearSetting struct {
	Year         int    `db:"year" json:"year"`
	Deduction    string `db:"deduction" json:"deduction"`
	EarnedIncome *int64 `db:"earned_income" json:"earnedIncome"`
}

type ResolvedSetting struct {
	Deduction    string `json:"deduction"`
	EarnedIncome *int64 `json:"earnedIncome"`
	// Inherited: taken from an earlier year, this one has none of its own.
	Inherited bool `json:"inherited"`
}

// SettingFor is the setting of a year, else the latest earlier year's, else the small deduction.
func SettingFor(year int, settings []YearSetting) ResolvedSetting {
	var best *YearSetting
	for _, s := range settings {
		if s.Year == year {
			return ResolvedSetting{s.Deduction, s.EarnedIncome, false}
		}
		if s.Year < year && (best == nil || s.Year > best.Year) {
			best = &s
		}
	}
	if best == nil {
		return ResolvedSetting{Deduction: "small", Inherited: true}
	}
	return ResolvedSetting{best.Deduction, best.EarnedIncome, true}
}

type YearLimit struct {
	Limit int64 `json:"limit"`
	// Unconfirmed: an estimate, for a year not in the table or a large deduction without income.
	Unconfirmed bool `json:"unconfirmed"`
}

// LimitOf is the yearly limit for a setting.
func LimitOf(year int, setting ResolvedSetting) YearLimit {
	l := LimitFor(year)
	switch setting.Deduction {
	case "none":
		return YearLimit{}
	case "small":
		return YearLimit{l.Small, l.Unconfirmed}
	}
	if setting.EarnedIncome == nil {
		return YearLimit{l.LargeCap, true}
	}
	fifth := int64(js.Round(float64(max(0, *setting.EarnedIncome)) / 5))
	return YearLimit{min(fifth, l.LargeCap), l.Unconfirmed}
}

type ContributionFact struct {
	// Year is the tax year, that of the credit date.
	Year   int    `json:"year"`
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
}

type BuyInYearFact struct {
	Year int `json:"year"`
	// BuyInID is the contribution that closes the year.
	BuyInID string `json:"buyInId"`
}

type GapYear struct {
	Year        int     `json:"year"`
	Limit       int64   `json:"limit"`
	Unconfirmed bool    `json:"unconfirmed"`
	Ordinary    int64   `json:"ordinary"`
	Gap         int64   `json:"gap"`
	ClosedBy    *string `json:"closedBy"`
}

type GapsInput struct {
	BuyInYears    []BuyInYearFact    `json:"buyInYears"`
	Contributions []ContributionFact `json:"contributions"`
	Settings      []YearSetting      `json:"settings"`
	Today         string             `json:"today"`
}

func sumOf(list []ContributionFact, year int, kind string) (sum int64) {
	for _, c := range list {
		if c.Year == year && c.Kind == kind {
			sum += c.Amount
		}
	}
	return sum
}

// GapsFor has one entry per year from 2025 up to the year before today.
func GapsFor(in GapsInput) []GapYear {
	lastYear := TaxYearOf(in.Today) - 1
	closed := map[int]string{}
	for _, b := range in.BuyInYears {
		closed[b.Year] = b.BuyInID
	}
	out := []GapYear{}
	for year := FirstBuyInGapYear; year <= lastYear; year++ {
		l := LimitOf(year, SettingFor(year, in.Settings))
		g := GapYear{Year: year, Limit: l.Limit, Unconfirmed: l.Unconfirmed, Ordinary: sumOf(in.Contributions, year, "ordinary")}
		g.Gap = max(0, g.Limit-g.Ordinary)
		if id, ok := closed[year]; ok {
			g.ClosedBy = &id
		}
		out = append(out, g)
	}
	return out
}

type BuyInCheck struct {
	Errors []string `json:"errors"`
	// Codes has one stable code per error, free of amounts, to compare checks over time.
	Codes    []string `json:"codes"`
	Warnings []string `json:"warnings"`
}

type BuyInInput struct {
	Year              int       `json:"year"`
	Amount            int64     `json:"amount"`
	GapYears          []int     `json:"gapYears"`
	Gaps              []GapYear `json:"gaps"`
	AgeBenefitDrawn   bool      `json:"ageBenefitDrawn"`
	OrdinaryPaid      int64     `json:"ordinaryPaid"`
	OrdinaryLimit     int64     `json:"ordinaryLimit"`
	Today             string    `json:"today"`
	OtherBuyInsInYear int64     `json:"otherBuyInsInYear"`
	// ContributionID is the buy-in being edited: its own gap years do not count as closed.
	ContributionID *string `json:"contributionId"`
}

func unique(list []int) []int {
	out := []int{}
	for _, v := range list {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func chf(v int64) string { return money.Format(v, Currency) }

// ValidateBuyIn checks a buy-in. Gaps come from GapsFor. A short ordinary
// contribution is an error once the buy-in year is over, a warning while it runs.
func ValidateBuyIn(in BuyInInput) BuyInCheck {
	out := BuyInCheck{Errors: []string{}, Codes: []string{}, Warnings: []string{}}
	fail := func(code, message string) {
		out.Codes = append(out.Codes, code)
		out.Errors = append(out.Errors, message)
	}
	year := in.Year
	if in.AgeBenefitDrawn {
		fail("age", "A buy-in is not possible once an age benefit has been drawn.")
	}
	if in.Amount <= 0 {
		fail("amount", "The buy-in amount must be positive.")
	}
	if len(in.GapYears) == 0 {
		fail("noYears", "Choose the gap years this buy-in closes.")
	}
	years := unique(in.GapYears)
	if len(years) != len(in.GapYears) {
		fail("duplicate", "Each gap year can only be chosen once.")
	}
	var gapSum int64
	for _, gy := range years {
		y := strconv.Itoa(gy)
		if gy < FirstBuyInGapYear {
			fail("before:"+y, fmt.Sprintf("%d cannot be bought in: only gaps from %d on qualify.", gy, FirstBuyInGapYear))
			continue
		}
		if gy >= year {
			fail("notBefore:"+y, fmt.Sprintf("%d is not before the buy-in year %d.", gy, year))
			continue
		}
		if gy < year-MaxBuyInYearsBack {
			fail("tooOld:"+y, fmt.Sprintf("%d is more than %d years before the buy-in year.", gy, MaxBuyInYearsBack))
			continue
		}
		i := slices.IndexFunc(in.Gaps, func(g GapYear) bool { return g.Year == gy })
		if i < 0 {
			fail("unavailable:"+y, y+" is not available for a buy-in.")
			continue
		}
		gap := in.Gaps[i]
		if gap.ClosedBy != nil && (in.ContributionID == nil || *gap.ClosedBy != *in.ContributionID) {
			fail("closed:"+y, y+" has already been closed by a buy-in.")
			continue
		}
		if gap.Gap <= 0 {
			fail("noGap:"+y, y+" has no gap to close.")
			continue
		}
		gapSum += gap.Gap
	}
	small, others := LimitFor(year).Small, in.OtherBuyInsInYear
	if in.Amount+others > small {
		fail("cap", fmt.Sprintf("All buy-ins made in %d together can be at most the small deduction of %d (%s); %s is already used.", year, year, chf(small), chf(others)))
	}
	if len(out.Errors) == 0 && in.Amount > gapSum {
		fail("exceedsGaps", fmt.Sprintf("The buy-in exceeds the chosen gaps (%s).", chf(gapSum)))
	}
	if in.OrdinaryPaid < in.OrdinaryLimit {
		if year < TaxYearOf(in.Today) {
			fail("ordinaryShort", fmt.Sprintf("The ordinary contribution of %d was not paid in full; it is required for a buy-in made in %d.", year, year))
		} else {
			out.Warnings = append(out.Warnings, fmt.Sprintf("The ordinary contribution of %d is not fully paid yet. It must be paid in full for the buy-in to count.", year))
		}
	}
	if len(out.Errors) == 0 && in.Amount < gapSum {
		sorted := slices.Sorted(slices.Values(years))
		names := make([]string, len(sorted))
		for i, y := range sorted {
			names[i] = strconv.Itoa(y)
		}
		list := names[len(names)-1]
		if len(names) > 1 {
			list = strings.Join(names[:len(names)-1], ", ") + " and " + list
		}
		each, its := "each ", "their gaps"
		if len(years) == 1 {
			each, its = "", "its gap"
		}
		out.Warnings = append(out.Warnings, fmt.Sprintf("%s can %sbe bought in only once: the %s of %s that this buy-in leaves open cannot be paid later.", list, each, chf(gapSum-in.Amount), its))
	}
	return out
}

var december = regexp.MustCompile(`^\d{4}-12-(\d{2})$`)

// LateDecemberWarning is nil unless the payment was booked after 20 December.
func LateDecemberWarning(date string) *string {
	m := december.FindStringSubmatch(date)
	if m == nil {
		return nil
	}
	if day, _ := strconv.Atoi(m[1]); day <= LateDecemberDay {
		return nil
	}
	s := "Booked after 20 December: the provider may credit it in January, which changes the tax year."
	return &s
}

// TaxYearOf a contribution is the year of its effective (credit) date.
func TaxYearOf(date string) int {
	y, _ := strconv.Atoi(date[:min(4, len(date))])
	return y
}

type ValueFigures struct {
	Amount  int64  `json:"amount"`
	Gain    *int64 `json:"gain"`
	GainBps *int64 `json:"gainBps"`
}

// ReturnBps is the total return of a value in hundredths of a percent: the
// provider's own figure when entered, else the gain over the capital it grew
// from. Nil without a gain, or when that capital is not positive.
func ReturnBps(v ValueFigures) *int64 {
	if v.GainBps != nil {
		return v.GainBps
	}
	if v.Gain == nil || v.Amount-*v.Gain <= 0 {
		return nil
	}
	r := int64(js.Round(float64(*v.Gain) * 10_000 / float64(v.Amount-*v.Gain)))
	return &r
}

// FormatReturn writes hundredths of a percent as a signed percentage: 425 is "+4.25%".
func FormatReturn(bps int64) string {
	sign := ""
	if bps > 0 {
		sign = "+"
	} else if bps < 0 {
		sign = "-"
	}
	abs := int64(math.Abs(float64(bps)))
	return fmt.Sprintf("%s%s.%02d%%", sign, money.Group(strconv.FormatInt(abs/100, 10), ","), abs%100)
}
