package tax

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

const (
	MinYear = 1900
	MaxYear = 2200
	// MaxAmount is the largest accepted amount in minor units (keeps sums well inside safe integers).
	MaxAmount = 1_000_000_000_000
)

var yearPattern = regexp.MustCompile(`^\d{4}$`)

func year(value string) (int64, string) {
	y, _ := strconv.ParseInt(value, 10, 64)
	if y < MinYear || y > MaxYear {
		return 0, fmt.Sprintf("Enter a year between %d and %d.", MinYear, MaxYear)
	}
	return y, ""
}

func yearField(f *form.Field) *form.Field {
	return f.Trim().Match(yearPattern, "Enter a four-digit year.")
}

// ParseYearParam reads the year of a route; false when it is not one.
func ParseYearParam(value string) (int64, bool) {
	v := js.Trim(value)
	if !yearPattern.MatchString(v) {
		return 0, false
	}
	y, problem := year(v)
	return y, problem == ""
}

type YearInput struct {
	Year      int64   `json:"year"`
	Authority *string `json:"authority"`
	Currency  string  `json:"currency"`
	// AssessedTotal is at least 0; nil while there is no assessment yet.
	AssessedTotal *int64  `json:"assessedTotal"`
	Notes         *string `json:"notes"`
}

var YearFormFields = []string{"year", "authority", "currency", "assessedTotal", "notes"}

func ParseTaxYear(p *form.Parser) YearInput {
	in := YearInput{
		Year:      form.Convert(yearField(p.Str("year")), year),
		Authority: form.OptionalText(p, "authority", 140, "Tax authority"),
		Currency:  p.Str("currency").Currency().Get(),
	}
	raw := js.Trim(p.Maybe("assessedTotal").Get())
	in.Notes = form.OptionalText(p, "notes", 2000, "Notes")
	if p.OK() && raw != "" {
		v, problem := form.ParseMoney(raw, in.Currency)
		switch {
		case problem != "":
			p.Fail("assessedTotal", problem)
		case v < 0 || v > MaxAmount:
			p.Fail("assessedTotal", "Enter the assessed total as zero or more.")
		default:
			in.AssessedTotal = &v
		}
	}
	return in
}

type CreditInput struct {
	BookingDate string `json:"bookingDate"`
	// Amount is signed: positive is a payment the office counted, negative a repayment.
	Amount      int64   `json:"amount"`
	Reference   *string `json:"reference"`
	Description *string `json:"description"`
}

var CreditFormFields = []string{"bookingDate", "amount", "reference", "description"}

// ParseTaxCredit reads a statement line in the currency of its year.
func ParseTaxCredit(currency string) func(p *form.Parser) CreditInput {
	return func(p *form.Parser) CreditInput {
		in := CreditInput{BookingDate: form.Date(p, "bookingDate")}
		amount := p.Str("amount").Trim().Min(1, "Enter an amount.").Get()
		in.Reference = form.OptionalText(p, "reference", 35, "Reference")
		in.Description = form.OptionalText(p, "description", 500, "Description")
		if !p.OK() {
			return in
		}
		v, problem := form.ParseMoney(amount, currency)
		switch {
		case problem != "":
			p.Fail("amount", problem)
		case v == 0 || v > MaxAmount || v < -MaxAmount:
			p.Fail("amount", "Enter a non-zero amount.")
		default:
			in.Amount = v
		}
		if in.Reference != nil {
			ref := reference.Normalize(*in.Reference)
			in.Reference = &ref
		}
		return in
	}
}

func optionalYear(p *form.Parser, name string) *int64 {
	f := p.Opt(name)
	if f.Ptr() == nil {
		return nil
	}
	return form.ConvertPtr(yearField(f), year)
}

type TagInput struct {
	TransactionID string
	Year          *int64
}

// ParseTaxTag reads the tax year a transaction is a payment for; none clears it.
func ParseTaxTag(p *form.Parser) TagInput {
	return TagInput{form.ID(p, "transactionId"), optionalYear(p, "taxYear")}
}

// ParseDeductionYearTag reads the year a transaction is deducted in; none clears it.
func ParseDeductionYearTag(p *form.Parser) TagInput {
	return TagInput{form.ID(p, "transactionId"), optionalYear(p, "deductionYear")}
}
