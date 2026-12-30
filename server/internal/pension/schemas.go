package pension

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/pension/capitaltax"
)

const (
	maxInterestBps = 1_000
	wholeShareBps  = 10_000
)

var percentSign = regexp.MustCompile(`[\s\p{Zs}\x{feff}]*%[\s\p{Zs}\x{feff}]*$`)

// parsePercent reads "1.25" or "25 %" in hundredths of a percent, without floats.
func parsePercent(value string, maximum int64) (int64, bool) {
	bps, err := money.Parse(percentSign.ReplaceAllString(value, ""), 2)
	return bps, err == nil && bps >= 0 && bps <= maximum
}

func percent(maximum int64, message string) func(string) (int64, string) {
	return func(v string) (int64, string) {
		bps, ok := parsePercent(v, maximum)
		if !ok {
			return 0, message
		}
		return bps, ""
	}
}

func amount(value string) (int64, string) {
	v, problem := form.ParseMoney(value, Currency)
	if problem == "" && v < 0 {
		problem = "The amount must not be negative."
	}
	return v, problem
}

// A field that was not sent reads like a blank one.
func required(p *form.Parser, name string) *form.Field {
	if v, _ := p.Raw(name); v == nil {
		return p.Text(name, "")
	}
	return p.Str(name)
}

// positive is an amount above zero.
func positive(p *form.Parser, f *form.Field, name, message string) int64 {
	before := len(p.Issues())
	v := form.Convert(f, amount)
	if len(p.Issues()) == before && v <= 0 {
		p.Fail(name, message)
	}
	return v
}

// Zero says the same as leaving the field empty.
func noneIfZero(v *int64) *int64 {
	if v != nil && *v == 0 {
		return nil
	}
	return v
}

type CertificateInput struct {
	// ID is nil for a new certificate.
	ID *string `json:"id"`
	// AccountID is nil when the account is to be created from AccountName.
	AccountID      *string           `json:"accountId"`
	AccountName    *string           `json:"accountName"`
	AsOf           string            `json:"asOf"`
	Savings        int64             `json:"savings"`
	Projected      int64             `json:"projected"`
	InterestBps    int64             `json:"interestBps"`
	YearlyPension  *int64            `json:"yearlyPension"`
	MaxBuyIn       *int64            `json:"maxBuyIn"`
	HomeWithdrawal *int64            `json:"homeWithdrawal"`
	Early          []EarlyRetirement `json:"early"`
}

var (
	ageMessage  = "Enter an age from " + strconv.Itoa(EarliestAge) + " to " + strconv.Itoa(ReferenceAge-1) + "."
	twoDigits   = regexp.MustCompile(`^\d{2}$`)
	earlyFields = []string{"earlyAge", "earlyCapital", "earlyPension"}
)

// parseEarly reads the repeated earlyAge, earlyCapital and earlyPension fields,
// row by row; empty rows are skipped.
func parseEarly(f *form.Form, errors *form.Errors) []EarlyRetirement {
	var columns [3][]string
	count := 0
	for i, name := range earlyFields {
		for _, e := range f.Entries {
			if e.Name != name {
				continue
			}
			v := ""
			if e.File == nil {
				v = e.Value
			}
			columns[i] = append(columns[i], v)
		}
		count = max(count, len(columns[i]))
	}
	early := []EarlyRetirement{}
	for i := range count {
		row := map[string]any{}
		blank := true
		for c, name := range earlyFields {
			v := ""
			if i < len(columns[c]) {
				v = columns[c][i]
			}
			row[name] = v
			blank = blank && js.Trim(v) == ""
		}
		if blank {
			continue
		}
		p := form.ParseJSON(row)
		age := form.Convert(p.Str("earlyAge").Trim().Match(twoDigits, ageMessage), func(v string) (int, string) {
			n, _ := strconv.Atoi(v)
			if n < EarliestAge || n > ReferenceAge-1 {
				return 0, ageMessage
			}
			return n, ""
		})
		capital := positive(p, p.Str("earlyCapital"), "earlyCapital", "Enter the savings at this age.")
		pension := form.ConvertPtr(p.Opt("earlyPension"), amount)
		switch {
		case !p.OK():
			for _, issue := range p.Issues() {
				errors.Add(issue.Path, issue.Message)
			}
		case slices.ContainsFunc(early, func(e EarlyRetirement) bool { return e.Age == age }):
			errors.Add("earlyAge", "Enter each age only once.")
		default:
			early = append(early, EarlyRetirement{age, capital, noneIfZero(pension)})
		}
	}
	slices.SortStableFunc(early, func(a, b EarlyRetirement) int { return cmp.Compare(a.Age, b.Age) })
	return early
}

// ParseCertificateForm reads the certificate form; the errors are nil when it is fine.
func ParseCertificateForm(f *form.Form) (CertificateInput, form.Errors) {
	p := form.Parse(f)
	var in CertificateInput
	in.ID = p.Opt("id").Trim().Min(1, "Required.").Ptr()
	in.AccountID = p.Opt("accountId").Trim().Min(1, "Required.").Ptr()
	in.AccountName = p.Opt("accountName").Trim().Max(80, "Name must be at most 80 characters.").Ptr()
	in.AsOf = required(p, "asOf").Date().Get()
	in.Savings = form.Convert(required(p, "savings"), amount)
	in.Projected = positive(p, required(p, "projected"), "projected", "Enter the projected savings at 65.")
	interest := form.ConvertPtr(p.Opt("interest"), percent(maxInterestBps, "Enter an interest from 0 to 10 percent, e.g. 1.25."))
	yearly := form.ConvertPtr(p.Opt("yearlyPension"), amount)
	in.MaxBuyIn = form.ConvertPtr(p.Opt("maxBuyIn"), amount)
	in.HomeWithdrawal = form.ConvertPtr(p.Opt("homeWithdrawal"), amount)

	errors := p.Errors()
	in.Early = parseEarly(f, &errors)
	if !p.OK() {
		return in, errors
	}
	if in.AccountID == nil && (in.AccountName == nil || *in.AccountName == "") {
		errors.Add("accountId", "Choose an account or name a new one.")
	}
	in.YearlyPension = noneIfZero(yearly)
	// The calculation reads only the early values that are of the same kind as the pension at 65.
	if in.YearlyPension == nil {
		if slices.ContainsFunc(in.Early, func(e EarlyRetirement) bool { return e.YearlyPension != nil }) {
			errors.Add("earlyPension", "Leave the pension empty: the certificate has no yearly pension at 65.")
		}
	} else if slices.ContainsFunc(in.Early, func(e EarlyRetirement) bool { return e.YearlyPension == nil }) {
		errors.Add("earlyPension", "Enter the yearly pension at every earlier age too.")
	}
	in.InterestBps = DefaultInterestBps
	if interest != nil {
		in.InterestBps = *interest
	}
	return in, errors
}

var (
	birthMonthPattern   = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	missingYearsPattern = regexp.MustCompile(`^\d{1,2}$`)
)

func isCantonOrNone(v string) bool {
	_, known := capitaltax.CantonOf(v)
	return v == "" || known
}

func isBirthMonth(v string) bool {
	return birthMonthPattern.MatchString(v) && v >= "1900-01" && v <= clock.Today()[:7]
}

var missingYearsMessage = "Enter a number of years from 0 to " + strconv.Itoa(FullContributionYears) + "."

// ParseProfileForm reads the whole "You" form; what belongs to another way of
// filling in the AHV is dropped.
func ParseProfileForm(f *form.Form) (Profile, form.Errors) {
	raw := map[string]any{}
	for _, e := range f.Entries {
		if e.File == nil {
			raw[e.Name] = e.Value
		}
	}
	if raw["ahvSource"] != "amount" {
		delete(raw, "ahvMonthly")
	}
	if raw["ahvSource"] != "estimate" {
		delete(raw, "ahvIncome")
		delete(raw, "ahvMissingYears")
	}
	p := form.ParseJSON(raw)
	var in Profile
	in.BirthMonth = p.Opt("birthMonth").Trim().Refine(isBirthMonth, "Enter your birth month, e.g. 1985-04.").Ptr()
	in.AhvSource = p.Opt("ahvSource").OneOf(AhvSources, "Choose how to fill in your AHV pension.").Ptr()
	in.AhvMonthly = form.ConvertPtr(p.Opt("ahvMonthly"), amount)
	in.AhvIncome = form.ConvertPtr(p.Opt("ahvIncome"), amount)
	missing := form.ConvertPtr(p.Opt("ahvMissingYears").Trim().Match(missingYearsPattern, missingYearsMessage), func(v string) (int, string) {
		n, _ := strconv.Atoi(v)
		if n > FullContributionYears {
			return 0, missingYearsMessage
		}
		return n, ""
	})
	spending := form.ConvertPtr(p.Opt("monthlySpending"), amount)
	in.Canton = p.Maybe("canton").Trim().Refine(isCantonOrNone, "Choose your canton.").Ptr()
	in.Married = form.ConvertPtr(p.Opt("married").OneOf([]string{"yes", "no"}, "Choose if you are married."), func(v string) (bool, string) {
		return v == "yes", ""
	})
	if !p.OK() {
		return in, p.Errors()
	}
	var errors form.Errors
	if in.AhvSource != nil && *in.AhvSource == "amount" && in.AhvMonthly == nil {
		errors.Add("ahvMonthly", "Enter your monthly AHV pension.")
	}
	if in.AhvSource != nil && *in.AhvSource == "estimate" && in.AhvIncome == nil {
		errors.Add("ahvIncome", "Enter your average yearly income.")
	}
	if missing != nil {
		in.AhvMissingYears = *missing
	}
	in.MonthlySpending = noneIfZero(spending)
	return in, errors
}

type Query struct {
	Age     *int  `json:"age"`
	LumpBps int64 `json:"lumpBps"`
	BuyIn   int64 `json:"buyIn"`
}

// ParseQuery reads age, lump (percent) and buyIn (an amount); what does not
// parse is the default.
func ParseQuery(params url.Values) Query {
	var q Query
	if v := params.Get("age"); twoDigits.MatchString(v) {
		n, _ := strconv.Atoi(v)
		q.Age = &n
	}
	if params.Has("lump") {
		if bps, ok := parsePercent(params.Get("lump"), wholeShareBps); ok {
			q.LumpBps = bps
		}
	}
	if params.Has("buyIn") {
		if v, problem := amount(params.Get("buyIn")); problem == "" {
			q.BuyIn = v
		}
	}
	return q
}
