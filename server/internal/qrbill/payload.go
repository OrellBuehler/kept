// Package qrbill reads Swiss QR-bill payloads and, failing that, the bill data in
// the plain text of a document. It also tells the payment slips of one document apart.
package qrbill

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

// The longest value of each address part a payment file can carry.
const (
	MaxStreet      = 70
	MaxHouseNumber = 16
	MaxPostalCode  = 16
	MaxTown        = 35
)

type Party struct {
	Name         string   `json:"name"`
	AddressLines []string `json:"addressLines"`
	// Street is without the house number; nil when absent or too long for a payment.
	Street      *string `json:"street"`
	HouseNumber *string `json:"houseNumber"`
	PostalCode  *string `json:"postalCode"`
	Town        *string `json:"town"`
	Country     string  `json:"country"`
}

type Bill struct {
	CreditorIBAN    string  `json:"creditorIban"`
	Creditor        Party   `json:"creditor"`
	Amount          *int64  `json:"amount"`
	Currency        string  `json:"currency"`
	Debtor          *Party  `json:"debtor"`
	ReferenceType   string  `json:"referenceType"`
	Reference       *string `json:"reference"`
	Message         *string `json:"message"`
	BillInformation *string `json:"billInformation"`
	InvoiceNumber   *string `json:"invoiceNumber"`
	// YYYY-MM-DD.
	InvoiceDate *string `json:"invoiceDate"`
	// Invoice date plus the net payment days of `/40/`, if present.
	DueDate               *string  `json:"dueDate"`
	AlternativeProcedures []string `json:"alternativeProcedures"`
	// Non-fatal observations for the user, e.g. a zero amount.
	Warnings []string `json:"warnings"`
}

// ParseError names the field of a payload that is wrong.
type ParseError struct {
	Field   string
	Message string
}

func (e *ParseError) Error() string { return `QR-bill field "` + e.Field + `": ` + e.Message }

func fail(field, message string) error { return &ParseError{field, message} }

// space is JavaScript's \s: text from PDFs often has no-break spaces.
const space = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

var (
	lineBreak   = regexp.MustCompile(`\r\n|\n|\r`)
	countryCode = regexp.MustCompile(`^[A-Z]{2}$`)
	combined    = regexp.MustCompile(`^(\d{3,10})` + space + `+(.+)$`)
	// Only a last word such as "12" or "4b" is clearly a house number.
	numbered    = regexp.MustCompile(`^(.*[^` + space[1:] + `)` + space + `+(\d+[a-zA-Z]?)$`)
	swissIBAN   = regexp.MustCompile(`^(CH|LI)`)
	amountField = regexp.MustCompile(`^\d{1,9}(\.\d{1,2})?$`)
	yymmdd      = regexp.MustCompile(`^(\d{2})(\d{2})(\d{2})$`)
	netTerm     = regexp.MustCompile(`^(\d+(?:\.\d+)?):(\d{1,4})$`)
)

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// fitting is nil for a longer value too: a cut-off town or street would be a wrong one.
func fitting(s string, max int) *string {
	if js.Len(s) > max {
		return nil
	}
	return nullable(s)
}

// parseParty reads the seven address lines at start; nil for an optional, empty block.
func parseParty(lines []string, start int, field string, required bool) (*Party, error) {
	var block [7]string
	if start < len(lines) {
		copy(block[:], lines[start:])
	}
	kind, name, l1, l2, postalCode, town, country := block[0], block[1], block[2], block[3], block[4], block[5], block[6]

	if !required && block == [7]string{} {
		return nil, nil
	}
	if kind != "S" && kind != "K" {
		return nil, fail(field+".addressType", `must be "S" or "K"`)
	}
	if name == "" {
		return nil, fail(field+".name", "is required")
	}
	if js.Len(name) > 70 {
		return nil, fail(field+".name", "is longer than 70 characters")
	}
	if !countryCode.MatchString(country) {
		return nil, fail(field+".country", "must be a two-letter ISO 3166 code")
	}

	party := &Party{Name: name, AddressLines: []string{}, Country: country}
	if kind == "S" {
		if town == "" {
			return nil, fail(field+".town", "is required")
		}
		if js.Len(postalCode) > 16 {
			return nil, fail(field+".postalCode", "is longer than 16 characters")
		}
		var street []string
		for _, v := range []string{l1, l2} {
			if v != "" {
				street = append(street, v)
			}
		}
		if len(street) > 0 {
			party.AddressLines = []string{strings.Join(street, " ")}
		}
		party.Street, party.HouseNumber = fitting(l1, MaxStreet), fitting(l2, MaxHouseNumber)
		party.PostalCode, party.Town = nullable(postalCode), fitting(town, MaxTown)
		return party, nil
	}

	// Combined address: line 1 is street/number, line 2 is postal code + town.
	if l2 == "" {
		return nil, fail(field+".addressLine2", "is required")
	}
	if l1 != "" {
		party.AddressLines = append(party.AddressLines, l1)
	}
	if m := numbered.FindStringSubmatch(l1); m != nil {
		party.Street, party.HouseNumber = fitting(m[1], MaxStreet), fitting(m[2], MaxHouseNumber)
	} else {
		party.Street = fitting(l1, MaxStreet)
	}
	if m := combined.FindStringSubmatch(l2); m != nil {
		party.PostalCode, party.Town = &m[1], fitting(m[2], MaxTown)
	} else {
		party.AddressLines = append(party.AddressLines, l2)
	}
	return party, nil
}

// date is the calendar date of the parts, "" when there is no such day.
func date(year, month, day int) string {
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day {
		return ""
	}
	return t.Format(time.DateOnly)
}

func number(s string) int { n, _ := strconv.Atoi(s); return n }

// splitBillInfo splits on `/` but keeps `\/` (escaped slash) inside values.
func splitBillInfo(body string) []string {
	var parts []string
	var current strings.Builder
	escaped := false
	for i, r := range body {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\' && i+1 < len(body):
			escaped = true
		case r == '/':
			parts = append(parts, current.String())
			current.Reset()
		default:
			current.WriteRune(r)
		}
	}
	return append(parts, current.String())
}

type BillInformation struct {
	InvoiceNumber *string `json:"invoiceNumber"`
	InvoiceDate   *string `json:"invoiceDate"`
	DueDate       *string `json:"dueDate"`
}

// ParseBillInformation reads the Swico S1 syntax
// (`//S1/10/<invoice no>/11/<YYMMDD>/40/<pct>:<days>;...`). Tag 11 is only used
// when it is a single date (a 12-digit service period is ignored). Tag 40 lists
// `percent:days` pairs; the due date is invoice date + the days of the pair with
// 0 percent (the net term). Discount-only terms yield no due date. Unknown or
// malformed tags are ignored: billing information is informational only.
func ParseBillInformation(text *string) BillInformation {
	var result BillInformation
	if text == nil {
		return result
	}
	body, ok := strings.CutPrefix(*text, "//S1/")
	if !ok {
		return result
	}
	parts := splitBillInfo(body)
	tags := map[string]string{}
	for i := 0; i+1 < len(parts); i += 2 {
		if _, ok := tags[parts[i]]; !ok {
			tags[parts[i]] = parts[i+1]
		}
	}
	result.InvoiceNumber = nullable(tags["10"])
	if m := yymmdd.FindStringSubmatch(tags["11"]); m != nil {
		result.InvoiceDate = nullable(date(2000+number(m[1]), number(m[2]), number(m[3])))
	}
	conditions := tags["40"]
	if conditions == "" || result.InvoiceDate == nil {
		return result
	}
	for _, pair := range strings.Split(conditions, ";") {
		m := netTerm.FindStringSubmatch(js.Trim(pair))
		if m == nil {
			continue
		}
		if percent, _ := strconv.ParseFloat(m[1], 64); percent == 0 {
			from, _ := time.Parse(time.DateOnly, *result.InvoiceDate)
			due := from.AddDate(0, 0, number(m[2])).Format(time.DateOnly)
			result.DueDate = &due
			break
		}
	}
	return result
}

// The implementation guidelines require exactly two decimals; we also accept "50"
// and "1.5" since they are unambiguous and some generators omit them. Zero is
// allowed (notification bills carry 0.00); the caller adds a warning.
func parseAmountField(value string) (*int64, error) {
	if value == "" {
		return nil, nil
	}
	if !amountField.MatchString(value) {
		return nil, fail("amount", "must be a decimal with at most two decimals")
	}
	amount, err := money.Parse(value, 2)
	if err != nil {
		return nil, fail("amount", "must be at most 999999999.99")
	}
	return &amount, nil
}

// ParsePayload parses the text of a Swiss QR code (type SPC, version 0200,
// coding 1). Lines may be separated by CRLF or LF; trailing empty lines and
// missing optional trailing fields are tolerated. It returns a *ParseError naming
// the offending field.
//
// Leniency: both structured (S) and combined (K) creditor/debtor addresses are
// accepted (K was withdrawn from the guidelines in late 2025 but is still common);
// a filled ultimate-creditor block is ignored; amounts may omit decimals.
func ParsePayload(text string) (*Bill, error) {
	lines := lineBreak.Split(strings.TrimPrefix(text, "\ufeff"), -1)
	for i := range lines {
		lines[i] = js.Trim(lines[i])
	}
	at := func(i int) string {
		if i < len(lines) {
			return lines[i]
		}
		return ""
	}
	// Line positions in the SPC payload (Swiss Implementation Guidelines QR-bill 2.x).
	// Each address block has 7 lines: type, name, street/line1, number/line2,
	// postal code, town, country. Lines 11-17 are the ultimate creditor, unused.
	const (
		header          = 0
		version         = 1
		coding          = 2
		account         = 3
		creditorBlock   = 4
		amountLine      = 18
		currencyLine    = 19
		debtorBlock     = 20
		referenceKind   = 27
		referenceLine   = 28
		message         = 29
		trailer         = 30
		billInformation = 31
		alt1            = 32
		alt2            = 33
	)

	if at(header) != "SPC" {
		return nil, fail("header", `must be "SPC"`)
	}
	if at(version) != "0200" {
		return nil, fail("version", `unsupported version, expected "0200"`)
	}
	if at(coding) != "1" {
		return nil, fail("coding", `unsupported coding type, expected "1" (UTF-8)`)
	}

	b := &Bill{CreditorIBAN: iban.Normalize(at(account)), AlternativeProcedures: []string{}, Warnings: []string{}}
	if !swissIBAN.MatchString(b.CreditorIBAN) || !iban.Valid(b.CreditorIBAN) {
		return nil, fail("creditorIban", "is not a valid CH/LI IBAN")
	}

	creditor, err := parseParty(lines, creditorBlock, "creditor", true)
	if err != nil {
		return nil, err
	}
	b.Creditor = *creditor

	if b.Amount, err = parseAmountField(at(amountLine)); err != nil {
		return nil, err
	}

	b.Currency = at(currencyLine)
	if b.Currency != "CHF" && b.Currency != "EUR" {
		return nil, fail("currency", `must be "CHF" or "EUR"`)
	}

	if b.Debtor, err = parseParty(lines, debtorBlock, "debtor", false); err != nil {
		return nil, err
	}

	b.ReferenceType = at(referenceKind)
	if b.ReferenceType != "QRR" && b.ReferenceType != "SCOR" && b.ReferenceType != "NON" {
		return nil, fail("referenceType", `must be "QRR", "SCOR" or "NON"`)
	}
	qrIBAN := iban.IsQR(b.CreditorIBAN)
	if qrIBAN && b.ReferenceType != "QRR" {
		return nil, fail("referenceType", "a QR-IBAN requires a QR reference (QRR)")
	}
	if !qrIBAN && b.ReferenceType == "QRR" {
		return nil, fail("referenceType", "a QR reference (QRR) requires a QR-IBAN")
	}

	if b.ReferenceType == "NON" {
		if at(referenceLine) != "" {
			return nil, fail("reference", `must be empty for reference type "NON"`)
		}
	} else {
		r := reference.Normalize(at(referenceLine))
		if b.ReferenceType == "QRR" && !reference.ValidQRR(r) {
			return nil, fail("reference", "is not a valid QR reference (27 digits, mod-10 check)")
		}
		if b.ReferenceType == "SCOR" && !reference.ValidSCOR(r) {
			return nil, fail("reference", "is not a valid creditor reference (ISO 11649)")
		}
		b.Reference = &r
	}

	if at(trailer) != "EPD" {
		return nil, fail("trailer", `must be "EPD"`)
	}

	b.Message = nullable(at(message))
	b.BillInformation = nullable(at(billInformation))
	info := ParseBillInformation(b.BillInformation)
	b.InvoiceNumber, b.InvoiceDate, b.DueDate = info.InvoiceNumber, info.InvoiceDate, info.DueDate
	for _, v := range []string{at(alt1), at(alt2)} {
		if v != "" {
			b.AlternativeProcedures = append(b.AlternativeProcedures, v)
		}
	}
	if b.Amount != nil && *b.Amount == 0 {
		b.Warnings = append(b.Warnings, "Zero amount - notification only, nothing to pay")
	}
	return b, nil
}
