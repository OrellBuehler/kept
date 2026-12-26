// Package recurring finds regular payments in the transactions and keeps the
// user's series of them.
package recurring

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	Weekly    = "weekly"
	Monthly   = "monthly"
	Quarterly = "quarterly"
	Yearly    = "yearly"

	Suggested = "suggested"
	Confirmed = "confirmed"
	Dismissed = "dismissed"
)

var (
	Cadences = []string{Weekly, Monthly, Quarterly, Yearly}

	CadenceLabels = map[string]string{Weekly: "Weekly", Monthly: "Monthly", Quarterly: "Quarterly", Yearly: "Yearly"}

	// CadencePerYear is the occurrences per year; also the factor from one payment to its annual cost.
	CadencePerYear = map[string]int64{Weekly: 52, Monthly: 12, Quarterly: 4, Yearly: 1}
)

type DetectInput struct {
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	Description      *string `db:"description" json:"description"`
	Reversal         bool    `db:"reversal" json:"reversal"`
}

type DetectedSeries struct {
	// Key is the payee identity, currency and direction; stable across runs.
	Key              string  `json:"key"`
	Name             string  `json:"name"`
	CounterpartyIBAN *string `json:"counterpartyIban"`
	Cadence          string  `json:"cadence"`
	Currency         string  `json:"currency"`
	// Amount is signed: negative for payments. It is what the series pays now:
	// LastAmount, except for income after a single jumped payment.
	Amount     int64  `json:"amount"`
	FirstDate  string `json:"firstDate"`
	LastDate   string `json:"lastDate"`
	LastAmount int64  `json:"lastAmount"`
	// PreviousAmount is what LastAmount is compared with to report a price change.
	PreviousAmount int64 `json:"previousAmount"`
	Occurrences    int   `json:"occurrences"`
}

type cadenceRule struct {
	// days between occurrences on average.
	days float64
	// tolerance is the allowed deviation of a gap, in days, per cadence step.
	tolerance int
	// minOccurrences before a series is suggested.
	minOccurrences int
}

var rules = map[string]cadenceRule{
	Weekly:    {7, 2, 4},
	Monthly:   {30.44, 5, 3},
	Quarterly: {91.31, 8, 3},
	Yearly:    {365.25, 12, 2},
}

// CadenceTolerance is how many days a payment can be early or late and still be the expected one.
func CadenceTolerance(cadence string) int { return rules[cadence].tolerance }

const (
	// A gap of up to this many cadence steps still fits (maxSteps - 1 skipped payments).
	maxSteps = 3
	// Share of gaps that must match the cadence (a missed payment still matches).
	minFit = 0.75
	// Share of gaps that must be exactly one cadence step.
	minExact = 0.5
	// Amounts within this fraction of each other are the same price.
	amountTolerance = 0.25
	// A payment on the expected date is still the series at up to this factor
	// more or less: an introductory price ending or a larger plan often costs
	// two to two and a half times as much; far beyond that it is more likely
	// something else.
	maxPriceJump = 3
	// A payment and an opposite one of the same size within this many days cancel out.
	refundWindowDays = 45
	// A price change smaller than this fraction of the previous amount is noise.
	priceChangeThreshold = 0.01
)

var (
	nonWord = regexp.MustCompile(`[^a-z0-9]+`)
	digits  = regexp.MustCompile(`^\d+$`)
)

func words(text string) string {
	plain := strings.Map(func(r rune) rune {
		if r >= 0x300 && r <= 0x36f {
			return -1
		}
		return r
	}, norm.NFD.String(text))
	var out []string
	for _, w := range nonWord.Split(strings.Map(unicode.ToLower, plain), -1) {
		if w != "" && !digits.MatchString(w) {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// CounterpartyKey identifies the payee: IBAN, else counterparty name, else the
// description; nil without any.
func CounterpartyKey(t DetectInput) *string {
	var key string
	if v := iban.Normalize(str(t.CounterpartyIBAN)); v != "" {
		key = "iban:" + v
	} else if name := words(str(t.CounterpartyName)); name != "" {
		key = "name:" + name
	} else if description := words(str(t.Description)); description != "" {
		key = "desc:" + description
	} else {
		return nil
	}
	return &key
}

// SeriesKey is the key of the series a payment can belong to; nil without a payee.
func SeriesKey(t DetectInput) *string {
	payee := CounterpartyKey(t)
	if payee == nil {
		return nil
	}
	direction := "in"
	if t.Amount < 0 {
		direction = "out"
	}
	key := *payee + "|" + t.Currency + "|" + direction
	return &key
}

func median(values []int64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return float64(sorted[mid])
	}
	return float64(sorted[mid-1]+sorted[mid]) / 2
}

func abs(v int64) int64 { return max(v, -v) }

// cancelOut drops payments that were cancelled: reversal rows, and refunds that
// match an earlier payment of the same size in the opposite direction.
func cancelOut(rows []*DetectInput) []*DetectInput {
	sorted := slices.Clone(rows)
	slices.SortStableFunc(sorted, func(a, b *DetectInput) int { return strings.Compare(a.BookingDate, b.BookingDate) })
	gone := map[*DetectInput]bool{}
	for i, later := range sorted {
		if gone[later] {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			earlier := sorted[j]
			if dates.Between(earlier.BookingDate, later.BookingDate) > refundWindowDays {
				break
			}
			if !gone[earlier] && earlier.Amount == -later.Amount {
				gone[earlier], gone[later] = true, true
				break
			}
		}
	}
	return slices.DeleteFunc(sorted, func(t *DetectInput) bool { return gone[t] || t.Reversal })
}

// onePerCycle keeps one payment per cycle: of two less than half a cycle apart,
// the one further from the usual amount or the expected date is an extra, such
// as a 13th salary paid on its own.
func onePerCycle(payments []*DetectInput, cadence string) []*DetectInput {
	var out []*DetectInput
	for _, t := range payments {
		if len(out) == 0 || float64(dates.Between(out[len(out)-1].BookingDate, t.BookingDate)) >= rules[cadence].days/2 {
			out = append(out, t)
			continue
		}
		taken := out[len(out)-1]
		before := out[max(0, len(out)-4) : len(out)-1]
		if len(before) == 0 {
			continue
		}
		amounts := make([]int64, len(before))
		for i, b := range before {
			amounts[i] = b.Amount
		}
		usual := median(amounts)
		due := OccurrenceAfter(before[len(before)-1].BookingDate, cadence, 1)
		closer := math.Abs(float64(t.Amount)-usual) - math.Abs(float64(taken.Amount)-usual)
		if closer == 0 {
			closer = math.Abs(float64(dates.Between(due, t.BookingDate))) - math.Abs(float64(dates.Between(due, taken.BookingDate)))
		}
		if closer < 0 {
			out[len(out)-1] = t
		}
	}
	return out
}

func stepsOf(cadence string) int {
	if cadence == Yearly {
		return 1
	}
	return maxSteps
}

// fitCadence: with extras, up to one more payment per three cycles does not
// disturb the rhythm. "" when none fits.
func fitCadence(payments []*DetectInput, extras bool) string {
	best, bestExact := "", 0
	for _, cadence := range Cadences {
		rule := rules[cadence]
		own := payments
		if extras {
			regular := onePerCycle(payments, cadence)
			if (len(payments)-len(regular))*3 <= len(regular) {
				own = regular
			}
		}
		if len(own) < rule.minOccurrences {
			continue
		}
		fits, exact, gaps := 0, 0, len(own)-1
		for i := 1; i < len(own); i++ {
			gap := float64(dates.Between(own[i-1].BookingDate, own[i].BookingDate))
			steps := js.Round(gap / rule.days)
			if steps < 1 || steps > float64(stepsOf(cadence)) {
				continue
			}
			if math.Abs(gap-steps*rule.days) > float64(rule.tolerance)*steps {
				continue
			}
			fits++
			if steps == 1 {
				exact++
			}
		}
		if float64(fits)/float64(gaps) < minFit || float64(exact)/float64(gaps) < minExact {
			continue
		}
		if best == "" || exact > bestExact {
			best, bestExact = cadence, exact
		}
	}
	return best
}

func priced(amount int64, price float64) bool {
	return math.Abs(float64(abs(amount))-price) <= price*amountTolerance
}

func samePrice(a, b *DetectInput) bool { return priced(b.Amount, float64(abs(a.Amount))) }

// settles: whether next is at an established price, the level's or twice in a row.
func settles(level, previous, next *DetectInput) bool {
	return samePrice(level, next) || samePrice(previous, next)
}

// followPriceChanges adds to core, the payments at one price, those that
// continue its rhythm at another one. Walking both ways from the first core
// payment, a slot without a core payment takes a payment dated within the
// cadence's tolerance of it. A changed price is only taken on the very next
// slot after a payment at an established price seen at least twice, and has to
// be paid again before the series goes on from it, so unrelated purchases
// cannot keep it alive.
func followPriceChanges(core, side []*DetectInput, cadence string) []*DetectInput {
	tolerance := rules[cadence].tolerance
	series := map[*DetectInput]bool{}
	for _, t := range core {
		series[t] = true
	}
	walk := func(direction int, ahead []*DetectInput) {
		previous, level := core[0], core[0]
		for previous != nil {
			from := previous
			known := 0
			for t := range series {
				if samePrice(level, t) {
					known++
				}
			}
			previous = nil
			for step := 1; step <= stepsOf(cadence) && previous == nil; step++ {
				due := OccurrenceAfter(from.BookingDate, cadence, direction*step)
				off := func(t *DetectInput) int { return dates.Between(due, t.BookingDate) }
				if len(ahead) > 0 && direction*off(ahead[0]) <= tolerance {
					break
				}
				var candidates []*DetectInput
				for _, t := range side {
					if series[t] || max(off(t), -off(t)) > tolerance {
						continue
					}
					ok := samePrice(level, t)
					if !ok && step == 1 {
						if ok = samePrice(from, t); !ok {
							factor := float64(t.Amount) / float64(level.Amount)
							ok = samePrice(level, from) && known >= 2 && factor <= maxPriceJump && factor >= 1.0/maxPriceJump
						}
					}
					if ok {
						candidates = append(candidates, t)
					}
				}
				slices.SortStableFunc(candidates, func(a, b *DetectInput) int {
					if d := abs(a.Amount-level.Amount) - abs(b.Amount-level.Amount); d != 0 {
						return int(max(-1, min(1, d)))
					}
					return max(off(a), -off(a)) - max(off(b), -off(b))
				})
				if len(candidates) > 0 {
					previous = candidates[0]
				}
			}
			if previous != nil {
				series[previous] = true
			} else if len(ahead) > 0 {
				previous, ahead = ahead[0], ahead[1:]
			}
			if previous != nil && settles(level, from, previous) {
				level = previous
			}
		}
	}
	walk(1, core[1:])
	walk(-1, nil)
	var out []*DetectInput
	for _, t := range side {
		if series[t] {
			out = append(out, t)
		}
	}
	return out
}

type fit struct {
	cadence  string
	payments []*DetectInput
}

// seriesAt is the series made of the payments at about price and those that continue them.
func seriesAt(side []*DetectInput, price float64) *fit {
	var core []*DetectInput
	for _, t := range side {
		if priced(t.Amount, price) {
			core = append(core, t)
		}
	}
	cadence := fitCadence(core, side[0].Amount > 0)
	if cadence == "" {
		return nil
	}
	return &fit{cadence, followPriceChanges(core, side, cadence)}
}

// findSeries looks for the series around the median amount. When a price change
// left no rhythm there, the latest price is tried too, but only counts when the
// series then explains most of the payee's payments.
func findSeries(side []*DetectInput) *fit {
	amounts := make([]int64, len(side))
	for i, t := range side {
		amounts[i] = abs(t.Amount)
	}
	if usual := seriesAt(side, median(amounts)); usual != nil {
		return usual
	}
	latest := seriesAt(side, float64(amounts[len(amounts)-1]))
	if latest != nil && float64(len(latest.payments)) >= float64(len(side))*minFit {
		return latest
	}
	return nil
}

// standing is what a series pays now. For money out that is simply the latest
// payment, compared with the usual price when the one before it was a single
// jump. Income keeps its usual amount after a single jumped one (13th salary,
// bonus, unpaid leave) until a second in a row shows that it is the new level.
func standing(payments []*DetectInput) (latest *DetectInput, amount, previousAmount int64) {
	latest = payments[len(payments)-1]
	level := payments[0]
	before := level
	for i := 1; i < len(payments); i++ {
		if t := payments[i]; settles(level, payments[i-1], t) {
			before, level = level, t
		}
	}
	if latest.Amount < 0 {
		previousAmount = payments[len(payments)-2].Amount
		if level == latest && samePrice(before, latest) {
			previousAmount = before.Amount
		}
		return latest, latest.Amount, previousAmount
	}
	previousAmount = latest.Amount
	if latest == level {
		previousAmount = before.Amount
	}
	return latest, level.Amount, previousAmount
}

var keyKind = regexp.MustCompile(`^[a-z]+:`)

// DetectSeries finds regular payments. Transactions are grouped by payee (IBAN,
// else name, else description), currency and direction. Refunds and reversals
// cancel the payment they belong to. The payments at about the usual amount
// must follow a weekly, monthly, quarterly or yearly rhythm (skipped
// occurrences are tolerated); other amounts belong to the series only where
// they continue that rhythm, as after a price change.
func DetectSeries(transactions []DetectInput) []DetectedSeries {
	var order []string
	groups := map[string][]*DetectInput{}
	for i := range transactions {
		t := &transactions[i]
		payee := CounterpartyKey(*t)
		if payee == nil || t.Amount == 0 {
			continue
		}
		bucket := *payee + "|" + t.Currency
		if _, ok := groups[bucket]; !ok {
			order = append(order, bucket)
		}
		groups[bucket] = append(groups[bucket], t)
	}

	out := []DetectedSeries{}
	for _, bucket := range order {
		settled := cancelOut(groups[bucket])
		for _, sign := range []int64{-1, 1} {
			var side []*DetectInput
			for _, t := range settled {
				if t.Amount*sign > 0 {
					side = append(side, t)
				}
			}
			if len(side) < 2 {
				continue
			}
			found := findSeries(side)
			if found == nil {
				continue
			}
			kept := found.payments
			regular := kept
			if sign > 0 {
				regular = onePerCycle(kept, found.cadence)
			}
			last, amount, previousAmount := standing(regular)
			var name *string
			for _, t := range slices.Backward(kept) {
				if js.Trim(str(t.CounterpartyName)) != "" {
					name = t.CounterpartyName
					break
				}
			}
			if name == nil {
				name = last.Description
			}
			if name == nil {
				payee, _, _ := strings.Cut(bucket, "|")
				fallback := keyKind.ReplaceAllString(payee, "")
				name = &fallback
			}
			var account *string
			if str(last.CounterpartyIBAN) != "" {
				v := iban.Normalize(*last.CounterpartyIBAN)
				account = &v
			}
			out = append(out, DetectedSeries{
				Key:              *SeriesKey(*last),
				Name:             js.Head(js.Trim(*name), 100),
				CounterpartyIBAN: account,
				Cadence:          found.cadence,
				Currency:         last.Currency,
				Amount:           amount,
				FirstDate:        kept[0].BookingDate,
				LastDate:         last.BookingDate,
				LastAmount:       last.Amount,
				PreviousAmount:   previousAmount,
				Occurrences:      len(kept),
			})
		}
	}
	slices.SortStableFunc(out, func(a, b DetectedSeries) int { return js.Compare(a.Key, b.Key) })
	return out
}

// OccurrenceAfter is the n-th occurrence after last, counted from last so
// month-end clamping never drifts.
func OccurrenceAfter(last, cadence string, n int) string {
	switch cadence {
	case Weekly:
		return dates.AddDays(last, 7*n)
	case Monthly:
		return dates.AddMonths(last, n)
	case Quarterly:
		return dates.AddMonths(last, 3*n)
	}
	return dates.AddMonths(last, 12*n)
}

// ExpectedDates are the dates in [from, to] on which the series is expected after last.
func ExpectedDates(last, cadence, from, to string) []string {
	out := []string{}
	for n := 1; ; n++ {
		date := OccurrenceAfter(last, cadence, n)
		if date > to {
			return out
		}
		if date >= from {
			out = append(out, date)
		}
	}
}

func AnnualCost(amount int64, cadence string) int64 { return amount * CadencePerYear[cadence] }

func MonthlyCost(amount int64, cadence string) int64 {
	return int64(js.Round(float64(AnnualCost(amount, cadence)) / 12))
}

type PriceChange struct {
	Previous int64 `json:"previous"`
	Latest   int64 `json:"latest"`
	// Delta is Latest - Previous, signed like the amounts.
	Delta int64 `json:"delta"`
}

// PriceChangeOf is set when the latest amount differs from the previous one by more than 1%.
func PriceChangeOf(latest int64, previous *int64) *PriceChange {
	if previous == nil || *previous == 0 {
		return nil
	}
	delta := latest - *previous
	if float64(abs(delta)) <= float64(abs(*previous))*priceChangeThreshold {
		return nil
	}
	return &PriceChange{*previous, latest, delta}
}
