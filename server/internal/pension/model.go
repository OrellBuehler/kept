// Package pension estimates the old-age pension to expect in Switzerland from
// the pension certificates, AHV and pillar 3a. The rules and their sources are
// in docs/pension.md. An estimate: amounts are CHF minor units, computed as
// decimals and rounded once at the end.
package pension

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	Currency     = "CHF"
	ReferenceAge = 65
	// EarliestAge is the age from which a fund may let people retire.
	EarliestAge = 58
	// Pillar3aAge: pillar 3a is paid out at most five years before the reference age.
	Pillar3aAge = ReferenceAge - 5
	// SpreadToAge: one-off amounts are spread evenly up to this age.
	SpreadToAge = 90
	// DefaultInterestBps is offered when the certificate does not name the interest it projects with.
	DefaultInterestBps = 125
	rangeBps           = 100
	// Certificates round the projection, some to whole hundreds.
	rounding = 10_000
	// Benefits from a buy-in cannot be taken as a lump sum for this long.
	buyInBlockMonths      = 36
	FullContributionYears = 44
)

// The minimum AHV pension per month at full contribution years, by year; the
// maximum is twice that.
var ahvMinimum = map[int]int64{2025: 126_000, 2026: 126_000, 2027: 128_000}

type EarlyRetirement struct {
	Age           int    `db:"age" json:"age"`
	Capital       int64  `db:"capital" json:"capital"`
	YearlyPension *int64 `db:"yearly_pension" json:"yearlyPension"`
}

type Certificate struct {
	AsOf    string `json:"asOf"`
	Savings int64  `json:"savings"`
	// Projected savings at 65 including interest, as the certificate projects them.
	Projected int64 `json:"projected"`
	// InterestBps is the interest the certificate projects with.
	InterestBps int64 `json:"interestBps"`
	// YearlyPension is nil for a plan that pays capital only.
	YearlyPension *int64            `json:"yearlyPension"`
	Early         []EarlyRetirement `json:"early"`
}

// The problems of a certificate.
const (
	// AfterRetirement: the certificate is from after the 65th birthday.
	AfterRetirement = "after_retirement"
	// ProjectedTooLow: today's savings with interest alone are more than the projection.
	ProjectedTooLow = "projected_too_low"
	// EarlyTooHigh: an early value is above the one of a later age.
	EarlyTooHigh = "early_too_high"
)

// number reads the parts of a YYYY-MM or YYYY-MM-DD text.
func number(text string, part int) int {
	p := strings.Split(text, "-")
	if part >= len(p) {
		return 0
	}
	n, _ := strconv.Atoi(p[part])
	return n
}

// Months since year 0.
func monthOf(year, month int) int { return year*12 + month - 1 }

func birthIndex(birthMonth string) int { return monthOf(number(birthMonth, 0), number(birthMonth, 1)) }

// The month boundary nearest to a date: 31 December counts as 1 January.
func dateIndex(date string) int {
	i := monthOf(number(date, 0), number(date, 1))
	if number(date, 2) > 15 {
		i++
	}
	return i
}

// Pensions start on the first of the month after the birthday.
func startAt(birth, age int) int { return birth + age*12 + 1 }

func monthText(index int) string { return fmt.Sprintf("%d-%02d", index/12, index%12+1) }

// Yearly savings credits by age, in percent of the insured salary (BVG art. 16).
func creditWeight(age int) float64 {
	switch {
	case age < 25:
		return 0
	case age < 35:
		return 7
	case age < 45:
		return 10
	case age < 55:
		return 15
	}
	return 18
}

// grow takes savings from month boundary to month boundary: interest on the
// balance at the start of each calendar year, the year's credits without
// interest, both pro rata for a part of a year. credit is per point of weight.
// The float64 conversions keep the products from being fused with the sums.
func grow(savings, credit, rate float64, birth, from, to int) float64 {
	birthYear := birth / 12
	balance, at := savings, from
	for at < to {
		year := at / 12
		end := min(to, (year+1)*12)
		part := float64(end-at) / 12
		balance = float64(balance*(1+float64(rate*part))) + float64(float64(credit*creditWeight(year-birthYear))*part)
		at = end
	}
	return balance
}

// What the projection holds beyond today's savings with interest.
func impliedCredits(c Certificate, birth int) float64 {
	return float64(c.Projected) - grow(float64(c.Savings), 0, float64(c.InterestBps)/10_000, birth, dateIndex(c.AsOf), startAt(birth, ReferenceAge))
}

// The credit per point of weight that takes the savings to the projection.
func creditPerPoint(c Certificate, birth int) float64 {
	onePoint := grow(0, 1, float64(c.InterestBps)/10_000, birth, dateIndex(c.AsOf), startAt(birth, ReferenceAge))
	if onePoint > 0 {
		return impliedCredits(c, birth) / onePoint
	}
	return 0
}

// The certificate's values by age, the early ones first.
func pointsOf(c Certificate) []EarlyRetirement {
	pays := c.YearlyPension != nil
	out := []EarlyRetirement{}
	for _, e := range c.Early {
		if (e.YearlyPension != nil) == pays {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b EarlyRetirement) int { return cmp.Compare(a.Age, b.Age) })
	return append(out, EarlyRetirement{ReferenceAge, c.Projected, c.YearlyPension})
}

func orZero(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// CertificateProblem is what does not fit about the numbers, or nil.
func CertificateProblem(c Certificate, birthMonth string) *string {
	problem := func(p string) *string { return &p }
	birth := birthIndex(birthMonth)
	if dateIndex(c.AsOf) >= startAt(birth, ReferenceAge) {
		return problem(AfterRetirement)
	}
	if impliedCredits(c, birth) < -rounding {
		return problem(ProjectedTooLow)
	}
	points := pointsOf(c)
	for i := 1; i < len(points); i++ {
		if points[i-1].Capital > points[i].Capital || orZero(points[i-1].YearlyPension) > orZero(points[i].YearlyPension) {
			return problem(EarlyTooHigh)
		}
	}
	return nil
}

// EarlierAgeAhead reports whether the pension could still start before 65.
func EarlierAgeAhead(birthMonth, today string) bool {
	return startAt(birthIndex(birthMonth), ReferenceAge-1) > dateIndex(today)
}

// RetirementAges are the ages still ahead that all of the certificates give values for.
func RetirementAges(certificates []Certificate, birthMonth, today string) []int {
	first := ReferenceAge
	if len(certificates) > 0 {
		first = EarliestAge
		for _, c := range certificates {
			first = max(first, pointsOf(c)[0].Age)
		}
	}
	birth := birthIndex(birthMonth)
	out := []int{}
	for age := first; age <= ReferenceAge; age++ {
		if startAt(birth, age) > dateIndex(today) {
			out = append(out, age)
		}
	}
	return out
}

// certifiedAt is the capital and conversion rate the certificate gives at an
// age, straight between its values.
func certifiedAt(c Certificate, age int) (capital float64, conversion *float64) {
	points := pointsOf(c)
	rate := func(p EarlyRetirement) *float64 {
		if p.YearlyPension == nil || p.Capital == 0 {
			return nil
		}
		r := float64(*p.YearlyPension) / float64(p.Capital)
		return &r
	}
	upper := points[len(points)-1]
	for _, p := range points {
		if p.Age >= age {
			upper = p
			break
		}
	}
	lower := upper
	for _, p := range slices.Backward(points) {
		if p.Age <= age {
			lower = p
			break
		}
	}
	share := 0.0
	if upper.Age != lower.Age {
		share = float64(age-lower.Age) / float64(upper.Age-lower.Age)
	}
	between := func(a, b float64) float64 { return a + float64((b-a)*share) }
	low, high := rate(lower), rate(upper)
	if low != nil && high != nil {
		r := between(*low, *high)
		conversion = &r
	}
	return between(float64(lower.Capital), float64(upper.Capital)), conversion
}

// Fund is a certificate as the projection takes it.
type Fund struct {
	AccountID string `json:"accountId"`
	Certificate
	HomeWithdrawal *int64 `json:"homeWithdrawal"`
	// BuyIn is a one-off buy-in paid today.
	BuyIn int64 `json:"buyIn"`
}

type Pillar3a struct {
	Value  int64 `json:"value"`
	Yearly int64 `json:"yearly"`
}

type Input struct {
	// BirthMonth is YYYY-MM, Today YYYY-MM-DD.
	BirthMonth    string `json:"birthMonth"`
	Today         string `json:"today"`
	RetirementAge int    `json:"retirementAge"`
	Funds         []Fund `json:"funds"`
	// LumpSumBps is the share of the pension fund taken as a lump sum.
	LumpSumBps int64 `json:"lumpSumBps"`
	// AhvMonthly is the AHV pension per month at 65, without the 13th; 0 for none.
	AhvMonthly int64    `json:"ahvMonthly"`
	Pillar3a   Pillar3a `json:"pillar3a"`
}

// Parts is where a month's money comes from.
type Parts struct {
	// Ahv includes the 13th pension, spread over the year.
	Ahv         int64 `json:"ahv"`
	PensionFund int64 `json:"pensionFund"`
	// LumpSum is the lump sum of the pension fund, spread to 90.
	LumpSum int64 `json:"lumpSum"`
	// Pillar3a is spread to 90.
	Pillar3a int64 `json:"pillar3a"`
	Total    int64 `json:"total"`
}

type Phase struct {
	FromAge int    `json:"fromAge"`
	From    string `json:"from"`
	Parts
	// Low and High are the total with the pension fund's interest one point lower and higher.
	Low  int64 `json:"low"`
	High int64 `json:"high"`
}

type Projection struct {
	// From is the month the pensions start.
	From string `json:"from"`
	// Phases is one entry, or one more for each income that starts later.
	Phases []Phase `json:"phases"`
	// Capital is the savings in the pension fund at retirement, buy-in included.
	Capital int64 `json:"capital"`
	// LumpSum is paid out once at retirement.
	LumpSum         int64 `json:"lumpSum"`
	Pillar3aCapital int64 `json:"pillar3aCapital"`
	// ConversionBps is the yearly pension per savings; nil for plans that pay capital only.
	ConversionBps *int64 `json:"conversionBps"`
	// BuyInBlocksLumpSum: a buy-in now and a lump sum within three years do not go together.
	BuyInBlocksLumpSum bool `json:"buyInBlocksLumpSum"`
}

type fundTotals struct{ capital, convertible, fullPension, pension, lumpSum float64 }

func rounded(v float64) int64 { return int64(js.Round(v)) }

// ProjectPension is nil when there is nothing to plan ahead: the retirement age
// is reached.
func ProjectPension(in Input) *Projection {
	birth, now := birthIndex(in.BirthMonth), dateIndex(in.Today)
	start := startAt(birth, in.RetirementAge)
	if start <= now {
		return nil
	}
	share := float64(in.LumpSumBps) / 10_000
	spreadMonths := func(from int) float64 { return float64(startAt(birth, SpreadToAge) - from) }

	fundsAt := func(shiftBps int64) (t fundTotals) {
		for _, fund := range in.Funds {
			from := dateIndex(fund.AsOf)
			credit := creditPerPoint(fund.Certificate, birth)
			rateBps := max(0, fund.InterestBps+shiftBps)
			at := func(bps int64) float64 {
				return grow(float64(fund.Savings), credit, float64(bps)/10_000, birth, from, start)
			}
			capital, conversion := certifiedAt(fund.Certificate, in.RetirementAge)
			projected := at(fund.InterestBps)
			savings := capital
			if projected > 0 {
				savings = float64(capital*at(rateBps)) / projected
			}
			savings += grow(float64(fund.BuyIn), 0, float64(rateBps)/10_000, birth, now, start)
			t.capital += savings
			if conversion != nil {
				t.convertible += savings
				t.fullPension += float64(savings * *conversion)
			}
		}
		t.pension = t.fullPension * (1 - share)
		t.lumpSum = t.capital - float64(t.convertible*(1-share))
		return t
	}
	funds, lower, higher := fundsAt(0), fundsAt(-rangeBps), fundsAt(rangeBps)

	ahvStart := startAt(birth, ReferenceAge)
	pillar3aStart := max(start, startAt(birth, Pillar3aAge))
	pillar3aCapital := float64(in.Pillar3a.Value) + float64(float64(in.Pillar3a.Yearly)*float64(start-now))/12

	partsFrom := func(month int, f fundTotals) (p Parts) {
		if month >= ahvStart {
			p.Ahv = rounded(float64(in.AhvMonthly*13) / 12)
		}
		p.PensionFund = rounded(f.pension / 12)
		p.LumpSum = rounded(f.lumpSum / spreadMonths(start))
		if month >= pillar3aStart {
			p.Pillar3a = rounded(pillar3aCapital / spreadMonths(pillar3aStart))
		}
		p.Total = p.Ahv + p.PensionFund + p.LumpSum + p.Pillar3a
		return p
	}

	starts := []int{start}
	if pillar3aCapital > 0 {
		starts = append(starts, pillar3aStart)
	}
	if in.AhvMonthly > 0 {
		starts = append(starts, ahvStart)
	}
	slices.Sort(starts)
	out := &Projection{
		From: monthText(start), Phases: []Phase{}, Capital: rounded(funds.capital), LumpSum: rounded(funds.lumpSum),
		Pillar3aCapital: rounded(pillar3aCapital),
		BuyInBlocksLumpSum: funds.lumpSum > 0 && slices.ContainsFunc(in.Funds, func(f Fund) bool { return f.BuyIn > 0 }) &&
			start-now < buyInBlockMonths,
	}
	for _, month := range slices.Compact(starts) {
		out.Phases = append(out.Phases, Phase{(month - 1 - birth) / 12, monthText(month), partsFrom(month, funds),
			partsFrom(month, lower).Total, partsFrom(month, higher).Total})
	}
	if funds.convertible > 0 {
		bps := rounded(funds.fullPension / funds.convertible * 10_000)
		out.ConversionBps = &bps
	}
	return out
}

type AhvYearValue struct {
	Minimum int64 `json:"minimum"`
	// Unconfirmed: the year is not in the table; the nearest known year is used instead.
	Unconfirmed bool `json:"unconfirmed"`
}

func AhvYear(year int) AhvYearValue {
	if known, ok := ahvMinimum[year]; ok {
		return AhvYearValue{known, false}
	}
	first, last := math.MaxInt, math.MinInt
	for y := range ahvMinimum {
		first, last = min(first, y), max(last, y)
	}
	return AhvYearValue{ahvMinimum[min(max(year, first), last)], true}
}

// EstimateAhvMonthly is a rough AHV pension per month from the average yearly
// income (scale 44, AHVG art. 34), without income splitting, child-raising
// credits and revaluation.
func EstimateAhvMonthly(averageIncome int64, missingYears, year int) int64 {
	m := float64(AhvYear(year).Minimum) / 100
	thirteen, eight, over := 13.0, 8.0, 600.0
	income := float64(averageIncome) / 100
	step := float64(1.2 * m)
	base := float64(12 * m)
	steps := math.Ceil(math.Max(0, income-base)/step - 1e-9)
	relevant := math.Min(float64(72*m), base+float64(step*steps))
	var full float64
	if relevant <= float64(36*m) {
		full = js.Round(float64(0.74*m) + float64((thirteen/over)*relevant))
	} else {
		full = js.Round(float64(1.04*m) + float64((eight/over)*relevant))
	}
	years := max(0, FullContributionYears-missingYears)
	return rounded(float64(full*float64(years))/FullContributionYears) * 100
}
