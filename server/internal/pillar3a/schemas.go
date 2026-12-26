package pillar3a

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

var (
	sortOrderPattern = regexp.MustCompile(`^-?\d{1,6}$`)
	yearPattern      = regexp.MustCompile(`^\d{4}$`)
	percentSuffix    = regexp.MustCompile(`%[\s\x{a0}]*$`)
	dashes           = strings.NewReplacer("\u2212", "-", "\u2013", "-", "\u2014", "-")
)

type PortfolioInput struct {
	Name             string  `json:"name"`
	Number           *string `json:"number"`
	Strategy         *string `json:"strategy"`
	DepositReference *string `json:"depositReference"`
	OpenedOn         *string `json:"openedOn"`
	SortOrder        *int64  `json:"sortOrder"`
}

func ParsePortfolio(p *form.Parser) PortfolioInput {
	in := PortfolioInput{
		Name:     p.Str("name").Trim().Min(1, "Name is required.").Max(80, "Name must be at most 80 characters.").Get(),
		Number:   form.OptionalText(p, "number", 60, "Number"),
		Strategy: form.OptionalText(p, "strategy", 80, "Strategy"),
		DepositReference: p.Opt("depositReference").Map(reference.Normalize).Refine(func(v string) bool {
			return reference.ValidQRR(v) || reference.ValidSCOR(v)
		}, "Enter a valid QR reference (27 digits) or creditor reference (RF...).").Ptr(),
		OpenedOn: form.OptionalDate(p, "openedOn"),
	}
	order := p.Opt("sortOrder").Trim().Match(sortOrderPattern, "Enter a whole number.")
	if order.OK() {
		n, _ := strconv.ParseInt(order.Get(), 10, 64)
		in.SortOrder = &n
	}
	return in
}

type CloseInput struct {
	ClosedOn    string `json:"closedOn"`
	CloseReason string `json:"closeReason"`
}

func ParseClose(p *form.Parser) CloseInput {
	return CloseInput{
		ClosedOn:    form.Date(p, "closedOn"),
		CloseReason: p.Str("closeReason").OneOf(CloseReasons, "Choose a reason.").Get(),
	}
}

// Figure is an optional number that can also be cleared: not Set keeps what is
// stored, Set with a nil Value clears it.
type Figure struct {
	Set   bool
	Value *int64
}

func (f *Figure) UnmarshalJSON(b []byte) error {
	f.Set = true
	return json.Unmarshal(b, &f.Value)
}

type ValueEntry struct {
	PortfolioID string `json:"portfolioId"`
	Amount      int64  `json:"amount"`
	// Gain is the total gain the provider reports, GainBps the total return in hundredths of a percent.
	Gain    Figure `json:"gain"`
	GainBps Figure `json:"gainBps"`
}

type ValuesInput struct {
	Date    string       `json:"date"`
	Note    *string      `json:"note"`
	Entries []ValueEntry `json:"entries"`
}

// The fields of one portfolio in the "update values" form carry its id after these.
const (
	ValueFieldPrefix       = "value:"
	GainFieldPrefix        = "gain:"
	GainPercentFieldPrefix = "gainPercent:"
)

// Returns beyond this are typos: 100000 % in hundredths of a percent.
const maxGainBps = 10_000_000

func parsePercent(raw string) (int64, string) {
	const message = "Enter a percentage with up to two decimals, e.g. 4.25."
	v, err := money.Parse(percentSuffix.ReplaceAllString(raw, ""), 2)
	if err != nil || math.Abs(float64(v)) > maxGainBps {
		return 0, message
	}
	return v, ""
}

// ParseValuesForm reads `date`, an optional `note` and one `value:<id>` amount
// per portfolio, each with an optional `gain:<id>` and `gainPercent:<id>`. Blank
// amounts are skipped and at least one is required; a gain needs its value.
func ParseValuesForm(f *form.Form) (ValuesInput, form.Errors) {
	var errors form.Errors
	out := ValuesInput{Entries: []ValueEntry{}}
	get := func(name string) string { v, _ := f.Get(name); return v }

	date := js.Trim(get("date"))
	if !form.IsDate(date) {
		errors.Add("date", "Enter a date as YYYY-MM-DD.")
	}
	out.Date = date
	if note := js.Trim(get("note")); note != "" {
		if js.Len(note) > 1000 {
			errors.Add("note", "Note must be at most 1000 characters.")
		}
		out.Note = &note
	}

	// A FormData lists a repeated field once per value, in the order sent.
	valueErrors := map[string]bool{}
	for _, e := range f.Entries {
		id, ok := strings.CutPrefix(e.Name, ValueFieldPrefix)
		if !ok || e.File != nil || js.Trim(e.Value) == "" {
			continue
		}
		v, problem := form.ParseMoney(e.Value, Currency)
		if problem == "" && v < 0 {
			problem = "The value must not be negative."
		}
		if problem != "" {
			errors.Add(e.Name, problem)
			valueErrors[id] = true
		} else {
			out.Entries = append(out.Entries, ValueEntry{PortfolioID: id, Amount: v})
		}
	}
	entryOf := func(id string) *ValueEntry {
		for i := len(out.Entries) - 1; i >= 0; i-- {
			if out.Entries[i].PortfolioID == id {
				return &out.Entries[i]
			}
		}
		return nil
	}
	for _, e := range f.Entries {
		if e.File != nil {
			continue
		}
		id, percent := strings.CutPrefix(e.Name, GainPercentFieldPrefix)
		if !percent {
			var ok bool
			if id, ok = strings.CutPrefix(e.Name, GainFieldPrefix); !ok {
				continue
			}
		}
		entry := entryOf(id)
		if js.Trim(e.Value) == "" {
			// A blank field clears the figure; a form without the field leaves it alone.
			if entry != nil && percent {
				entry.GainBps = Figure{Set: true}
			} else if entry != nil {
				entry.Gain = Figure{Set: true}
			}
			continue
		}
		// Figures copied from a provider's page often carry a typographic minus.
		raw := dashes.Replace(e.Value)
		var v int64
		var problem string
		if percent {
			v, problem = parsePercent(raw)
		} else {
			v, problem = form.ParseMoney(raw, Currency)
		}
		switch {
		case problem != "":
			errors.Add(e.Name, problem)
		case entry == nil:
			// An invalid value already carries its own message.
			if !valueErrors[id] {
				errors.Add(e.Name, "Enter the value of this portfolio too.")
			}
		case percent:
			entry.GainBps = Figure{true, &v}
		default:
			entry.Gain = Figure{true, &v}
		}
	}
	for _, e := range out.Entries {
		key := GainFieldPrefix + e.PortfolioID
		if e.Gain.Value == nil || e.GainBps.Value != nil || slices.ContainsFunc(errors, func(f form.FieldErrors) bool { return f.Field == key }) {
			continue
		}
		// Without the provider's percentage the return is worked out from the gain.
		derived := ReturnBps(ValueFigures{Amount: e.Amount, Gain: e.Gain.Value})
		if derived == nil || math.Abs(float64(*derived)) > maxGainBps {
			errors.Add(key, "The gain is too large for this value. Check both, or enter the return too.")
		}
	}
	if len(out.Entries) == 0 && len(errors) == 0 {
		errors.Add("form", "Enter at least one value.")
	}
	return out, errors
}

var gapSeparator = regexp.MustCompile(`[\s\x{a0}\x{feff},;]+`)

// parseGapYears reads "2025, 2026" or "2025 2026" (as submitted by a hidden field).
func parseGapYears(p *form.Parser) []int {
	out := []int{}
	for _, part := range gapSeparator.Split(p.Maybe("gapYears").Get(), -1) {
		if part == "" {
			continue
		}
		if !yearPattern.MatchString(part) {
			p.Abort("gapYears", "Gap years must be four-digit years.")
			return []int{}
		}
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}

// Details are the edits of a detected payment: its amount always comes from the transaction.
type Details struct {
	Date     string  `json:"date"`
	Kind     string  `json:"kind"`
	GapYears []int   `json:"gapYears"`
	Note     *string `json:"note"`
}

func ParseDetails(p *form.Parser) Details {
	return Details{
		Date:     form.Date(p, "date"),
		Kind:     p.Str("kind").OneOf(ContributionKinds, "Choose a type.").Get(),
		GapYears: parseGapYears(p),
		Note:     form.OptionalText(p, "note", 1000, "Note"),
	}
}

type ManualInput struct {
	Details
	PortfolioID string `json:"portfolioId"`
	Amount      int64  `json:"amount"`
}

func ParseManual(p *form.Parser) ManualInput {
	in := ManualInput{Details: ParseDetails(p), PortfolioID: form.ID(p, "portfolioId")}
	amount := p.Str("amount").Amount(Currency, true)
	if amount < 0 {
		p.Fail("amount", "The amount must be positive.")
	}
	in.Amount = amount
	return in
}

// jsNumber is Number(text); NaN when it is not one.
func jsNumber(s string) float64 {
	s = js.Trim(s)
	if s == "" {
		return 0
	}
	if len(s) > 2 && s[0] == '0' && strings.ContainsRune("xXoObB", rune(s[1])) {
		if n, err := strconv.ParseUint(s, 0, 64); err == nil {
			return float64(n)
		}
		return math.NaN()
	}
	if strings.ContainsAny(s, "_pPiInN") && s != "Infinity" && s != "+Infinity" && s != "-Infinity" {
		return math.NaN()
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil && !math.IsInf(n, 0) {
		return math.NaN()
	}
	return n
}

func ParseYearSetting(p *form.Parser) YearSetting {
	var out YearSetting
	raw, present := p.Raw("year")
	text, _ := raw.(string)
	n := math.NaN()
	if present {
		n = jsNumber(text)
	}
	switch {
	case math.IsNaN(n):
		p.Abort("year", "Invalid input: expected number, received NaN")
	case math.IsInf(n, 0):
		p.Abort("year", "Invalid input: expected number, received number")
	case n != math.Trunc(n):
		p.Abort("year", "Invalid input: expected int, received number")
	case n < 1990:
		p.Fail("year", "Too small: expected number to be >=1990")
	case n > 2200:
		p.Fail("year", "Too big: expected number to be <=2200")
	default:
		out.Year = int(n)
	}
	out.Deduction = p.Str("deduction").OneOf(Deductions, "Choose a deduction.").Get()
	income := p.Opt("earnedIncome")
	amount := income.Amount(Currency, false)
	if income.OK() {
		if amount < 0 {
			p.Fail("earnedIncome", "Income must not be negative.")
		} else if out.Deduction == "large" {
			out.EarnedIncome = &amount
		}
	}
	return out
}
