package reports

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/tax"
)

var Kinds = []string{"statement", "bills", "net-worth", "tax", "tax-deductions"}

func IsKind(kind string) bool { return slices.Contains(Kinds, kind) }

// Params are the query parameters of a report; nil is a missing one.
type Params struct {
	Account *string `json:"account"`
	From    *string `json:"from"`
	To      *string `json:"to"`
	Year    *string `json:"year"`
	// Basis (net worth only) is "total" (default) or "share".
	Basis *string `json:"basis"`
}

type BuiltReport struct {
	Bytes []byte `json:"bytes"`
	// FileName is kept-<kind>-<date of generation>.pdf.
	FileName string `json:"fileName"`
	// Title is the document's, with the account name for statements.
	Title string `json:"title"`
}

var (
	isoDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	yearPattern    = regexp.MustCompile(`^\d{4}$`)
)

const missingText = "Invalid input: expected string, received undefined"

func invalid(message, field string) error { return errs.ForField(errs.Invalid, message, field) }

func parseDate(value *string, field string) (string, error) {
	switch {
	case value == nil:
		return "", invalid(missingText, field)
	case !isoDatePattern.MatchString(*value):
		return "", invalid("Use the format YYYY-MM-DD.", field)
	}
	if _, err := time.Parse(time.DateOnly, *value); err != nil {
		return "", invalid("Not a valid date.", field)
	}
	return *value, nil
}

// ParseYear reads a tax year from a query parameter; nil is a missing one.
func ParseYear(value *string) (int, error) {
	if value == nil {
		return 0, invalid(missingText, "year")
	}
	text := js.Trim(*value)
	if !yearPattern.MatchString(text) {
		return 0, invalid("Enter a four-digit year.", "year")
	}
	year, _ := strconv.Atoi(text)
	if year < tax.MinYear || year > tax.MaxYear {
		return 0, invalid("Enter a year between "+strconv.Itoa(tax.MinYear)+" and "+strconv.Itoa(tax.MaxYear)+".", "year")
	}
	return year, nil
}

func statementParams(p Params) (account, from, to string, err error) {
	switch {
	case p.Account == nil:
		return "", "", "", invalid(missingText, "account")
	case *p.Account == "":
		return "", "", "", invalid("Choose an account.", "account")
	case js.Len(*p.Account) > 100:
		return "", "", "", invalid("Too big: expected string to have <=100 characters", "account")
	}
	if from, err = parseDate(p.From, "from"); err != nil {
		return "", "", "", err
	}
	to, err = parseDate(p.To, "to")
	return *p.Account, from, to, err
}

// BuildReport validates the params and renders a report. It is safe to call with
// untrusted input: bad params are an "invalid" error keyed by field, another
// user's account is "not_found". today is the generation date, "" for now.
func BuildReport(ctx context.Context, userID, kind string, params Params, today string) (BuiltReport, error) {
	today = orToday(today)
	built := func(bytes []byte, name, title string) BuiltReport {
		return BuiltReport{Bytes: bytes, FileName: "kept-" + name + "-" + today + ".pdf", Title: title}
	}
	var none BuiltReport
	switch kind {
	case "statement":
		account, from, to, err := statementParams(params)
		if err != nil {
			return none, err
		}
		in, err := LoadAccountStatement(ctx, userID, account, from, to, today)
		if err != nil {
			return none, err
		}
		return built(AccountStatementReport(in), kind, AccountStatementTitle(in)), nil
	case "bills":
		in, err := LoadBillsReport(ctx, userID, today)
		if err != nil {
			return none, err
		}
		return built(BillsReport(in), kind, BillsReportTitle(in)), nil
	case "tax":
		year, err := ParseYear(params.Year)
		if err != nil {
			return none, err
		}
		in, err := LoadTaxReport(ctx, userID, year, today)
		if err != nil {
			return none, err
		}
		return built(TaxReport(in), kind+"-"+strconv.Itoa(year), TaxReportTitle(in)), nil
	case "tax-deductions":
		year, err := ParseYear(params.Year)
		if err != nil {
			return none, err
		}
		in, err := LoadTaxDeductionsReport(ctx, userID, year, today)
		if err != nil {
			return none, err
		}
		return built(TaxDeductionsReport(in), kind+"-"+strconv.Itoa(year), TaxDeductionsReportTitle(in)), nil
	case "net-worth":
		basis := money.BasisTotal
		if params.Basis != nil {
			basis = *params.Basis
		}
		if basis != money.BasisTotal && basis != money.BasisShare {
			return none, invalid("Use total or share.", "basis")
		}
		in, err := LoadNetWorthReport(ctx, userID, today, basis)
		if err != nil {
			return none, err
		}
		name := kind
		if basis == money.BasisShare {
			name += "-share"
		}
		return built(NetWorthReport(in), name, NetWorthReportTitle(in)), nil
	}
	return none, errs.NotFound("Report")
}
