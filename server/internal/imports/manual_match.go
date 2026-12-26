package imports

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/reference"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// Which rows of a statement are payments the user already added by hand (or an
// app logged for them).

// Statement and typed date may lie this far apart when nothing else ties the two together.
const unrelatedWindowDays = 3

type paymentText struct {
	BookingDate      string  `json:"bookingDate"`
	Amount           int64   `json:"amount"`
	CounterpartyName *string `json:"counterpartyName"`
	CounterpartyIban *string `json:"counterpartyIban"`
	Description      *string `json:"description"`
	Reference        *string `json:"reference"`
}

type StatementRow struct {
	paymentText
	Key       string  `json:"key"`
	ValueDate *string `json:"valueDate"`
}

type ManualRow struct {
	paymentText
	ID string `json:"id"`
}

type pair struct {
	row    *StatementRow
	manual *ManualRow
	// likeness is how much ties the two together: shared words, or infinite for
	// the same reference or IBAN.
	likeness float64
	distance int
}

// Company forms and card boilerplate, on top of the words common in transfers.
var commonWords = jsonx.NewSet(
	"gmbh", "sagl", "sarl", "ltd", "inc", "und", "the", "and", "der", "die", "das", "les", "des", "von", "vom",
	"card", "karte", "carte", "carta", "uberweisung", "kauf", "einkauf", "achat", "acquisto", "purchase",
	"kartenzahlung", "debitkarte", "kreditkarte", "visa", "mastercard", "maestro", "twint", "apple", "google", "pay",
)

var (
	shortNumber = regexp.MustCompile(`^\d+$`)
	umlaut      = regexp.MustCompile(`([aou])e`)
)

// NameWords are the telling words of the texts: lower case, without accents, and
// with ae/oe/ue read as the umlaut a bank could not print.
func NameWords(texts ...*string) jsonx.Set {
	out := jsonx.Set{}
	var given []string
	for _, t := range texts {
		if t != nil {
			given = append(given, *t)
		}
	}
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) || r == '\'' || r == '’' {
			return -1
		}
		return r
	}, norm.NFD.String(strings.Join(given, " ")))
	plain = strings.ReplaceAll(js.Lower(plain), "ß", "ss")
	separator := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }
	for _, word := range strings.FieldsFunc(plain, separator) {
		// Short numbers are branches, terminals and card endings.
		if n := js.Len(word); n < 3 || (n < 6 && shortNumber.MatchString(word)) {
			continue
		}
		if transfers.GenericWord(word) || commonWords.Has(word) {
			continue
		}
		out.Add(umlaut.ReplaceAllString(word, "$1"))
	}
	return out
}

// Banks cut and join names ("COOPPRONTO", "MCDONALDS"), so a longer word may contain the other.
func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	short, long := a, b
	if js.Len(a) >= js.Len(b) {
		short, long = b, a
	}
	return js.Len(short) >= 4 && strings.Contains(long, short)
}

func sharedWords(a, b jsonx.Set) int {
	n := 0
	for word := range a {
		for other := range b {
			if sameWord(word, other) {
				n++
				break
			}
		}
	}
	return n
}

func structured(ref string) bool { return reference.ValidQRR(ref) || reference.ValidSCOR(ref) }

// likenessOf is false when an IBAN or a structured reference shows they are different payments.
func likenessOf(row *StatementRow, rowWords jsonx.Set, manual *ManualRow, manualWords jsonx.Set) (float64, bool) {
	if row.Reference != nil && manual.Reference != nil {
		if reference.Normalize(*row.Reference) == reference.Normalize(*manual.Reference) {
			return math.Inf(1), true
		}
		if structured(*row.Reference) && structured(*manual.Reference) {
			return 0, false
		}
	}
	if row.CounterpartyIban != nil && manual.CounterpartyIban != nil {
		if iban.Normalize(*row.CounterpartyIban) == iban.Normalize(*manual.CounterpartyIban) {
			return math.Inf(1), true
		}
		return 0, false
	}
	return float64(sharedWords(manualWords, rowWords)), true
}

func daysApart(a, b string) int {
	d := dates.Between(a, b)
	return max(d, -d)
}

func possiblePairs(rows []StatementRow, manuals []ManualRow) []*pair {
	type entry struct {
		manual *ManualRow
		words  jsonx.Set
	}
	byAmount := map[int64][]entry{}
	for i := range manuals {
		m := &manuals[i]
		byAmount[m.Amount] = append(byAmount[m.Amount], entry{m, NameWords(m.CounterpartyName, m.Description)})
	}
	var pairs []*pair
	for i := range rows {
		row := &rows[i]
		candidates := byAmount[row.Amount]
		if len(candidates) == 0 {
			continue
		}
		rowWords := NameWords(row.CounterpartyName, row.Description)
		for _, c := range candidates {
			// A card payment is booked days later; its value date is often the day in the shop.
			distance := daysApart(row.BookingDate, c.manual.BookingDate)
			if row.ValueDate != nil {
				distance = min(distance, daysApart(*row.ValueDate, c.manual.BookingDate))
			}
			if distance > transfers.LinkWindowDays {
				continue
			}
			likeness, possible := likenessOf(row, rowWords, c.manual, c.words)
			if !possible || (likeness == 0 && distance > unrelatedWindowDays) {
				continue
			}
			pairs = append(pairs, &pair{row, c.manual, likeness, distance})
		}
	}
	return pairs
}

func byMatch(a, b *pair) int {
	return cmp.Or(
		cmp.Compare(b.likeness, a.likeness),
		cmp.Compare(a.distance, b.distance),
		js.Compare(a.manual.BookingDate, b.manual.BookingDate),
		js.Compare(a.row.Key, b.row.Key),
		js.Compare(a.manual.ID, b.manual.ID),
	)
}

// MatchManual maps a row key to the id of the payment added by hand that the row
// stands for: the same amount within a few days, one to one. Shared words, the
// same IBAN or the same reference decide first, then the closest date. Names may
// differ entirely (a brand and the company behind it, "Lunch" and a restaurant);
// such a pair has to be closer in time.
func MatchManual(rows []StatementRow, manuals []ManualRow) map[string]string {
	pairs := possiblePairs(rows, manuals)
	slices.SortStableFunc(pairs, byMatch)
	byManual := map[string]*pair{}
	byRow := map[string]*pair{}
	take := func(p *pair) {
		byManual[p.manual.ID] = p
		byRow[p.row.Key] = p
	}
	options := map[string][]*pair{}
	var order []string
	for _, p := range pairs {
		if options[p.manual.ID] == nil {
			order = append(order, p.manual.ID)
		}
		options[p.manual.ID] = append(options[p.manual.ID], p)
		if byManual[p.manual.ID] == nil && byRow[p.row.Key] == nil {
			take(p)
		}
	}

	// A run of equal payments, such as a coffee every day that is booked two days
	// later, pairs up by date and leaves some at both ends. Moving the others
	// along makes room for them, but never to a row that fits them less well.
	var place func(manualID string, minLikeness float64, tried jsonx.Set) bool
	place = func(manualID string, minLikeness float64, tried jsonx.Set) bool {
		for _, p := range options[manualID] {
			if p.likeness < minLikeness || tried.Has(p.row.Key) {
				continue
			}
			tried.Add(p.row.Key)
			holder := byRow[p.row.Key]
			if holder == nil || place(holder.manual.ID, holder.likeness, tried) {
				take(p)
				return true
			}
		}
		return false
	}
	for _, id := range order {
		if byManual[id] == nil {
			place(id, 0, jsonx.Set{})
		}
	}
	out := make(map[string]string, len(byRow))
	for key, p := range byRow {
		out[key] = p.manual.ID
	}
	return out
}
