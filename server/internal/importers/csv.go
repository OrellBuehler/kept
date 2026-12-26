package importers

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

type PreviewRow struct {
	// 1-based index of the record in the file (a quoted multi-line field is still one record).
	RowNumber   int                    `json:"rowNumber"`
	Raw         []string               `json:"raw"`
	Transaction *NormalizedTransaction `json:"transaction,omitempty"`
	Error       *string                `json:"error,omitempty"`
}

type DetectedColumn struct {
	Index   int      `json:"index"`
	Name    string   `json:"name"`
	Samples []string `json:"samples"`
}

const maxReportedRowErrors = 10

// ColumnWords are what each column is for, in the words of the mapping page.
var ColumnWords = map[string]string{
	"bookingDate":      "the date",
	"valueDate":        "the value date",
	"amount":           "the amount",
	"credit":           "money in",
	"debit":            "money out",
	"indicator":        "in or out",
	"currency":         "the currency",
	"originalAmount":   "the original amount",
	"originalCurrency": "the original currency",
	"counterpartyName": "who you paid or were paid by",
	"counterpartyIban": "their IBAN",
	"description":      "the description",
	"reference":        "the payment reference",
	"externalId":       "the bank's own ID",
	"balance":          "the balance",
}

func fieldName(key string) string { return strings.TrimPrefix(ColumnWords[key], "the ") }

type layout struct {
	columns            map[string][]int
	dataStart, dataEnd int
}

func normalizeHeader(s string) string { return js.Lower(clean(s)) }

func isBlank(row []string) bool {
	return !slices.ContainsFunc(row, func(c string) bool { return js.Trim(c) != "" })
}

func cellAt(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return row[i]
}

func resolveRef(ref ColumnRef, key string, header []string, headerRow int) int {
	if ref.ByIndex {
		return ref.Index
	}
	if header == nil {
		if digitsOnly.MatchString(ref.Name) {
			n, err := strconv.Atoi(ref.Name)
			if err != nil {
				return maxSafeInteger
			}
			return n
		}
		fail(`The column "` + ref.Name + `" was chosen for ` + ColumnWords[key] + ", but this file is read without column names. Choose the column by its position.")
	}
	index := slices.IndexFunc(header, func(h string) bool { return clean(h) == clean(ref.Name) })
	if index < 0 {
		index = slices.IndexFunc(header, func(h string) bool { return normalizeHeader(h) == normalizeHeader(ref.Name) })
	}
	if index < 0 {
		names := make([]string, len(header))
		for i, h := range header {
			names[i] = `"` + clean(h) + `"`
		}
		fail(fmt.Sprintf(`Column "%s" for %s was not found. The column names in line %d are %s.`,
			ref.Name, ColumnWords[key], headerRow, strings.Join(names, ", ")))
	}
	return index
}

func dataEndOf(rows [][]string, headerRow, skipFooterRows int) int {
	end := len(rows)
	for end > headerRow && end > 0 {
		if isBlank(rows[end-1]) {
			end--
		} else if skipFooterRows > 0 {
			skipFooterRows--
			end--
		} else {
			break
		}
	}
	return end
}

// CountDataRows counts the non-blank rows between the header row and the footer:
// what an import would read.
func CountDataRows(rows [][]string, headerRow, skipFooterRows int) int {
	end := dataEndOf(rows, headerRow, skipFooterRows)
	n := 0
	for i := max(headerRow, 0); i < end; i++ {
		if !isBlank(rows[i]) {
			n++
		}
	}
	return n
}

func layoutOf(rows [][]string, profile CsvMappingProfile) layout {
	headerRow := profile.HeaderRow
	if len(rows) == 0 {
		fail("File is empty")
	}
	if headerRow > len(rows) {
		fail(fmt.Sprintf("Header row %d is beyond the end of the file (%d rows)", headerRow, len(rows)))
	}
	var header []string
	if headerRow > 0 {
		header = rows[headerRow-1]
	}
	columns := map[string][]int{}
	for _, use := range profile.Columns.uses() {
		indexes := make([]int, len(use.refs))
		for i, ref := range use.refs {
			indexes[i] = resolveRef(ref, use.key, header, headerRow)
		}
		columns[use.key] = indexes
	}
	return layout{columns, max(headerRow, 0), dataEndOf(rows, headerRow, profile.SkipFooterRows)}
}

// ProfileFitsHeader reports whether every column of the profile is named in the
// file's header line. Columns given by position would fit any file that is wide
// enough, so they never count.
func ProfileFitsHeader(rows [][]string, profile CsvMappingProfile) (fits bool) {
	for _, use := range profile.Columns.uses() {
		if slices.ContainsFunc(use.refs, func(r ColumnRef) bool { return r.ByIndex }) {
			return false
		}
	}
	if profile.HeaderRow == 0 {
		return false
	}
	var err error
	defer func() { fits = fits && err == nil }()
	defer catch(&err)
	layoutOf(rows, profile)
	return true
}

const timeSuffix = `(?:[ T]\d{1,2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?`

type datePattern struct {
	re    *regexp.Regexp
	order string
	short bool
}

var datePatterns = map[string]datePattern{
	"YYYY-MM-DD": {regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})` + timeSuffix + `$`), "ymd", false},
	"DD.MM.YYYY": {regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})` + timeSuffix + `$`), "dmy", false},
	"DD/MM/YYYY": {regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})` + timeSuffix + `$`), "dmy", false},
	"MM/DD/YYYY": {regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})` + timeSuffix + `$`), "mdy", false},
	"DD.MM.YY":   {regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{2})` + timeSuffix + `$`), "dmy", true},
	"YYYYMMDD":   {regexp.MustCompile(`^(\d{4})(\d{2})(\d{2})$`), "ymd", false},
}

// rowProblem is why one data row cannot be read.
type rowProblem string

func buildDate(m []string, order string, short bool, pivot int) string {
	a, b, c := num(m[1]), num(m[2]), num(m[3])
	y, month, d := a, b, c
	switch order {
	case "dmy":
		d, month, y = a, b, c
	case "mdy":
		month, d, y = a, b, c
	}
	if short {
		if y < pivot {
			y += 2000
		} else {
			y += 1900
		}
	}
	probe := time.Date(y, time.Month(month), d, 0, 0, 0, 0, time.UTC)
	// Years 0 to 99 are read as 19xx by the calendar the files were checked with.
	if y < 100 || month < 1 || month > 12 || probe.Year() != y || int(probe.Month()) != month || probe.Day() != d {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", y, month, d)
}

func parseDate(text string, profile CsvMappingProfile) string {
	p := datePatterns[profile.DateFormat]
	if p.re != nil {
		if m := p.re.FindStringSubmatch(text); m != nil {
			if out := buildDate(m, p.order, p.short, profile.TwoDigitYearPivot); out != "" {
				return out
			}
			panic(rowProblem(`"` + text + `" is not a real calendar date`))
		}
	}
	// ISO dates are unambiguous; XLSX date cells arrive in this form whatever the profile says.
	if m := datePatterns["YYYY-MM-DD"].re.FindStringSubmatch(text); m != nil {
		if out := buildDate(m, "ymd", false, 0); out != "" {
			return out
		}
		panic(rowProblem(`"` + text + `" is not a real calendar date`))
	}
	panic(rowProblem(`"` + text + `" does not match the date format ` + profile.DateFormat))
}

var (
	inBrackets = regexp.MustCompile(`^\([^\n\r\x{2028}\x{2029}]*\)$`)
	spaces     = strings.NewReplacer("\u00a0", " ", "\u202f", " ", "\u2019", "'")
)

func grouped(whole, separator string) bool {
	parts := strings.Split(whole, separator)
	for i, p := range parts {
		if !digitsOnly.MatchString(p) || i == 0 && len(p) > 3 || i > 0 && len(p) != 3 {
			return false
		}
	}
	return true
}

func localizedAmount(text string, profile CsvMappingProfile, decimals int) (int64, error) {
	invalid := errors.New("not a valid number")
	s := js.Trim(spaces.Replace(text))
	negative := false
	if inBrackets.MatchString(s) {
		negative = true
		s = js.Trim(s[1 : len(s)-1])
	} else if strings.HasSuffix(s, "-") && !strings.HasPrefix(s, "-") && !strings.HasPrefix(s, "+") {
		negative = true
		s = js.Trim(s[:len(s)-1])
	}
	if strings.HasPrefix(s, "-") {
		negative = !negative
		s = js.Trim(s[1:])
	} else if strings.HasPrefix(s, "+") {
		s = js.Trim(s[1:])
	}

	parts := strings.Split(s, profile.DecimalSeparator)
	whole, frac := parts[0], ""
	hasFraction := len(parts) > 1
	if hasFraction {
		frac = parts[1]
	}
	if len(parts) > 2 || whole == "" && frac == "" || hasFraction && !digitsOnly.MatchString(frac) {
		return 0, invalid
	}
	digits := whole
	if digits == "" {
		digits = "0"
	}
	if t := profile.ThousandsSeparator; t != "" && strings.Contains(whole, t) {
		if !grouped(whole, t) {
			return 0, invalid
		}
		digits = strings.ReplaceAll(whole, t, "")
	}
	if !digitsOnly.MatchString(digits) {
		return 0, invalid
	}
	if len(frac) > decimals {
		if strings.Trim(frac[decimals:], "0") != "" {
			return 0, fmt.Errorf("has more than %d decimal places", decimals)
		}
		frac = frac[:decimals]
	}
	if frac != "" {
		digits += "." + frac
	}
	value, err := money.Parse(digits, decimals)
	if err != nil {
		return 0, invalid
	}
	if negative {
		value = -value
	}
	return value, nil
}

func abs(v int64) int64 { return max(v, -v) }

func validIban(s string) bool {
	return ibanShape.MatchString(s) && iban.Mod97(s[4:]+s[:4]) == 1
}

type parsedRow struct {
	fields     NormalizedTransaction
	providedID string
	balance    *int64
}

func parseRow(row []string, cols map[string][]int, profile CsvMappingProfile) parsedRow {
	cell := func(key string) string {
		if len(cols[key]) == 0 {
			return ""
		}
		return clean(cellAt(row, cols[key][0]))
	}
	amountCell := func(key string, decimals int) *int64 {
		text := cell(key)
		if text == "" {
			return nil
		}
		v, err := localizedAmount(text, profile, decimals)
		if err != nil {
			// Fixed messages only: never echo the cell value.
			panic(rowProblem(fieldName(key) + " column is not a valid amount (" + err.Error() + ")"))
		}
		return &v
	}
	need := func(key string, decimals int) int64 {
		v := amountCell(key, decimals)
		if v == nil {
			panic(rowProblem(fieldName(key) + " column is empty"))
		}
		return *v
	}
	dateCell := func(key string, required bool) (out string) {
		text := cell(key)
		if text == "" {
			if required {
				panic(rowProblem(fieldName(key) + " is empty"))
			}
			return ""
		}
		defer func() {
			if p := recover(); p != nil {
				if problem, ok := p.(rowProblem); ok {
					panic(rowProblem(fieldName(key) + " " + string(problem)))
				}
				panic(p)
			}
		}()
		return parseDate(text, profile)
	}

	bookingDate := dateCell("bookingDate", true)
	valueDate := dateCell("valueDate", false)

	currencyText := js.Upper(cell("currency"))
	currency := currencyText
	if currency == "" {
		currency = deref(profile.DefaultCurrency)
	}
	if currency == "" {
		panic(rowProblem("currency is empty and no default currency is set"))
	}
	if !currencyCode.MatchString(currency) {
		panic(rowProblem(`currency "` + currencyText + `" is not a 3-letter code`))
	}
	exp := money.Exponent(currency)

	var amount int64
	switch profile.AmountMode {
	case "single":
		amount = need("amount", exp)
	case "single_with_indicator":
		magnitude := abs(need("amount", exp))
		indicator := js.Upper(cell("indicator"))
		is := func(v string) bool { return js.Upper(v) == indicator }
		isCredit := slices.ContainsFunc(profile.IndicatorCreditValues, is)
		isDebit := slices.ContainsFunc(profile.IndicatorDebitValues, is)
		if isCredit == isDebit {
			if indicator == "" {
				panic(rowProblem(`the "in or out" column is empty`))
			}
			panic(rowProblem(`"` + cell("indicator") + `" in the "in or out" column is not one of the words for money in or money out`))
		}
		amount = signed(magnitude, !isDebit)
	default:
		credit := amountCell("credit", exp)
		debit := amountCell("debit", exp)
		if credit == nil && debit == nil {
			panic(rowProblem("both money in and money out are empty"))
		}
		var in, out int64
		if credit != nil {
			in = *credit
		}
		if debit != nil {
			out = *debit
		}
		if in != 0 && out != 0 {
			panic(rowProblem("both money in and money out are filled"))
		}
		amount = abs(in) - abs(out)
	}
	if profile.InvertSign {
		amount = -amount
	}

	var originalAmount *int64
	var originalCurrency *string
	origAmount, origCurrency := cell("originalAmount"), js.Upper(cell("originalCurrency"))
	if origAmount != "" || origCurrency != "" {
		if origAmount == "" || origCurrency == "" {
			panic(rowProblem("original amount and original currency must both be filled"))
		}
		if !currencyCode.MatchString(origCurrency) {
			panic(rowProblem(`original currency "` + origCurrency + `" is not a 3-letter code`))
		}
		// The original amount takes the direction of the booked amount; the exports carry it unsigned.
		v := signed(abs(need("originalAmount", money.Exponent(origCurrency))), amount >= 0)
		originalAmount, originalCurrency = &v, &origCurrency
	}

	ibanText := js.Upper(js.StripSpace(cell("counterpartyIban")))
	if ibanText != "" && !validIban(ibanText) {
		panic(rowProblem("the counterparty's IBAN is not a valid IBAN"))
	}

	var description []string
	for _, i := range cols["description"] {
		if t := clean(cellAt(row, i)); t != "" {
			description = append(description, t)
		}
	}

	var ref, kind *string
	if text := cell("reference"); text != "" {
		found := reference.Detect(text)
		ref, kind = &found.Reference, found.ReferenceType
	}
	balance := amountCell("balance", exp)
	if balance != nil && profile.InvertSign {
		v := -*balance
		balance = &v
	}

	return parsedRow{
		fields: NormalizedTransaction{
			BookingDate: bookingDate, ValueDate: opt(valueDate), Amount: amount, Currency: currency,
			OriginalAmount: originalAmount, OriginalCurrency: originalCurrency,
			CounterpartyName: opt(cell("counterpartyName")), CounterpartyIban: opt(ibanText),
			Description: opt(strings.Join(description, " / ")), Reference: ref, ReferenceType: kind,
		},
		providedID: cell("externalId"),
		balance:    balance,
	}
}

var refEscape = strings.NewReplacer("%", "%25", "#", "%23")

// allocate gives a row its stable id. Without a bank reference it is a SHA-256
// over the normalized booking data (never the row position, balance or any
// export-specific column), so the same booking hashes identically in every
// export that contains it.
//
// Rows identical in every field are told apart by an occurrence counter `#n`
// within the file. Overlapping exports stay consistent because such a group sits
// on a single booking date: any export covering that day contains all of it.
// A bank reference repeated within one file is disambiguated the same way (the
// first keeps the bare id). `%` and `#` in a reference are escaped so the suffix
// can never be confused with part of it.
func allocate(seen map[string]int, parsed parsedRow) string {
	bump := func(key string) string {
		seen[key]++
		return strconv.Itoa(seen[key])
	}
	if parsed.providedID != "" {
		base := "ref:" + refEscape.Replace(parsed.providedID)
		if n := bump(base); n != "1" {
			return base + "#" + n
		}
		return base
	}
	f := parsed.fields
	base := "hash:" + hashParts(f.BookingDate, f.ValueDate, f.Amount, f.Currency,
		f.CounterpartyName, f.CounterpartyIban, f.Description, f.Reference)
	return base + "#" + bump(base)
}

type analyzedRow struct {
	PreviewRow
	balance *int64
}

// analyze reads at most limit non-blank data rows; a negative limit reads all.
func analyze(rows [][]string, profile CsvMappingProfile, limit int) []analyzedRow {
	l := layoutOf(rows, profile)
	seen := map[string]int{}
	out := []analyzedRow{}
	for i := l.dataStart; i < l.dataEnd && (limit < 0 || len(out) < limit); i++ {
		raw := rows[i]
		if isBlank(raw) {
			continue
		}
		row := analyzedRow{PreviewRow: PreviewRow{RowNumber: i + 1, Raw: raw}}
		func() {
			defer func() {
				if p := recover(); p != nil {
					problem, ok := p.(rowProblem)
					if !ok {
						panic(p)
					}
					message := string(problem)
					row.Error = &message
				}
			}()
			parsed := parseRow(raw, l.columns, profile)
			tx := parsed.fields
			tx.ExternalID = allocate(seen, parsed)
			row.balance, row.Transaction = parsed.balance, &tx
		}()
		out = append(out, row)
	}
	return out
}

type PreviewOptions struct {
	Limit *int `json:"limit"`
}

// PreviewTabular parses row by row for a live mapping preview. Invalid rows
// carry Error; structural problems (missing columns, unreadable header row)
// still fail. The limit counts non-blank data rows.
func PreviewTabular(rows [][]string, profile CsvMappingProfile, options PreviewOptions) (out []PreviewRow, err error) {
	defer catch(&err)
	limit := -1
	if options.Limit != nil {
		limit = max(*options.Limit, 0)
	}
	out = []PreviewRow{}
	for _, r := range analyze(rows, profile, limit) {
		out = append(out, r.PreviewRow)
	}
	return out, nil
}

type balanceItem struct {
	tx      NormalizedTransaction
	balance *int64
}

type chain struct{ start, end int64 }

// verifiedChain gives the opening and closing balance of the rows of one booking
// date, in whichever of file order / reversed file order the running balance
// actually chains. Nil when it cannot be verified or both directions chain to
// different results: no guessing.
func verifiedChain(group []balanceItem) *chain {
	if slices.ContainsFunc(group, func(i balanceItem) bool { return i.balance == nil }) {
		return nil
	}
	reversed := slices.Clone(group)
	slices.Reverse(reversed)
	var results []chain
	for _, order := range [][]balanceItem{group, reversed} {
		ok := true
		for k := 1; k < len(order) && ok; k++ {
			ok = *order[k-1].balance+order[k].tx.Amount == *order[k].balance
		}
		if ok {
			results = append(results, chain{*order[0].balance - order[0].tx.Amount, *order[len(order)-1].balance})
		}
	}
	if len(results) == 0 || slices.ContainsFunc(results, func(r chain) bool { return r != results[0] }) {
		return nil
	}
	return &results[0]
}

func describeRowErrors(errors []RowError, total int) string {
	shown := make([]string, len(errors))
	for i, e := range errors {
		shown[i] = fmt.Sprintf("row %d: %s", e.RowNumber, e.Message)
	}
	plural := "s"
	if total == 1 {
		plural = ""
	}
	more := ""
	if n := total - len(errors); n > 0 {
		more = fmt.Sprintf("; and %d more", n)
	}
	return fmt.Sprintf("%d row%s could not be parsed (%s%s)", total, plural, strings.Join(shown, "; "), more)
}

// ParseTabular parses the whole table. Blank lines and configured footer rows
// are skipped; any other row that fails fails the whole file (no partial
// results). Opening and closing balances are derived only when a balance column
// is mapped and the running balance of the earliest (latest) booking date can be
// verified; with InvertSign the balances are inverted as well.
func ParseTabular(rows [][]string, profile CsvMappingProfile) (statement NormalizedStatement, err error) {
	defer catch(&err)
	analyzed := analyze(rows, profile, -1)
	var failed []RowError
	for _, r := range analyzed {
		if r.Error != nil {
			failed = append(failed, RowError{r.RowNumber, *r.Error})
		}
	}
	if len(failed) > 0 {
		shown := failed[:min(len(failed), maxReportedRowErrors)]
		return statement, &FormatError{describeRowErrors(shown, len(failed)), shown, len(failed)}
	}

	items := make([]balanceItem, len(analyzed))
	transactions := make([]NormalizedTransaction, len(analyzed))
	var currencies, dates []string
	for i, r := range analyzed {
		items[i] = balanceItem{*r.Transaction, r.balance}
		transactions[i] = *r.Transaction
		if !slices.Contains(currencies, r.Transaction.Currency) {
			currencies = append(currencies, r.Transaction.Currency)
		}
		dates = append(dates, r.Transaction.BookingDate)
	}
	if len(currencies) > 1 {
		fail("File mixes currencies (" + strings.Join(currencies, ", ") + "); import one currency per file or use the original amount and original currency columns for foreign amounts")
	}
	// "XXX" is the ISO 4217 code for "no currency": an empty file with no default.
	currency := "XXX"
	if len(currencies) > 0 {
		currency = currencies[0]
	} else if deref(profile.DefaultCurrency) != "" {
		currency = *profile.DefaultCurrency
	}
	slices.Sort(dates)

	statement = NormalizedStatement{Currency: currency, Transactions: transactions}
	if len(items) == 0 {
		return statement, nil
	}
	from, to := dates[0], dates[len(dates)-1]
	statement.FromDate, statement.ToDate = &from, &to
	if profile.Columns.Balance != nil {
		on := func(date string) []balanceItem {
			var out []balanceItem
			for _, i := range items {
				if i.tx.BookingDate == date {
					out = append(out, i)
				}
			}
			return out
		}
		if c := verifiedChain(on(from)); c != nil {
			statement.OpeningBalance = &NormalizedBalance{c.start, currency, from}
		}
		if c := verifiedChain(on(to)); c != nil {
			statement.ClosingBalance = &NormalizedBalance{c.end, currency, to}
		}
	}
	return statement, nil
}

type DetectOptions struct {
	SampleSize *int `json:"sampleSize"`
	ScanRows   *int `json:"scanRows"`
}

// DetectColumns gives header names and sample values per column to drive a
// mapping page. With headerRow 0 the columns are "Column 1", "Column 2", ...
func DetectColumns(rows [][]string, headerRow int, options DetectOptions) []DetectedColumn {
	sampleSize, scanRows := 3, 200
	if options.SampleSize != nil {
		sampleSize = *options.SampleSize
	}
	if options.ScanRows != nil {
		scanRows = *options.ScanRows
	}
	columns := []DetectedColumn{}
	if headerRow > len(rows) {
		return columns
	}
	headerRow = max(headerRow, 0)
	end := min(len(rows), headerRow+scanRows)
	var header []string
	if headerRow > 0 {
		header = rows[headerRow-1]
	}
	width := len(header)
	for i := headerRow; i < end; i++ {
		width = max(width, len(rows[i]))
	}
	for index := range width {
		samples := []string{}
		for i := headerRow; i < end && len(samples) < sampleSize; i++ {
			if value := clean(cellAt(rows[i], index)); value != "" && !slices.Contains(samples, value) {
				samples = append(samples, value)
			}
		}
		name := clean(cellAt(header, index))
		if headerRow == 0 || name == "" {
			name = "Column " + strconv.Itoa(index+1)
		}
		columns = append(columns, DetectedColumn{index, name, samples})
	}
	return columns
}

func ParseCsvFile(b []byte, profile CsvMappingProfile) (NormalizedStatement, error) {
	rows, err := ReadCsv(b, CsvOptions{profile.Delimiter, profile.Encoding})
	if err != nil {
		return NormalizedStatement{}, err
	}
	return ParseTabular(rows, profile)
}

func ParseXlsxFile(b []byte, profile CsvMappingProfile) (NormalizedStatement, error) {
	rows, err := ReadXlsx(b, XlsxOptions{profile.DecimalSeparator})
	if err != nil {
		return NormalizedStatement{}, err
	}
	return ParseTabular(rows, profile)
}
