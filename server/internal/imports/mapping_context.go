package imports

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/importers"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/money"
)

type MappingAccount struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

// MappingContext is everything the mapping page needs.
type MappingContext struct {
	PendingID string                     `json:"pendingId"`
	FileName  string                     `json:"fileName"`
	Format    string                     `json:"format"`
	Account   MappingAccount             `json:"account"`
	Detected  []importers.DetectedColumn `json:"detected"`
	// SampleRows are the first 20 raw rows of the file.
	SampleRows [][]string `json:"sampleRows"`
	// Preview holds the first 50 rows parsed with the profile.
	Preview []importers.PreviewRow `json:"preview"`
	// Profile produced Preview; nil when the draft is invalid.
	Profile *importers.CsvMappingProfile `json:"profile"`
	// Draft is what the form starts with: the saved profile, the draft or a guess.
	Draft     any     `json:"draft"`
	Saved     bool    `json:"saved"`
	SavedName *string `json:"savedName"`
	RowCount  int     `json:"rowCount"`
	// DataRowCount counts the rows below the header, without blank and footer rows.
	DataRowCount int      `json:"dataRowCount"`
	Errors       []string `json:"errors"`
}

const (
	sampleRows  = 20
	previewRows = 50
)

var datePatterns = []struct {
	re     *regexp.Regexp
	format string
}{
	{regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`), "YYYY-MM-DD"},
	{regexp.MustCompile(`^\d{1,2}\.\d{1,2}\.\d{4}`), "DD.MM.YYYY"},
	{regexp.MustCompile(`^\d{1,2}\.\d{1,2}\.\d{2}$`), "DD.MM.YY"},
	{regexp.MustCompile(`^\d{1,2}/\d{1,2}/\d{4}`), "DD/MM/YYYY"},
	{regexp.MustCompile(`^\d{8}$`), "YYYYMMDD"},
}

func dateFormatOf(sample string) string {
	for _, p := range datePatterns {
		if p.re.MatchString(sample) {
			return p.format
		}
	}
	return ""
}

var plausibleDay = regexp.MustCompile(`^(19|20)\d\d(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])$`)

// isDate: eight digits only count when they name a plausible date.
func isDate(cell string) bool {
	format := dateFormatOf(cell)
	return format != "" && (format != "YYYYMMDD" || plausibleDay.MatchString(cell))
}

const space = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

var (
	// A number as exports write it: grouping marks, a sign or brackets, no currency.
	number = regexp.MustCompile(`^[-+(]?[\d.,'’ ]+\)?-?$`)
	// An amount that carries its currency or a debit or credit letter in the cell.
	numberWithUnit = regexp.MustCompile(`^(?:[A-Z]{3}|[€$£])?` + space + `*[-+(]?\d[\d.,'’ ]*[.,]\d{2}\)?-?` + space + `*(?:[A-Z]{3}|[€$£]|[SHCD])?$`)

	// Header words, lower case and without accents.
	balanceWord    = regexp.MustCompile(`saldo|solde|balance|kontost|^(bal|sld|sdo|stand|guthaben|disponible|disponibile|verfugbar|verfuegbar|available)$`)
	debitName      = regexp.MustCompile(`^(belastung(en)?|lastschrift(en)?|abbuchung(en)?|soll|ausgaben?|auszahlung(en)?|(zahlungs)?ausg(a|ae)nge?|debit(s|ed)?|dr|withdrawals?|expenses?|outflows?|out|money out|paid out|retraits?|depenses?|sorties?|addebit[oi]|dare|uscit[ae]|preliev[oi])$`)
	creditName     = regexp.MustCompile(`^(gutschrift(en)?|haben|einnahmen?|einzahlung(en)?|(zahlungs)?eing(a|ae)nge?|credit(s|ed)?|cr|deposits?|income|inflows?|in|money in|paid in|versements?|recettes?|entrees?|accredit[oi]|avere|entrat[ae]|versament[oi])$`)
	amountWord     = regexp.MustCompile(`amount|betrag|montant|importo|^(amt|btr|umsatz)$`)
	bareAmountWord = regexp.MustCompile(`^(amount|betrag|montant|importo|amt|btr)$`)
	fillerWord     = regexp.MustCompile(`^(in|en|de|du|des|a|au|votre|chf|fr|sfr|eur|usd|gbp)$`)
	directionWord  = regexp.MustCompile(`^(sens|segno|vorzeichen|richtung|direction|indicator)$`)
	billedWord     = regexp.MustCompile(`^(abrechnung|billing|billed|buchung|booked|gebucht|charged|settle)`)
	// Words that make a number something other than what was booked on the account.
	otherNumberWord = regexp.MustCompile(`^(original|origine|ursprung|fremd|foreign|etranger|ester[oa]|einzel|detail|gebuhr|gebuehr)|^(fx|fees?|spesen|frais|commissione?|tax|mwst|vat|tva|iva|rate|taux|tasso)$|kurs$`)
	identifierWord  = regexp.MustCompile(`^(nr|no|num|numero|number|id|ref|reference|referenz|riferimento|account|konto|compte|conto|iban|card|karte|carte|carta|bic|blz|clearing|code|plz|zip|qty|quantity|anzahl|menge|stuck|stueck|quantite|quantita)$|(nummer|nr)$`)
)

// marks are words a column may use to say money in or money out: in, out.
var marks = [][2]string{
	{"CRDT", "DBIT"},
	{"Credit", "Debit"},
	{"Crédit", "Débit"},
	{"CR", "DR"},
	{"C", "D"},
	{"Haben", "Soll"},
	{"H", "S"},
	{"Gutschrift", "Belastung"},
	{"Gutschrift", "Lastschrift"},
	{"Accredito", "Addebito"},
	{"Avere", "Dare"},
	{"Entrata", "Uscita"},
	{"Entrée", "Sortie"},
	{"Eingang", "Ausgang"},
	{"IN", "OUT"},
	{"+", "-"},
}

// Upper case words the importer knows without being told.
var (
	defaultCredit = []string{"CRDT", "CREDIT", "CR", "C"}
	defaultDebit  = []string{"DBIT", "DEBIT", "DR", "D"}
)

type column struct {
	index int
	name  string
	words []string
	// role is "balance", "debit", "credit", "amount" or "".
	role string
	// cells are those of the payment rows, in file order.
	cells []string
	// numeric: every filled cell is a number; also true for a column with none.
	numeric  bool
	dateLike bool
}

func isSet(cell string) bool   { return cell != "" }
func nonZero(cell string) bool { return strings.ContainsAny(cell, "123456789") }
func negative(cell string) bool {
	return (strings.HasPrefix(cell, "-") || strings.HasPrefix(cell, "(") || strings.HasSuffix(cell, "-")) && nonZero(cell)
}
func hasDigit(cell string) bool { return strings.ContainsAny(cell, "0123456789") }

func all(list []string, ok func(string) bool) bool {
	return !slices.ContainsFunc(list, func(s string) bool { return !ok(s) })
}

func filled(list []string) []string {
	var out []string
	for _, s := range list {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (c *column) hasWord(re *regexp.Regexp) bool { return slices.ContainsFunc(c.words, re.MatchString) }

func headerWords(name string) []string {
	decomposed := norm.NFD.String(js.Lower(name))
	stripped := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		return r
	}, decomposed)
	return strings.FieldsFunc(stripped, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

func roleOf(words []string) string {
	if slices.ContainsFunc(words, balanceWord.MatchString) {
		return "balance"
	}
	var core []string
	for _, w := range words {
		if fillerWord.MatchString(w) || bareAmountWord.MatchString(w) {
			continue
		}
		if cut, ok := strings.CutSuffix(w, "betrag"); ok {
			w = strings.TrimSuffix(cut, "s")
		}
		core = append(core, w)
	}
	for _, text := range []string{strings.Join(words, " "), strings.Join(core, " ")} {
		if debitName.MatchString(text) {
			return "debit"
		}
		if creditName.MatchString(text) {
			return "credit"
		}
	}
	if slices.ContainsFunc(words, amountWord.MatchString) {
		return "amount"
	}
	return ""
}

func cellAt(row []string, index int) string {
	if index < 0 || index >= len(row) {
		return ""
	}
	return row[index]
}

// paymentColumns are the columns under the first line, with the cells of the rows that are payments.
func paymentColumns(rows [][]string, detected []importers.DetectedColumn, dateIndex int) []*column {
	text := func(row []string, index int) string { return js.Trim(js.CollapseSpace(cellAt(row, index))) }
	var body, dated [][]string
	for i := 1; i < len(rows); i++ {
		if slices.ContainsFunc(rows[i], func(c string) bool { return js.Trim(c) != "" }) {
			body = append(body, rows[i])
		}
	}
	// Rows without a date are totals or notes.
	if dateIndex >= 0 {
		for _, row := range body {
			if isDate(text(row, dateIndex)) {
				dated = append(dated, row)
			}
		}
	}
	payments := body
	if len(dated) > 0 {
		payments = dated
	}
	out := make([]*column, len(detected))
	for i, d := range detected {
		cells := make([]string, len(payments))
		for j, row := range payments {
			cells[j] = text(row, d.Index)
		}
		full := filled(cells)
		words := headerWords(d.Name)
		out[i] = &column{
			index: d.Index, name: d.Name, words: words, role: roleOf(words), cells: cells,
			numeric:  all(full, func(c string) bool { return number.MatchString(c) && hasDigit(c) }),
			dateLike: len(full) > 0 && all(full, isDate),
		}
	}
	return out
}

func where(list []*column, keep func(*column) bool) []*column {
	var out []*column
	for _, c := range list {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

// namedAmount is the amount column by its name; nil when there is none or several could be it.
func namedAmount(columns []*column, currency string) *column {
	pool := where(columns, func(c *column) bool { return c.role == "amount" && !c.dateLike && !c.hasWord(otherNumberWord) })
	if numeric := where(pool, func(c *column) bool { return c.numeric }); len(numeric) > 0 {
		pool = numeric
	}
	if len(pool) == 0 {
		return nil
	}
	first := pool[0]
	if !slices.ContainsFunc(pool, func(c *column) bool { return !slices.Equal(c.cells, first.cells) }) {
		return first
	}
	preferences := []func(*column) bool{
		func(c *column) bool { return c.hasWord(billedWord) },
		func(c *column) bool {
			return all(c.words, func(w string) bool { return bareAmountWord.MatchString(w) || fillerWord.MatchString(w) })
		},
		func(c *column) bool { return slices.Contains(c.words, js.Lower(currency)) },
		func(c *column) bool { return all(c.cells, isSet) },
	}
	for _, preference := range preferences {
		if match := where(pool, preference); len(match) == 1 {
			return match[0]
		}
	}
	return nil
}

var (
	notDigitOrMark = regexp.MustCompile(`[^\d.,]`)
	plainAmount    = regexp.MustCompile(`^\d{1,12}(\.\d{1,3})?$`)
)

// thousandths is a cell to compare amounts with balances; false when it is not money.
func thousandths(cell, decimal string) (int64, bool) {
	grouping := ","
	if decimal == "," {
		grouping = "."
	}
	digits := strings.Replace(strings.ReplaceAll(notDigitOrMark.ReplaceAllString(cell, ""), grouping, ""), ",", ".", 1)
	if !plainAmount.MatchString(digits) {
		return 0, false
	}
	value, err := money.Parse(digits, 3)
	if err != nil {
		return 0, false
	}
	if negative(cell) {
		value = -value
	}
	return value, true
}

type amountValue struct {
	value int64
	ok    bool
}

func abs(v int64) int64 { return max(v, -v) }

// runsAs says whether balance moves from one filled row to the next by what
// amount adds up to in between, with the oldest or the newest payment first.
func runsAs(balance, amount []amountValue) bool {
	var rows []int
	for i, v := range balance {
		if v.ok {
			rows = append(rows, i)
		}
	}
	sum := func(from, to int) int64 {
		var total int64
		for _, v := range amount[from:to] {
			total += v.value
		}
		return abs(total)
	}
	links, oldestFirst, newestFirst := 0, 0, 0
	for k := 1; k < len(rows); k++ {
		a, b := rows[k-1], rows[k]
		change := abs(balance[b].value - balance[a].value)
		forward, backward := sum(a+1, b+1), sum(a, b)
		if change == 0 && forward == 0 && backward == 0 {
			continue
		}
		links++
		if change == forward {
			oldestFirst++
		}
		if change == backward {
			newestFirst++
		}
	}
	return links > 0 && float64(max(oldestFirst, newestFirst)) >= math.Ceil(float64(links)*0.8)
}

var wholeNumber = regexp.MustCompile(`^\d+$`)

// amountCandidates are the columns that could hold the amount: money under a
// name that says nothing (and lone, when given), without those that run as the
// balance of another column of money.
func amountCandidates(columns []*column, decimal string, lone *column) []*column {
	type money struct {
		column *column
		values []amountValue
	}
	var list []money
next:
	for _, c := range columns {
		// Plain whole numbers that are long, or named like one, are ids.
		ids := all(filled(c.cells), func(v string) bool {
			return wholeNumber.MatchString(v) && (len(v) >= 7 || c.hasWord(identifierWord))
		})
		if !c.numeric || c.dateLike || ids {
			continue
		}
		values := make([]amountValue, len(c.cells))
		for i, cell := range c.cells {
			v, ok := thousandths(cell, decimal)
			// Exchange rates and the like have more decimals than money.
			if !ok && cell != "" {
				continue next
			}
			values[i] = amountValue{v, ok}
		}
		list = append(list, money{c, values})
	}
	var out []*column
	for i, b := range list {
		if b.column != lone && (b.column.role != "" || b.column.hasWord(otherNumberWord)) {
			continue
		}
		explained := false
		for j, a := range list {
			if i != j && runsAs(b.values, a.values) && !runsAs(a.values, b.values) {
				explained = true
				break
			}
		}
		if !explained {
			out = append(out, b.column)
		}
	}
	return out
}

// unnamedAmount is the amount column of a file whose names do not say: the only
// candidate, filled on every payment.
func unnamedAmount(columns []*column, decimal string) *column {
	candidates := amountCandidates(columns, decimal, nil)
	if len(candidates) != 1 || !all(candidates[0].cells, isSet) {
		return nil
	}
	only := candidates[0]
	// Unsigned, next to a column with nothing in it: that may be its other half.
	if !slices.ContainsFunc(only.cells, negative) && slices.ContainsFunc(columns, func(c *column) bool {
		return c.name != "Column "+strconv.Itoa(c.index+1) && !slices.ContainsFunc(c.cells, isSet)
	}) {
		return nil
	}
	if slices.ContainsFunc(columns, func(c *column) bool {
		return !c.numeric && slices.ContainsFunc(c.cells, numberWithUnit.MatchString)
	}) {
		return nil
	}
	return only
}

type split struct{ credit, debit *column }

// splitColumns finds money out and money in as two columns. At most one of them
// holds a value per payment, and money in is never negative.
func splitColumns(columns []*column) (int, *split) {
	named := where(columns, func(c *column) bool {
		return (c.role == "debit" || c.role == "credit") && c.numeric && !c.dateLike && !c.hasWord(otherNumberWord)
	})
	debits := where(named, func(c *column) bool { return c.role == "debit" })
	credits := where(named, func(c *column) bool { return c.role == "credit" })
	var found split
	if len(debits) > 0 {
		found.debit = debits[0]
	}
	if len(credits) > 0 {
		found.credit = credits[0]
	}
	fits := len(debits) <= 1 && len(credits) <= 1 && !(found.credit != nil && slices.ContainsFunc(found.credit.cells, negative))
	if fits {
		switch {
		case found.credit != nil && found.debit != nil:
			for i, v := range found.credit.cells {
				if nonZero(v) && nonZero(found.debit.cells[i]) {
					fits = false
				}
			}
		// Alone, it must be filled on every payment: a gap means it has a partner.
		case found.credit != nil:
			fits = all(found.credit.cells, isSet)
		case found.debit != nil:
			fits = all(found.debit.cells, isSet)
		default:
			fits = false
		}
	}
	if !fits {
		return len(named), nil
	}
	return len(named), &found
}

type marker struct {
	column *column
	// credit and debit are set only when the file uses words the importer does
	// not know by itself.
	credit, debit []string
}

func markedIn(value string) *[2]string  { return marked(value, 0) }
func markedOut(value string) *[2]string { return marked(value, 1) }

func marked(value string, side int) *[2]string {
	for i := range marks {
		if js.Upper(marks[i][side]) == js.Upper(value) {
			return &marks[i]
		}
	}
	return nil
}

var (
	debitLetter  = regexp.MustCompile(`^[ds]$`)
	creditLetter = regexp.MustCompile(`^[ch]$`)
)

// findMarker is the column that says whether an amount is money in or money out,
// when the sign does not.
func findMarker(columns []*column, amount *column) *marker {
	signed := slices.ContainsFunc(amount.cells, negative)
	for _, c := range columns {
		if c == amount || c.numeric || !all(c.cells, isSet) {
			continue
		}
		var values []string
		seen := map[string]bool{}
		for _, v := range c.cells {
			if !seen[v] {
				seen[v] = true
				values = append(values, v)
			}
		}
		saysDirection := c.hasWord(directionWord) ||
			slices.ContainsFunc(c.words, func(w string) bool { return debitName.MatchString(w) || debitLetter.MatchString(w) }) &&
				slices.ContainsFunc(c.words, func(w string) bool { return creditName.MatchString(w) || creditLetter.MatchString(w) })
		if !all(values, func(v string) bool { return markedIn(v) != nil || markedOut(v) != nil }) {
			// The name is clear and the words are not: the preview asks for them.
			if saysDirection && len(values) <= 3 && !signed {
				return &marker{column: c}
			}
			continue
		}
		var credit, debit []string
		for _, v := range values {
			if markedIn(v) != nil {
				credit = append(credit, v)
			}
			if markedOut(v) != nil {
				debit = append(debit, v)
			}
		}
		bothSides := len(credit) > 0 && len(debit) > 0
		if !saysDirection && !bothSides && slices.ContainsFunc(values, func(v string) bool { return js.Len(v) < 3 }) {
			continue
		}
		// Signed amounts whose money out is already negative need no marker.
		plus, minus := 0, 0
		for i, v := range amount.cells {
			if markedOut(c.cells[i]) == nil {
				continue
			}
			if negative(v) {
				minus++
			} else if nonZero(v) {
				plus++
			}
		}
		if plus > 0 {
			if plus < minus {
				continue
			}
		} else if minus > 0 || signed {
			continue
		}
		known := func(list, words []string) bool {
			return all(list, func(v string) bool { return slices.Contains(words, js.Upper(v)) })
		}
		if known(credit, defaultCredit) && known(debit, defaultDebit) {
			return &marker{column: c}
		}
		if len(credit) == 0 {
			credit = []string{markedOut(debit[0])[0]}
		}
		if len(debit) == 0 {
			debit = []string{markedIn(credit[0])[1]}
		}
		return &marker{column: c, credit: credit, debit: debit}
	}
	return nil
}

// mostlyPositive says whether most filled cells of a column are amounts without a minus sign.
func mostlyPositive(rows [][]string, index int) bool {
	positive, minus := 0, 0
	for i := 1; i < len(rows); i++ {
		cell := js.Trim(cellAt(rows[i], index))
		if !hasDigit(cell) {
			continue
		}
		if strings.HasPrefix(cell, "-") || strings.HasPrefix(cell, "(") || strings.HasSuffix(cell, "-") {
			minus++
		} else {
			positive++
		}
	}
	return positive > minus
}

var (
	commaEnding      = regexp.MustCompile(`,\d{1,2}\)?-?$`)
	dottedThousands  = regexp.MustCompile(`\d\.\d{3}`)
	notDescription   = regexp.MustCompile(`date|datum|valuta|amount|betrag|credit|debit|saldo|balance`)
	descriptionName  = regexp.MustCompile(`descr|text|purpose|memo|details|verwendung|mitteilung`)
	currencyName     = regexp.MustCompile(`^(currency|w(ä|ae?)hrung|devise|monnaie|valuta|ccy)$`)
	currencySample   = regexp.MustCompile(`^[A-Za-z]{3}$`)
	counterpartyName = regexp.MustCompile(`merchant|counterparty|payee|h(ä|ae?)ndler|empf(ä|ae?)nger|auftraggeber|beg(ü|ue?)nstigte`)
)

// GuessProfile is a first guess: the first date-like column, then the amount as
// one column, one column with a money in/out marker, or a money out and money in
// pair. A running balance is never the amount. What cannot be told is left
// unset. Card statements list purchases as positive amounts, so for a credit
// card whose file is mostly positive the sign is inverted.
func GuessProfile(rows [][]string, currency, accountType string) jsonx.Object {
	columns := importers.DetectColumns(rows, 1, importers.DetectOptions{})
	dateIndex, dateName, dateFormat := -1, "", "YYYY-MM-DD"
	for _, c := range columns {
		if len(c.Samples) > 0 && dateFormatOf(c.Samples[0]) != "" {
			dateIndex, dateName, dateFormat = c.Index, c.Name, dateFormatOf(c.Samples[0])
			break
		}
	}
	payments := paymentColumns(rows, columns, dateIndex)
	numbers := where(payments, func(c *column) bool { return c.numeric && !c.dateLike })
	cellsOf := func(list []*column) []string {
		var out []string
		for _, c := range list {
			out = append(out, c.cells...)
		}
		return out
	}
	commaDecimals := func(cells []string) bool { return slices.ContainsFunc(cells, commaEnding.MatchString) }

	amount := namedAmount(payments, currency)
	decimal := "."
	withAmount := numbers
	if amount != nil {
		withAmount = append(slices.Clone(numbers), amount)
	}
	if commaDecimals(cellsOf(withAmount)) {
		decimal = ","
	}
	named, pair := splitColumns(payments)
	var both *split
	if pair != nil && pair.credit != nil && pair.debit != nil {
		both = pair
	}
	signedAmount := amount != nil && all(amount.cells, isSet) && slices.ContainsFunc(amount.cells, negative)
	var chosen *split
	if both != nil && !signedAmount {
		if amount == nil {
			chosen = both
		} else if slices.ContainsFunc(both.credit.cells, nonZero) || slices.ContainsFunc(both.debit.cells, nonZero) {
			// Both readings must say the same, or it is not clear which is meant.
			size := func(cell string) int64 {
				v, _ := thousandths(cell, decimal)
				return abs(v)
			}
			agrees := true
			for i, v := range amount.cells {
				if v != "" && size(v) != size(both.credit.cells[i])+size(both.debit.cells[i]) {
					agrees = false
					break
				}
			}
			if agrees {
				chosen = both
			} else {
				amount = nil
			}
		}
	}
	hasAmountName := slices.ContainsFunc(payments, func(c *column) bool { return c.role == "amount" && !c.hasWord(otherNumberWord) })
	if chosen == nil && !hasAmountName {
		var lone *column
		if pair != nil {
			if lone = pair.credit; lone == nil {
				lone = pair.debit
			}
		}
		if named == 0 {
			amount = unnamedAmount(payments, decimal)
		} else if both == nil && lone != nil {
			// Alone, it must be the only money in the file that a balance does not explain.
			if candidates := amountCandidates(payments, decimal, lone); len(candidates) == 1 && candidates[0] == lone {
				chosen = pair
			}
		}
	}
	// The importer finds a column by its name, so a second one of that name cannot be chosen.
	reachable := func(c *column) bool {
		return c != nil && slices.IndexFunc(payments, func(o *column) bool { return o.name == c.name }) == c.index
	}
	if chosen != nil {
		amount = nil
		if chosen.credit != nil && !reachable(chosen.credit) || chosen.debit != nil && !reachable(chosen.debit) {
			chosen = nil
		}
	} else if !reachable(amount) {
		amount = nil
	}
	var mark *marker
	if amount != nil {
		mark = findMarker(where(payments, reachable), amount)
	}
	var amountColumns []*column
	if amount != nil {
		amountColumns = append(amountColumns, amount)
	}
	var credit, debit *column
	if chosen != nil {
		credit, debit = chosen.credit, chosen.debit
		for _, c := range []*column{credit, debit} {
			if c != nil {
				amountColumns = append(amountColumns, c)
			}
		}
	}
	taken := []int{dateIndex}
	if mark != nil {
		taken = append(taken, mark.column.index)
	}
	for _, c := range amountColumns {
		taken = append(taken, c.index)
	}
	find := func(match func(importers.DetectedColumn) bool) *importers.DetectedColumn {
		for i := range columns {
			if !slices.Contains(taken, columns[i].Index) && match(columns[i]) {
				return &columns[i]
			}
		}
		return nil
	}
	description := find(func(c importers.DetectedColumn) bool {
		name := js.Lower(c.Name)
		return !notDescription.MatchString(name) && descriptionName.MatchString(name)
	})
	if description != nil {
		taken = append(taken, description.Index)
	}
	currencyColumn := find(func(c importers.DetectedColumn) bool {
		return currencyName.MatchString(js.Lower(js.Trim(c.Name))) && len(c.Samples) > 0 && all(c.Samples, currencySample.MatchString)
	})
	counterparty := find(func(c importers.DetectedColumn) bool {
		return (currencyColumn == nil || c.Index != currencyColumn.Index) && counterpartyName.MatchString(js.Lower(c.Name))
	})
	invertSign := accountType == "credit_card" && amount != nil && mark == nil && mostlyPositive(rows, amount.index)
	sampled := numbers
	if len(amountColumns) > 0 {
		sampled = amountColumns
	}
	samples := cellsOf(sampled)
	decimalComma := commaDecimals(samples)
	thousands := ""
	switch {
	case slices.ContainsFunc(samples, func(s string) bool { return strings.Contains(s, "'") }):
		thousands = "'"
	case decimalComma && slices.ContainsFunc(samples, dottedThousands.MatchString):
		thousands = "."
	}
	separator := "."
	if decimalComma {
		separator = ","
	}
	mode := "single"
	switch {
	case chosen != nil:
		mode = "split"
	case mark != nil:
		mode = "single_with_indicator"
	}

	cols := jsonx.Object{{Key: "bookingDate", Value: dateName}}
	add := func(key, name string) { cols = append(cols, jsonx.Member{Key: key, Value: name}) }
	if amount != nil {
		add("amount", amount.name)
	}
	if credit != nil {
		add("credit", credit.name)
	}
	if debit != nil {
		add("debit", debit.name)
	}
	if mark != nil {
		add("indicator", mark.column.name)
	}
	if description != nil {
		add("description", description.Name)
	}
	if currencyColumn != nil {
		add("currency", currencyColumn.Name)
	}
	if counterparty != nil {
		add("counterpartyName", counterparty.Name)
	}

	out := jsonx.Object{
		{Key: "delimiter", Value: "auto"},
		{Key: "encoding", Value: "auto"},
		{Key: "headerRow", Value: 1},
		{Key: "dateFormat", Value: dateFormat},
		{Key: "decimalSeparator", Value: separator},
		{Key: "thousandsSeparator", Value: thousands},
		{Key: "amountMode", Value: mode},
	}
	if invertSign {
		out = append(out, jsonx.Member{Key: "invertSign", Value: true})
	}
	if mark != nil && mark.credit != nil {
		out = append(out, jsonx.Member{Key: "indicatorCreditValues", Value: mark.credit},
			jsonx.Member{Key: "indicatorDebitValues", Value: mark.debit})
	}
	return append(out, jsonx.Member{Key: "defaultCurrency", Value: currency}, jsonx.Member{Key: "columns", Value: cols})
}

var issueLine = regexp.MustCompile(`(?s)^([A-Za-z0-9_.]+): (.*)$`)

// plainIssue rewrites "columns.amount: …" for a person who knows no field names.
func plainIssue(issue string) string {
	match := issueLine.FindStringSubmatch(issue)
	if match == nil {
		return issue
	}
	path, message := match[1], match[2]
	switch path {
	case "thousandsSeparator":
		return message
	case "defaultCurrency":
		return "Choose the currency of this file."
	case "columns":
		return "Choose the columns for the date and amount."
	}
	parts := strings.Split(path, ".")
	key := ""
	if len(parts) > 1 {
		key = parts[1]
	}
	words, known := importers.ColumnWords[key]
	if parts[0] != "columns" || !known {
		return "Some settings for reading this file are not valid. Check them under Advanced."
	}
	switch {
	case strings.Contains(message, "by name"):
		return "This file is read without column names, so choose the column for " + words + " by its position."
	case strings.Contains(message, "together"):
		return "Choose both the original amount and the original currency, or neither."
	case strings.Contains(message, "and/or"):
		return "Choose a column for money in or money out."
	}
	return "Choose a column for " + words + "."
}

func pick(options []string, value any) string {
	if s, ok := value.(string); ok && slices.Contains(options, s) {
		return s
	}
	return "auto"
}

func integer(value any) (int, bool) {
	f, ok := value.(float64)
	if !ok || math.Trunc(f) != f {
		return 0, false
	}
	const limit = 1 << 40
	return int(max(-limit, min(f, limit))), true
}

// GetMappingContext returns the detected columns, raw sample rows and a preview
// of the draft or saved profile. draft is untrusted input, nil when none was
// given; an invalid one yields no profile, no preview and errors.
func GetMappingContext(ctx context.Context, userID, pendingID string, draft json.RawMessage) (*MappingContext, error) {
	meta, err := GetPendingMeta(ctx, userID, pendingID)
	if err != nil {
		return nil, err
	}
	readBytes := func() ([]byte, error) {
		file, err := ReadPending(ctx, userID, pendingID)
		return file.Bytes, err
	}
	if IsStatementFormat(meta.Format) {
		return nil, errs.ForField(errs.Invalid, "Statement files (camt, MT940) need no column mapping.", "profile")
	}
	account, err := ledger.GetAccount(ctx, userID, meta.AccountID, "")
	if err != nil {
		return nil, err
	}
	saved, err := GetCsvProfile(ctx, userID, account.ID)
	if err != nil {
		return nil, err
	}

	problems := []string{}
	var given map[string]any
	if draft != nil {
		var value any
		if err := json.Unmarshal(draft, &value); err == nil {
			given, _ = value.(map[string]any)
		}
		if given == nil {
			problems = append(problems, "The profile must be an object.")
		}
	}
	var source map[string]any
	var sourceJSON json.RawMessage
	switch {
	case given != nil:
		source, sourceJSON = given, draft
	case saved != nil:
		sourceJSON = jsonx.Marshal(saved.Profile)
		if err := json.Unmarshal(sourceJSON, &source); err != nil {
			return nil, err
		}
	}

	delimiter := pick(importers.Delimiters, source["delimiter"])
	encoding := pick(importers.Encodings, source["encoding"])
	decimal := "."
	if source["decimalSeparator"] == "," {
		decimal = ","
	}

	var rows [][]string
	if meta.Format == "xlsx" {
		rows, err = Cached(meta, "xlsx:"+decimal, func() ([][]string, error) {
			data, err := readBytes()
			if err != nil {
				return nil, err
			}
			return importers.ReadXlsx(data, importers.XlsxOptions{DecimalSeparator: decimal})
		})
	} else {
		rows, err = Cached(meta, "csv:"+delimiter+":"+encoding, func() ([][]string, error) {
			data, err := readBytes()
			if err != nil {
				return nil, err
			}
			return importers.ReadCsv(data, importers.CsvOptions{Delimiter: delimiter, Encoding: encoding})
		})
	}
	var format *importers.FormatError
	if err != nil {
		if !errors.As(err, &format) {
			return nil, err
		}
		problems = append(problems, format.Message)
		rows = nil
	}
	if rows == nil {
		rows = [][]string{}
	}

	out := &MappingContext{
		PendingID: meta.ID, FileName: meta.FileName, Format: meta.Format,
		Account: MappingAccount{ID: account.ID, Name: account.Name, Currency: account.Currency},
		Preview: []importers.PreviewRow{}, Draft: sourceJSON,
		Saved: given == nil && saved != nil, RowCount: len(rows),
	}
	if saved != nil {
		out.SavedName = &saved.Name
	}
	if source == nil {
		guess := GuessProfile(rows, account.Currency, account.Type)
		out.Draft, sourceJSON = guess, jsonx.Marshal(guess)
	}

	if len(problems) == 0 {
		profile, err := importers.ParseMappingProfile(sourceJSON)
		var invalid *importers.ProfileError
		switch {
		case err == nil:
			preview, err := importers.PreviewTabular(rows, profile, importers.PreviewOptions{Limit: new(previewRows)})
			if err == nil {
				out.Preview, out.Profile = preview, &profile
			} else if errors.As(err, &format) {
				problems = append(problems, format.Message)
			} else {
				return nil, err
			}
		case !errors.As(err, &invalid):
			return nil, err
		case source != nil:
			for _, line := range invalid.Lines() {
				if text := plainIssue(line); !slices.Contains(problems, text) {
					problems = append(problems, text)
				}
			}
		}
	}

	headerRow, ok := integer(source["headerRow"])
	if !ok {
		headerRow = 1
	}
	headerRow = max(0, headerRow)
	footer, _ := integer(source["skipFooterRows"])
	out.Detected = importers.DetectColumns(rows, headerRow, importers.DetectOptions{})
	out.SampleRows = rows[:min(len(rows), sampleRows)]
	out.DataRowCount = importers.CountDataRows(rows, headerRow, max(0, footer))
	out.Errors = problems
	return out, nil
}
