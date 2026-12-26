package qrbill

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

type BillFields struct {
	CreditorName  *string `json:"creditorName"`
	CreditorIBAN  *string `json:"creditorIban"`
	Amount        *int64  `json:"amount"`
	Currency      *string `json:"currency"`
	Reference     *string `json:"reference"`
	ReferenceType *string `json:"referenceType"`
	// YYYY-MM-DD.
	DueDate       *string `json:"dueDate"`
	InvoiceNumber *string `json:"invoiceNumber"`
}

// TextExtraction is what the text of a document gives. Confidence is "medium"
// when a validated IBAN plus an amount or validated reference were found, "low"
// when something incomplete was found, "none" when nothing is usable.
type TextExtraction struct {
	Fields     BillFields `json:"fields"`
	Confidence string     `json:"confidence"`
}

const (
	maxAmount    = 99_999_999_999
	maxTextChars = 2_000_000
)

// The labels and patterns below have no lookarounds in Go. "Not preceded by a
// letter" and "not followed by more digits" are checked on each match; "not
// followed by a letter" is part of the gap that follows a label.
const (
	s   = space
	num = `(?:\d{1,3}(?:\.\d{3})+,\d{2}|\d{1,3}(?:,\d{3})+\.\d{2}|\d{1,3}(?:[ '’\x{a0}\x{202f}]\d{3})+[.,]\d{2}|\d+[.,]\d{2})`
	gap = `(?:[^\d\p{L}][^\d]{0,29}?)??`
	// lineGap is a gap that stays on its line.
	lineGap = `(?:[^\d\n\p{L}][^\d\n]{0,29}?)??`
	term    = `(\d{1,3})` + s + `*(tagen?|days|jours|giorni)(?:$|[^\p{L}])`
	isDate  = `(?:(\d{1,2})[./](\d{1,2})[./](\d{4}|\d{2})|(\d{4})-(\d{2})-(\d{2}))`
)

var amountKeywords = strings.ReplaceAll(strings.Join([]string{
	"gesamtbetrag", "rechnungsbetrag", "endbetrag", "betrag", "total", "zu zahlen", "montant",
	"à payer", "importo", "totale", "amount due", "amount", "balance due",
}, "|"), " ", s+"+")

var dueKeywords = strings.ReplaceAll(strings.Join([]string{
	`zahlbar_+(?:bis|innert|spätestens)(?:_+zum|_+am)?`,
	`zahlungsfrist`,
	`fälligkeitsdatum`,
	`fälligkeit`,
	`fällig(?:_+am|_+bis)?`,
	`payable_+(?:by|until|on)`,
	`payment_+due(?:_+date)?`,
	`due_+(?:date|on|by)`,
	`pay_+by`,
	`date_+d['’]échéance`,
	`échéance`,
	`payable_+jusqu['’]au`,
	`payer_+avant(?:_+le)?`,
	`scadenza`,
	`da_+pagare_+entro(?:_+il)?`,
	`pagabile_+entro(?:_+il)?`,
	`termine_+di_+pagamento`,
}, "|"), "_", s)

var (
	// Specific total labels outrank generic ones ("Betrag", "Total").
	strongKeyword = regexp.MustCompile(`(?i)^(?:gesamtbetrag|rechnungsbetrag|endbetrag|total` + s + `+amount|montant` + s + `+total|total` + s + `+à` + s + `+payer|montant` + s + `+à` + s + `+payer|importo` + s + `+totale|totale` + s + `+da` + s + `+pagare|zu` + s + `+zahlen|amount` + s + `+due|total` + s + `+due|balance` + s + `+due)`)
	taxAfter      = regexp.MustCompile(`(?i)^(?:betrag|total|totale|montant|importo|amount)` + s + `*(?:mwst|mehrwertsteuer|tva|iva|vat|steuer|tax)(?:$|[^\p{L}])`)
	taxBefore     = regexp.MustCompile(`(?i)(?:mwst|mehrwertsteuer|tva|iva|vat|steuer|tax)\.?:?` + s + `*$`)

	keywordAmount = regexp.MustCompile(`(?i)(?:` + amountKeywords + `)` + gap + `(?:(CHF|EUR)` + s + `*)?(` + num + `)(?:` + s + `*(CHF|EUR))?`)
	currencyFirst = regexp.MustCompile(`(CHF|EUR)` + s + `*(` + num + `)`)
	currencyLast  = regexp.MustCompile(`(` + num + `)` + s + `*(CHF|EUR)`)
	dueDate       = regexp.MustCompile(`(?i)(?:` + dueKeywords + `)` + gap + isDate)
	invoiceDate   = regexp.MustCompile(`(?i)(?:rechnungsdatum|belegdatum|datum|invoice` + s + `+date|date` + s + `+de` + s + `+(?:la` + s + `+)?facture|date|data` + s + `+(?:della` + s + `+)?fattura|data)` + lineGap + isDate)

	// "net" terms come first: a shorter term before them is for the cash discount.
	netAfter  = regexp.MustCompile(`(?i)(\d{1,3})` + s + `*(?:tagen?` + s + `+netto|jours` + s + `+nets?|giorni` + s + `+netto|days` + s + `+net)(?:$|[^\p{L}])`)
	netBefore = regexp.MustCompile(`(?i)(?:netto|net)` + s + `+` + term)
	payWithin = regexp.MustCompile(`(?i)(?:zahlbar|zahlungsfrist|zahlungsbedingungen?|zahlungskonditionen|payable|payment` + s + `+terms?|conditions` + s + `+de` + s + `+paiement|délai` + s + `+de` + s + `+paiement|pagabile|termine` + s + `+di` + s + `+pagamento)` + lineGap + term)
	discount  = regexp.MustCompile(`(?i)^[^\n]{0,20}(?:skonto|escompte|sconto|discount)`)

	invoiceNumber = regexp.MustCompile(`(?i)(?:rechnungs?(?:-|` + s + `)?(?:nummer|nr\.?)|invoice` + s + `*(?:number|no\.?|#)|facture` + s + `*(?:numéro|n°|no\.?)|fattura` + s + `*(?:numero|n°|no\.?)|numéro` + s + `+de` + s + `+facture|numero` + s + `+fattura)` + s + `*[:.]?` + s + `*([A-Z0-9][A-Z0-9\-/.]{2,30})`)

	nonNameLabel = regexp.MustCompile(`(?i)^(referenz|reference|riferimento|zusätzliche|informations?|informazioni|zahlbar` + s + `+durch|payable` + s + `+by|payable` + s + `+par|pagabile` + s + `+da|währung|monnaie|valuta|betrag|montant|importo|annahmestelle|point` + s + `+de` + s + `+dépôt|punto` + s + `+di|empfangsschein|récépissé|ricevuta|zahlteil|section` + s + `+paiement|sezione` + s + `+pagamento|konto|compte|conto|account)`)
	notAName     = regexp.MustCompile(`(?i)\d[\d'’ ]*[.,]\d{2}\b|\b(?:CHF|EUR|USD|GBP)\b|\b(?:total|summe|gesamt|betrag|amount|montant|importo|saldo|mwst|tva|vat)\b`)

	ibanStart  = regexp.MustCompile(`^[A-Z]{2}\d{2}[A-Z0-9]*$`)
	scorStart  = regexp.MustCompile(`^RF\d{2}[A-Z0-9]*$`)
	alphanum   = regexp.MustCompile(`^[A-Z0-9]+$`)
	qrrPattern = regexp.MustCompile(`\d{2}(?: ?\d{5}){5}|\d{27}`)
)

// each calls found with every match of re that it accepts, left to right. After a
// rejected match the search goes on one character further.
func each(re *regexp.Regexp, text string, found func(m []int) bool) {
	for at := 0; at <= len(text); {
		m := re.FindStringSubmatchIndex(text[at:])
		if m == nil {
			return
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += at
			}
		}
		if found(m) {
			at = m[1]
		} else {
			_, size := utf8.DecodeRuneInString(text[m[0]:])
			at = m[0] + max(size, 1)
		}
	}
}

func group(text string, m []int, i int) string {
	if m[2*i] < 0 {
		return ""
	}
	return text[m[2*i]:m[2*i+1]]
}

func letterBefore(text string, at int) bool {
	r, _ := utf8.DecodeLastRuneInString(text[:at])
	return unicode.IsLetter(r)
}

func digit(b byte) bool { return b >= '0' && b <= '9' }

// numberBefore: the amount at `at` is the tail of a longer number.
func numberBefore(text string, at int) bool {
	return at > 0 && (digit(text[at-1]) || text[at-1] == '.' || text[at-1] == ',')
}

// numberAfter keeps "12.03.2024" from reading as 12.03.
func numberAfter(text string, at int) bool {
	if at >= len(text) {
		return false
	}
	return digit(text[at]) || (text[at] == '.' || text[at] == ',') && at+1 < len(text) && digit(text[at+1])
}

func capital(b byte) bool { return b >= 'A' && b <= 'Z' }

func findIBAN(tokens []string) string {
	for i := range tokens {
		if !ibanStart.MatchString(tokens[i]) {
			continue
		}
		candidate := ""
		for j := i; j < min(len(tokens), i+9); j++ {
			if !alphanum.MatchString(tokens[j]) {
				break
			}
			candidate += tokens[j]
			if len(candidate) > 34 {
				break
			}
			if iban.Valid(candidate) {
				return iban.Normalize(candidate)
			}
		}
	}
	return ""
}

func findReferences(text string, tokens []string) (qrr, scor string) {
	each(qrrPattern, text, func(m []int) bool {
		if m[0] > 0 && digit(text[m[0]-1]) || m[1] < len(text) && digit(text[m[1]]) {
			return false
		}
		if r := reference.Normalize(text[m[0]:m[1]]); qrr == "" && reference.ValidQRR(r) {
			qrr = r
		}
		return true
	})

	for i := range tokens {
		if !scorStart.MatchString(tokens[i]) {
			continue
		}
		candidate := ""
		for j := i; j < min(len(tokens), i+7); j++ {
			if !alphanum.MatchString(tokens[j]) {
				break
			}
			candidate += tokens[j]
			if len(candidate) > 25 {
				break
			}
			if reference.ValidSCOR(candidate) {
				return qrr, candidate
			}
		}
	}
	return qrr, ""
}

// Every match of num ends in exactly two decimals, so separators can simply be dropped.
func tryAmount(raw string) (int64, bool) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)
	whole := digits[:len(digits)-2]
	if whole == "" {
		whole = "0"
	}
	amount, err := money.Parse(whole+"."+digits[len(digits)-2:], 2)
	return amount, err == nil && amount >= 1 && amount <= maxAmount
}

// tail is the last units UTF-16 units of a string.
func tail(text string, units int) string {
	at := len(text)
	for at > 0 && units > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:at])
		at -= size
		units--
		if r > 0xffff {
			units--
		}
	}
	return text[at:]
}

type foundAmount struct {
	amount   int64
	currency string
}

// findAmount ranks keyword matches by label specificity, then by whether a
// currency is attached; the last match wins only as a tie-break. VAT lines are
// skipped.
func findAmount(text string) (foundAmount, bool) {
	var best foundAmount
	score := -1
	each(keywordAmount, text, func(m []int) bool {
		if letterBefore(text, m[0]) || numberBefore(text, m[4]) || numberAfter(text, m[5]) {
			return false
		}
		amount, ok := tryAmount(group(text, m, 2))
		if !ok || taxAfter.MatchString(text[m[0]:m[1]]) || taxBefore.MatchString(tail(text[:m[0]], 12)) {
			return true
		}
		currency := group(text, m, 1)
		if currency == "" {
			currency = group(text, m, 3)
		}
		currency = strings.ToUpper(currency)
		mine := 0
		if strongKeyword.MatchString(text[m[0]:m[1]]) {
			mine = 2
		}
		if currency != "" {
			mine++
		}
		if mine >= score {
			best, score = foundAmount{amount, currency}, mine
		}
		return true
	})
	if score >= 0 {
		return best, true
	}
	var fallback foundAmount
	found := false
	each(currencyFirst, text, func(m []int) bool {
		if m[0] > 0 && capital(text[m[0]-1]) || numberBefore(text, m[4]) || numberAfter(text, m[5]) {
			return false
		}
		if amount, ok := tryAmount(group(text, m, 2)); ok {
			fallback, found = foundAmount{amount, group(text, m, 1)}, true
		}
		return true
	})
	if found {
		return fallback, true
	}
	each(currencyLast, text, func(m []int) bool {
		if numberBefore(text, m[2]) || numberAfter(text, m[3]) || m[1] < len(text) && capital(text[m[1]]) {
			return false
		}
		if amount, ok := tryAmount(group(text, m, 1)); ok {
			fallback, found = foundAmount{amount, group(text, m, 2)}, true
		}
		return true
	})
	return fallback, found
}

// dateIn is the date that the groups of isDate hold, "" when there is no such day.
func dateIn(text string, m []int) string {
	year, month, day := number(group(text, m, 4)), number(group(text, m, 5)), number(group(text, m, 6))
	if group(text, m, 4) == "" {
		year, month, day = number(group(text, m, 3)), number(group(text, m, 2)), number(group(text, m, 1))
	}
	if year < 100 {
		year += 2000
	}
	return date(year, month, day)
}

func findDueDate(text string) string {
	due := ""
	each(dueDate, text, func(m []int) bool {
		if letterBefore(text, m[0]) {
			return false
		}
		if due == "" {
			due = dateIn(text, m)
		}
		return true
	})
	return due
}

// first is the first match of re that accept takes, or nil.
func first(re *regexp.Regexp, text string, accept func(m []int) bool) []int {
	var out []int
	each(re, text, func(m []int) bool {
		if out == nil && accept(m) {
			out = m
		}
		return out != nil
	})
	return out
}

// findTermDueDate reads "30 Tage netto" and counts from the invoice date; only
// used when no due date is printed.
func findTermDueDate(text string) string {
	word := func(m []int) bool { return !letterBefore(text, m[0]) }
	days := 0
	for _, t := range []struct {
		re     *regexp.Regexp
		accept func(m []int) bool
	}{
		{netAfter, func(m []int) bool { return m[0] == 0 || !digit(text[m[0]-1]) }},
		{netBefore, word},
		{payWithin, func(m []int) bool { return word(m) && !discount.MatchString(text[m[5]:]) }},
	} {
		if m := first(t.re, text, t.accept); m != nil && days == 0 {
			days = number(group(text, m, 1))
		}
	}
	if days < 1 || days > 365 {
		return ""
	}
	issued := ""
	if m := first(invoiceDate, text, word); m != nil {
		issued = dateIn(text, m)
	}
	if issued == "" {
		return ""
	}
	return dates.AddDays(issued, days)
}

func findInvoiceNumber(text string) string {
	out := ""
	each(invoiceNumber, text, func(m []int) bool {
		if letterBefore(text, m[0]) {
			return false
		}
		if out == "" {
			out = strings.TrimRight(group(text, m, 1), ".-/")
		}
		return true
	})
	return out
}

func findCreditorName(text, account string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = js.Trim(lines[i])
	}
	at := -1
	for i, l := range lines {
		if l != "" && strings.Contains(iban.Normalize(l), account) {
			at = i
			break
		}
	}
	if at < 0 {
		return ""
	}
	for i := at + 1; i < min(len(lines), at+4); i++ {
		line := lines[i]
		if line == "" {
			continue
		}
		if nonNameLabel.MatchString(line) || notAName.MatchString(line) {
			return ""
		}
		if strings.ContainsFunc(line, unicode.IsLetter) && js.Len(line) <= 70 && !digit(line[0]) {
			return line
		}
		return ""
	}
	return ""
}

// ExtractFromText is a best-effort extraction from the plain text of a PDF
// (German, French, Italian, English). Every returned value is either validated
// (IBAN, reference, real calendar date, amount range) or explicitly heuristic
// (creditor name, invoice number). Input beyond 2 million characters is ignored.
func ExtractFromText(input string) TextExtraction {
	text := input
	if len(text) > maxTextChars && js.Len(text) > maxTextChars {
		text = js.Head(text, maxTextChars)
	}
	var f BillFields
	tokens := strings.FieldsFunc(text, js.IsSpace)

	account := findIBAN(tokens)
	f.CreditorIBAN = nullable(account)

	qrr, scor := findReferences(text, tokens)
	kind := ""
	switch {
	case qrr != "" && (account == "" || iban.IsQR(account)):
		f.Reference, kind = &qrr, reference.QRR
	case scor != "":
		f.Reference, kind = &scor, reference.SCOR
	case qrr != "":
		f.Reference, kind = &qrr, reference.QRR
	}
	f.ReferenceType = nullable(kind)

	if found, ok := findAmount(text); ok {
		f.Amount, f.Currency = &found.amount, nullable(found.currency)
	}

	due := findDueDate(text)
	if due == "" {
		due = findTermDueDate(text)
	}
	f.DueDate = nullable(due)
	f.InvoiceNumber = nullable(findInvoiceNumber(text))
	if account != "" {
		f.CreditorName = nullable(findCreditorName(text, account))
	}

	confidence := "none"
	if f.CreditorIBAN != nil || f.Reference != nil || f.Amount != nil || f.DueDate != nil || f.InvoiceNumber != nil {
		confidence = "low"
		if account != "" && (f.Amount != nil || f.Reference != nil) {
			confidence = "medium"
		}
	}
	return TextExtraction{f, confidence}
}
