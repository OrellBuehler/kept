package importers

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

// SWIFT MT940 (customer statement message). Takes decoded text; choosing the
// character set is the caller's job, see DecodeText.
//
// A file holds one or more statements. A statement starts at `:20:` and runs to
// the next `:20:`, a `-` line or the end of the file. SWIFT block headers
// (`{1:..}{2:..}{4:` ... `-}`) are stripped. Fields: `:25:` account (IBAN,
// `IBAN/CCY` or a local number), `:28C:` statement number, `:60F:`/`:60M:`
// opening balance, `:61:` entry (+ optional `:86:`), `:62F:`/`:62M:` closing
// balance; `:64:`, `:65:` and unknown tags are ignored, as is an `:86:` after the
// closing balance. A multi-page statement (`:60M:`/`:62M:`) is several statements
// of the same account.
//
// Sign:      from the debit/credit mark only: C and RD are credits, D and RC are
//            debits; RC/RD are reversals.
// Dates:     `:61:` carries the value date (YYMMDD) and optionally the entry date
//            (MMDD, its year the one closest to the value date). The booking date
//            is the entry date, else the value date; years 70-99 mean 19xx.
// Balances:  `:60:` is dated with the day the balance was struck at the end of,
//            but a Kept opening balance is "at the start of that day". So its date
//            moves to the following day, unless an entry is booked on or before
//            it: then the bank dated the balance at the start of the first day.
// `:86:`     Structured (`<gvc>?00..?34`): ?20-?29 and ?60-?63 are the purpose,
//            ?32/?33 the counterparty name, ?31 the counterparty account, ?00 the
//            posting text. SEPA keywords are read from the purpose.
// Reference: only a valid QR or creditor reference found in the description.
// Foreign:   `/OCMT/<CCY><amount>` is the original amount.
// External id, in order: `mt940:<bank reference>:<date>:<amount>`,
// `e2e:<EREF+>:<date>:<amount>[:<party>]`, `cref:<customer reference>:...`, else
// `hash:<sha256>` of the booking content, so overlapping files agree. NONREF and
// NOTPROVIDED count as no reference. The pages of one multi-page statement count
// as one statement for the `#2`, `#3` suffixes.
//
// Errors name the field and the line, never its content.

var (
	sixDigits    = regexp.MustCompile(`^\d{6}$`)
	fourDigits   = regexp.MustCompile(`^\d{4}$`)
	commaAmount  = regexp.MustCompile(`^\d+,\d*$`)
	ibanShape    = regexp.MustCompile(`^[A-Z]{2}\d{2}[A-Z0-9]{11,30}$`)
	sepaKeyword  = regexp.MustCompile(`(EREF|KREF|MREF|CRED|DEBT|COAM|OAMT|SVWZ|ABWA|ABWE|IBAN|BIC|PURP|ORDP|BENM|RREF)\+`)
	blockStart   = regexp.MustCompile(`^\{[1-5]:`)
	swiftBlock   = regexp.MustCompile(`\{[1-35]:(?:[^{}]|\{[^{}]*\})*\}`)
	tagLine      = regexp.MustCompile(`^:(\d{2}[A-Z]?):([^\x{2028}\x{2029}]*)$`)
	lineBreak    = regexp.MustCompile(`\r\n|\n|\r`)
	balanceField = regexp.MustCompile(`^([CD])(\d{6})([A-Z]{3})(\d+,\d*)$`)
	accountParts = regexp.MustCompile(`^(.+?)(?:/([A-Z]{3}))?$`)
	structured86 = regexp.MustCompile(`^(?:\d{3})?\?\d{2}`)
	gvcPrefix    = regexp.MustCompile(`^\d{3}\?`)
	subfield     = regexp.MustCompile(`\?(\d{2})`)
	originalMark = regexp.MustCompile(`/OCMT/([A-Z]{3})(\d+(?:,\d*)?)(?:/|[` + jsSpace + `]|$)`)
	entryField   = regexp.MustCompile(`^(\d{6})(\d{4})?(RC|RD|C|D)([A-Z])?(\d+,\d*)([NSF][A-Z0-9]{3})([^\x{2028}\x{2029}]*)$`)
	looksXML     = regexp.MustCompile(`^[` + jsSpace + `]*<`)
)

type mtField struct {
	tag, value string
	line       int
}

func stripBlocks(text string) string {
	head := strings.TrimLeftFunc(text, js.IsSpace)
	if !blockStart.MatchString(head) {
		return text
	}
	head = swiftBlock.ReplaceAllString(head, "\n")
	head = strings.ReplaceAll(head, "{4:", "\n")
	return strings.ReplaceAll(head, "-}", "\n-\n")
}

func tokenize(text string) [][]*mtField {
	var statements [][]*mtField
	open := false
	var current *mtField
	var values []*strings.Builder
	var fields []*mtField
	for i, raw := range lineBreak.Split(stripBlocks(text), -1) {
		line := i + 1
		if m := tagLine.FindStringSubmatch(raw); m != nil {
			current = &mtField{tag: m[1], line: line}
			b := &strings.Builder{}
			b.WriteString(m[2])
			fields, values = append(fields, current), append(values, b)
			if m[1] == "20" {
				open = true
				statements = append(statements, nil)
			}
			if !open {
				fail(fmt.Sprintf("Line %d: field :%s: appears before the first :20: field", line, m[1]))
			}
			statements[len(statements)-1] = append(statements[len(statements)-1], current)
			continue
		}
		switch js.Trim(raw) {
		case "-":
			open, current = false, nil
		case "":
		default:
			if current == nil {
				fail(fmt.Sprintf("Line %d: text outside of any field (expected a :tag: line)", line))
			}
			b := values[len(values)-1]
			b.WriteByte('\n')
			b.WriteString(raw)
		}
	}
	for i, f := range fields {
		f.value = values[i].String()
	}
	return statements
}

func isoDate(year, month, day int) string {
	d := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if d.Year() != year || int(d.Month()) != month || d.Day() != day {
		return ""
	}
	return d.Format(time.DateOnly)
}

func num(s string) int { n, _ := strconv.Atoi(s); return n }

func mtDate(raw, where string) string {
	if !sixDigits.MatchString(raw) {
		fail(where + ": invalid date")
	}
	year := 2000 + num(raw[:2])
	if num(raw[:2]) >= 70 {
		year -= 100
	}
	date := isoDate(year, num(raw[2:4]), num(raw[4:6]))
	if date == "" {
		fail(where + `: "` + raw + `" is not a calendar date`)
	}
	return date
}

// entryDate puts MMDD in the year closest to the value date.
func entryDate(raw, valueDate, where string) string {
	if !fourDigits.MatchString(raw) {
		fail(where + ": invalid date")
	}
	valueTime, _ := time.Parse(time.DateOnly, valueDate)
	best, distance := "", time.Duration(0)
	for y := valueTime.Year() - 1; y <= valueTime.Year()+1; y++ {
		date := isoDate(y, num(raw[:2]), num(raw[2:4]))
		if date == "" {
			continue
		}
		t, _ := time.Parse(time.DateOnly, date)
		d := t.Sub(valueTime).Abs()
		if best == "" || d < distance {
			best, distance = date, d
		}
	}
	if best == "" {
		fail(where + `: "` + raw + `" is not a calendar date`)
	}
	return best
}

func nextDay(date string) string {
	d, _ := time.Parse(time.DateOnly, date)
	return d.AddDate(0, 0, 1).Format(time.DateOnly)
}

func mtAmount(raw, currency, where string) int64 {
	if !commaAmount.MatchString(raw) {
		fail(where + ": invalid amount (expected digits with a decimal comma)")
	}
	decimals := money.Exponent(currency)
	whole, fraction, _ := strings.Cut(raw, ",")
	if len(fraction) > decimals {
		if strings.Trim(fraction[decimals:], "0") != "" {
			fail(where + ": amount has more decimals than " + currency + " allows")
		}
		fraction = fraction[:decimals]
	}
	if fraction != "" {
		whole += "." + fraction
	}
	v, err := money.Parse(whole, decimals)
	if err != nil {
		fail(where + ": amount is out of range")
	}
	return v
}

func readBalance(f *mtField, where string) *NormalizedBalance {
	m := balanceField.FindStringSubmatch(js.Trim(f.value))
	at := fmt.Sprintf("%s (line %d)", where, f.line)
	if m == nil {
		fail(at + ": malformed balance field")
	}
	date := mtDate(m[2], at)
	value := mtAmount(m[4], m[3], at)
	return &NormalizedBalance{signed(value, m[1] == "C"), m[3], date}
}

func parseAccount(value string) (iban, otherID, currency string) {
	first, _, _ := strings.Cut(value, "\n")
	m := accountParts.FindStringSubmatch(js.Upper(js.StripSpace(first)))
	if m == nil {
		return "", "", ""
	}
	if ibanShape.MatchString(m[1]) {
		return m[1], "", m[2]
	}
	return "", m[1], m[2]
}

type mtInfo struct {
	description, counterpartyName, counterpartyIban, endToEndID, referenceSource, flat string
}

func clean(s string) string { return js.Trim(js.CollapseSpace(s)) }

func usable(id string) string {
	t := js.Trim(id)
	if u := js.Upper(t); u == "NOTPROVIDED" || u == "NONREF" {
		return ""
	}
	return t
}

func keywordsOf(text string) (string, map[string]string) {
	matches := sepaKeyword.FindAllStringSubmatchIndex(text, -1)
	values := map[string]string{}
	if matches == nil {
		return text, values
	}
	for i, m := range matches {
		end := len(text)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		key := text[m[2]:m[3]]
		if _, ok := values[key]; !ok {
			values[key] = js.Trim(text[m[1]:end])
		}
	}
	return text[:matches[0][0]], values
}

func ibanCandidate(s string) string {
	s = js.Upper(js.StripSpace(s))
	if ibanShape.MatchString(s) {
		return s
	}
	return ""
}

// parseInfo reads the :86: text, or the supplementary line when there is none.
func parseInfo(raw *string, fallback string) mtInfo {
	fallback = clean(fallback)
	if raw == nil {
		return mtInfo{description: fallback, referenceSource: fallback}
	}
	lines := strings.Split(*raw, "\n")
	joined := strings.TrimLeftFunc(strings.Join(lines, ""), js.IsSpace)
	var purpose, name, account, posting string
	if structured86.MatchString(joined) {
		body := joined
		if gvcPrefix.MatchString(body) {
			body = body[3:]
		}
		parts := map[string]string{}
		marks := subfield.FindAllStringSubmatchIndex(body, -1)
		for i, m := range marks {
			end := len(body)
			if i+1 < len(marks) {
				end = marks[i+1][0]
			}
			parts[body[m[2]:m[3]]] += body[m[1]:end]
		}
		span := func(from, to int) string {
			var keys []string
			for k := range parts {
				if n := num(k); n >= from && n <= to {
					keys = append(keys, k)
				}
			}
			slices.SortFunc(keys, func(a, b string) int { return cmp.Compare(num(a), num(b)) })
			var b strings.Builder
			for _, k := range keys {
				b.WriteString(parts[k])
			}
			return b.String()
		}
		purpose = span(20, 29) + span(60, 63)
		name = clean(span(32, 33))
		account = js.Upper(js.StripSpace(clean(parts["31"])))
		posting = clean(parts["00"])
	} else {
		purpose = strings.Join(lines, " ")
	}
	prefix, values := keywordsOf(purpose)
	description := cmp.Or(clean(values["SVWZ"]), clean(prefix), posting)
	if description == "" && len(values) > 0 {
		description = fallback
	}
	source, ok := values["SVWZ"]
	if !ok {
		source = prefix
	}
	trimmed := make([]string, len(lines))
	for i, l := range lines {
		trimmed[i] = js.Trim(l)
	}
	return mtInfo{
		description:      cmp.Or(description, fallback),
		counterpartyName: name,
		counterpartyIban: cmp.Or(ibanCandidate(values["IBAN"]), ibanCandidate(account)),
		endToEndID:       usable(values["EREF"]),
		referenceSource:  cmp.Or(clean(source), description),
		flat:             strings.Join(trimmed, "\n"),
	}
}

func findReference(source string) (ref, kind *string) {
	if source == "" {
		return nil, nil
	}
	for _, c := range append([]string{source}, strings.FieldsFunc(source, js.IsSpace)...) {
		found := reference.Detect(js.StripSpace(c))
		if found.ReferenceType != nil {
			return &found.Reference, found.ReferenceType
		}
	}
	return nil, nil
}

func mtOriginal(texts []string, currency string, credit bool, where string) (*int64, *string) {
	for _, t := range texts {
		m := originalMark.FindStringSubmatch(t)
		if m == nil || m[1] == currency {
			continue
		}
		raw := m[2]
		if !strings.Contains(raw, ",") {
			raw += ","
		}
		v := signed(mtAmount(raw, m[1], where), credit)
		return &v, &m[1]
	}
	return nil, nil
}

type mtEntry struct {
	field *mtField
	info  []string
}

func parseMtEntry(entry mtEntry, statementNo int, currency, accountKey, ownIban string) draft {
	where := fmt.Sprintf("Statement #%d :61: (line %d)", statementNo, entry.field.line)
	lines := strings.Split(entry.field.value, "\n")
	first, supplementary := lines[0], lines[1:]
	m := entryField.FindStringSubmatch(strings.TrimRightFunc(first, js.IsSpace))
	if m == nil {
		fail(where + ": malformed entry field")
	}
	valueDate := mtDate(m[1], where)
	bookingDate := valueDate
	if m[2] != "" {
		bookingDate = entryDate(m[2], valueDate, where)
	}
	mark := m[3]
	credit := mark == "C" || mark == "RD"
	reversal := mark == "RC" || mark == "RD"
	value := signed(mtAmount(m[5], currency, where), credit)

	customer, bank, _ := strings.Cut(m[7], "//")
	customerRef, bankRef := usable(customer), usable(bank)
	supplement := clean(strings.Join(supplementary, " "))

	var raw *string
	if len(entry.info) > 0 {
		s := strings.Join(entry.info, "\n")
		raw = &s
	}
	info := parseInfo(raw, supplement)
	iban := info.counterpartyIban
	if iban == ownIban {
		iban = ""
	}
	ref, kind := findReference(info.referenceSource)
	originalAmount, originalCurrency := mtOriginal(
		[]string{strings.Join(entry.info, " "), strings.Join(supplementary, " ")}, currency, credit, where)

	tx := NormalizedTransaction{
		BookingDate: bookingDate, ValueDate: &valueDate, Amount: value, Currency: currency,
		OriginalAmount: originalAmount, OriginalCurrency: originalCurrency,
		CounterpartyName: opt(info.counterpartyName), CounterpartyIban: opt(iban),
		Description: opt(info.description), Reference: ref, ReferenceType: kind, Reversal: reversal,
	}

	amount := strconv.FormatInt(value, 10)
	when := bookingDate + ":" + amount
	if key := counterpartyKey(tx.CounterpartyName, tx.CounterpartyIban); key != "" {
		when += ":" + key
	}
	var baseID string
	switch {
	case bankRef != "":
		baseID = "mt940:" + bankRef + ":" + bookingDate + ":" + amount
	case info.endToEndID != "":
		baseID = "e2e:" + info.endToEndID + ":" + when
	case customerRef != "":
		baseID = "cref:" + customerRef + ":" + when
	default:
		baseID = "hash:" + hashParts("mt940", accountKey, bookingDate, valueDate, value, currency,
			tx.CounterpartyIban, tx.CounterpartyName, tx.Description, info.flat, opt(supplement), reversal)
	}
	return draft{tx: tx, baseID: baseID}
}

// pages holds per account the id counters of the latest statement and whether it
// ended on :62M:.
type page struct {
	seen         map[string]int
	intermediate bool
}

func parseMtStatement(fields []*mtField, no int, pages map[string]page) NormalizedStatement {
	what := "Statement #" + strconv.Itoa(no)
	var account, number, ref, opening, closing *mtField
	var entries []mtEntry
	lastWasEntry := false

	for _, f := range fields {
		base := f.tag
		if c := base[len(base)-1]; c >= 'A' && c <= 'Z' {
			base = base[:len(base)-1]
		}
		once := func(have *mtField, name string) {
			if have != nil {
				fail(fmt.Sprintf("%s (line %d): more than one %s field", what, f.line, name))
			}
		}
		switch {
		case f.tag == "20":
			ref = f
		case base == "25":
			once(account, ":25:")
			account = f
		case f.tag == "28C":
			number = f
		case f.tag == "60F" || f.tag == "60M":
			once(opening, ":60F:/:60M:")
			opening = f
		case f.tag == "61":
			if closing != nil {
				fail(fmt.Sprintf("%s (line %d): :61: after the closing balance", what, f.line))
			}
			entries = append(entries, mtEntry{field: f})
			lastWasEntry = true
			continue
		case f.tag == "86":
			if lastWasEntry {
				entries[len(entries)-1].info = append(entries[len(entries)-1].info, f.value)
			} else if closing == nil {
				fail(fmt.Sprintf("%s (line %d): :86: without a preceding :61:", what, f.line))
			}
			continue
		case f.tag == "62F" || f.tag == "62M":
			once(closing, ":62F:/:62M:")
			closing = f
		}
		lastWasEntry = false
	}

	if account == nil {
		fail(what + " has no account identification (:25: field)")
	}
	iban, otherID, accountCurrency := parseAccount(account.value)
	if iban == "" && otherID == "" {
		fail(fmt.Sprintf("%s (line %d): empty account identification", what, account.line))
	}

	var open, closed *NormalizedBalance
	if opening != nil {
		open = readBalance(opening, what+" :60:")
	}
	if closing != nil {
		closed = readBalance(closing, what+" :62:")
	}
	currency := accountCurrency
	if open != nil {
		currency = open.Currency
	} else if closed != nil {
		currency = closed.Currency
	}
	if currency == "" {
		fail(what + ": cannot determine the account currency (no :60:/:62: balance)")
	}
	if open != nil && closed != nil && open.Currency != closed.Currency {
		fail(what + ": opening and closing balance are in different currencies")
	}

	accountKey := iban
	if accountKey == "" {
		accountKey = "other:" + otherID
	}
	drafts := make([]draft, len(entries))
	for i, e := range entries {
		drafts[i] = parseMtEntry(e, no, currency, accountKey, iban)
	}
	// The pages of one statement (:62M: then :60M:) share their occurrence counters, so
	// identical bookings on both sides of a page break stay distinct.
	previous, ok := pages[accountKey]
	seen := previous.seen
	if !ok || !previous.intermediate && (opening == nil || opening.tag != "60M") {
		seen = map[string]int{}
	}
	pages[accountKey] = page{seen, closing != nil && closing.tag == "62M"}
	transactions := assignExternalIDs(drafts, seen)

	if open != nil && !slices.ContainsFunc(transactions, func(t NormalizedTransaction) bool { return t.BookingDate <= open.Date }) {
		open.Date = nextDay(open.Date)
	}
	var statementID string
	if number != nil {
		statementID = clean(number.value)
	}
	if statementID == "" && ref != nil {
		statementID = clean(ref.value)
	}
	return NormalizedStatement{
		AccountIban: opt(iban), AccountOtherID: opt(otherID), Currency: currency,
		StatementID: opt(statementID), OpeningBalance: open, ClosingBalance: closed,
		Transactions: transactions,
	}
}

func ParseMt940(text string) (statements []NormalizedStatement, err error) {
	defer catch(&err)
	if js.Trim(text) == "" {
		fail("Empty file: expected an MT940 statement")
	}
	if len(text) > maxInputChars && js.Len(text) > maxInputChars {
		fail(fmt.Sprintf("File too large: more than %d characters", maxInputChars))
	}
	content := strings.TrimPrefix(text, "\ufeff")
	if looksXML.MatchString(content) {
		fail("Not an MT940 file: the content looks like XML")
	}
	raw := tokenize(content)
	if len(raw) == 0 {
		fail("Not an MT940 file: no :20: statement field found")
	}
	pages := map[string]page{}
	for i, s := range raw {
		statements = append(statements, parseMtStatement(s, i+1, pages))
	}
	return statements, nil
}
