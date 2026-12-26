package transfers

// Pure transfer linking: given rows to look at, the rows that could be their
// counterpart and the user's accounts, decide which pairs to link and which
// counter-transactions to create. No database access.

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

// LinkWindowDays: a pair or mirror is looked for within this many days of the
// source's booking date.
const LinkWindowDays = 5

type PlanAccount struct {
	ID       string `db:"id" json:"id"`
	Name     string `db:"name" json:"name"`
	Currency string `db:"currency" json:"currency"`
	Type     string `db:"type" json:"type"`
	// IBAN is normalized; nil when the account has none.
	IBAN *string `db:"iban" json:"iban"`
	// TopUpIBAN is the normalized IBAN the account is topped up through when it
	// has none of its own (an e-money or card account). Nil for pillar 3a
	// accounts: their deposit IBAN is shared by many customers and payments go
	// by reference.
	TopUpIBAN         *string `db:"-" json:"topUpIban"`
	OpeningDate       *string `db:"opening_date" json:"openingDate"`
	FillFromTransfers bool    `db:"fill_from_transfers" json:"fillFromTransfers"`
	HasPortfolios     bool    `db:"-" json:"hasPortfolios"`
	Archived          bool    `db:"archived" json:"archived"`
}

type PlanTransaction struct {
	ID               string  `db:"id" json:"id"`
	AccountID        string  `db:"account_id" json:"accountId"`
	Source           string  `db:"source" json:"source"`
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	ValueDate        *string `db:"value_date" json:"valueDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	OriginalAmount   *int64  `db:"original_amount" json:"originalAmount"`
	OriginalCurrency *string `db:"original_currency" json:"originalCurrency"`
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	Description      *string `db:"description" json:"description"`
	Reference        *string `db:"reference" json:"reference"`
	ReferenceType    *string `db:"reference_type" json:"referenceType"`
}

type PlannedMirror struct {
	AccountID        string  `json:"accountId"`
	BookingDate      string  `json:"bookingDate"`
	ValueDate        *string `json:"valueDate"`
	Amount           int64   `json:"amount"`
	Currency         string  `json:"currency"`
	CounterpartyName string  `json:"counterpartyName"`
	CounterpartyIBAN *string `json:"counterpartyIban"`
	Description      *string `json:"description"`
	Reference        *string `json:"reference"`
	ReferenceType    *string `json:"referenceType"`
}

// Kinds of planned links.
const (
	KindPair        = "pair"
	KindMirror      = "mirror"
	KindNeedsAmount = "needs_amount"
)

type PlannedLink struct {
	Kind        string         `json:"kind"`
	SourceID    string         `json:"sourceId"`
	CandidateID *string        `json:"candidateId,omitempty"`
	Mirror      *PlannedMirror `json:"mirror,omitempty"`
	// OutTransactionID is the debited account's side.
	OutTransactionID *string `json:"outTransactionId"`
	InTransactionID  *string `json:"inTransactionId"`
	FromAccountID    string  `json:"fromAccountId"`
	ToAccountID      string  `json:"toAccountId"`
}

type PlanInput struct {
	// Sources are the rows to look at, in any order. Mirrors and rows in Taken are skipped.
	Sources []PlanTransaction
	// Candidates may be paired with a source (on any account).
	Candidates []PlanTransaction
	Accounts   []PlanAccount
	// Taken are the ids of rows that already have a linked or dismissed transfers row.
	Taken jsonx.Set
	// Pending are the ids of rows that wait for the amount of the other side (a
	// needs_amount row). They may still pair with a real counterpart that shows up later.
	Pending jsonx.Set
}

func abs(n int64) int64 { return max(n, -n) }

func daysApart(a, b string) int {
	d := dates.Between(a, b)
	return max(d, -d)
}

func ShiftDate(date string, days int) string { return dates.AddDays(date, days) }

// normalized is the normalized IBAN, "" for none.
func normalized(v *string) string {
	if v == nil {
		return ""
	}
	return iban.Normalize(*v)
}

// ibansOf are the IBANs a payment to this account can name: its own and its top-up IBAN.
func ibansOf(a PlanAccount) []string {
	var out []string
	if a.IBAN != nil && *a.IBAN != "" {
		out = append(out, *a.IBAN)
	}
	if a.TopUpIBAN != nil && *a.TopUpIBAN != "" && (a.IBAN == nil || *a.TopUpIBAN != *a.IBAN) {
		out = append(out, *a.TopUpIBAN)
	}
	return out
}

// accountsByIBAN keys accounts by normalized IBAN: their own, and the one they
// are topped up through. An account's own IBAN wins over a top-up IBAN, and a
// top-up IBAN two accounts share names neither. Accounts without either are not
// addressable.
func accountsByIBAN(accounts []PlanAccount) map[string]*PlanAccount {
	out := map[string]*PlanAccount{}
	for i, a := range accounts {
		if a.IBAN != nil && *a.IBAN != "" {
			out[*a.IBAN] = &accounts[i]
		}
	}
	topUps := map[string]*PlanAccount{}
	for i, a := range accounts {
		if a.TopUpIBAN == nil || *a.TopUpIBAN == "" || out[*a.TopUpIBAN] != nil {
			continue
		}
		if _, shared := topUps[*a.TopUpIBAN]; shared {
			topUps[*a.TopUpIBAN] = nil
		} else {
			topUps[*a.TopUpIBAN] = &accounts[i]
		}
	}
	for v, a := range topUps {
		if a != nil {
			out[v] = a
		}
	}
	return out
}

func accountByID(accounts []PlanAccount, id string) *PlanAccount {
	for i := range accounts {
		if accounts[i].ID == id {
			return &accounts[i]
		}
	}
	return nil
}

func sign(n int64) int64 { return int64(cmp.Compare(n, 0)) }

// CounterAmount is the amount the counter-side books, in target's currency,
// with the sign of the counter-side (opposite to the source). Nil when it is
// unknown: the accounts differ in currency and the statement carries no
// counter-amount.
func CounterAmount(source PlanTransaction, target PlanAccount) *int64 {
	direction := -sign(source.Amount)
	if direction == 0 {
		return nil
	}
	if source.Currency == target.Currency {
		v := direction * abs(source.Amount)
		return &v
	}
	if source.OriginalCurrency != nil && *source.OriginalCurrency == target.Currency &&
		source.OriginalAmount != nil && *source.OriginalAmount != 0 {
		v := direction * abs(*source.OriginalAmount)
		return &v
	}
	return nil
}

func sameSize(expected *int64, amount int64) bool {
	return expected != nil && abs(*expected) == abs(amount)
}

// counterpartMatches: whether a row on the other side of source can be its
// counterpart, apart from the date. The amounts agree when the source's
// counter-amount (its own or its original amount in the target's currency)
// equals the candidate's, or when the candidate's original amount in the
// source's currency equals the source's: whichever side carries the foreign
// amount, the pair is found.
func counterpartMatches(source PlanTransaction, sourceAccount, target PlanAccount, candidate PlanTransaction) bool {
	if candidate.AccountID != target.ID || sign(candidate.Amount) != -sign(source.Amount) {
		return false
	}
	if !sameSize(CounterAmount(source, target), candidate.Amount) && !sameSize(CounterAmount(candidate, sourceAccount), source.Amount) {
		return false
	}
	// A counterparty that names someone else is a different payment. Only an
	// account with an IBAN of its own can tell: one that is topped up through a
	// provider's IBAN may be paid out from yet another.
	return candidate.CounterpartyIBAN == nil || sourceAccount.IBAN == nil ||
		slices.Contains(ibansOf(sourceAccount), iban.Normalize(*candidate.CounterpartyIBAN))
}

// namesOrSilent: whether v is absent or names account: a row that names someone
// else is a different payment.
func namesOrSilent(v *string, account PlanAccount) bool {
	return v == nil || slices.Contains(ibansOf(account), iban.Normalize(*v))
}

// PairIsConsistent: whether two booked rows on different accounts still look
// like the two sides of one transfer, e.g. after one of them was edited:
// opposite signs, within the window, agreeing amounts and no counterparty IBAN
// naming another account. Rows in different currencies with no original amount
// cannot be compared and count as agreeing.
func PairIsConsistent(a PlanTransaction, aAccount PlanAccount, b PlanTransaction, bAccount PlanAccount) bool {
	if aAccount.ID == bAccount.ID || a.Amount == 0 || sign(a.Amount) != -sign(b.Amount) ||
		daysApart(a.BookingDate, b.BookingDate) > LinkWindowDays {
		return false
	}
	forward := CounterAmount(a, bAccount)
	backward := CounterAmount(b, aAccount)
	// A hand-resolved or taken-over foreign-currency pair carries no original
	// amount on either side: nothing to compare, so the other checks decide.
	unknown := aAccount.Currency != bAccount.Currency && forward == nil && backward == nil
	return (unknown || sameSize(forward, b.Amount) || sameSize(backward, a.Amount)) &&
		namesOrSilent(a.CounterpartyIBAN, bAccount) &&
		namesOrSilent(b.CounterpartyIBAN, aAccount)
}

// manualLinkIsConsistent: whether a link the user made by hand can stand after
// an edit: the rows still have opposite signs and neither names a different
// account of the user.
func manualLinkIsConsistent(a PlanTransaction, aAccount PlanAccount, b PlanTransaction, bAccount PlanAccount, accounts []PlanAccount) bool {
	if a.Amount == 0 || sign(a.Amount) != -sign(b.Amount) {
		return false
	}
	byIBAN := accountsByIBAN(accounts)
	fine := func(v *string, peer PlanAccount) bool {
		if v == nil {
			return true
		}
		owner := byIBAN[iban.Normalize(*v)]
		return owner == nil || owner.ID == peer.ID
	}
	return fine(a.CounterpartyIBAN, bAccount) && fine(b.CounterpartyIBAN, aAccount)
}

func canMirrorOnto(target PlanAccount, bookingDate string) bool {
	return target.FillFromTransfers && !target.Archived && target.Type != "pillar_3a" && !target.HasPortfolios &&
		(target.OpeningDate == nil || bookingDate >= *target.OpeningDate)
}

// sided fills in the two sides of a link from the source's direction.
func sided(link PlannedLink, source PlanTransaction, counterID *string, sourceAccountID, targetAccountID string) PlannedLink {
	id := source.ID
	link.SourceID = id
	if source.Amount < 0 {
		link.OutTransactionID, link.InTransactionID = &id, counterID
		link.FromAccountID, link.ToAccountID = sourceAccountID, targetAccountID
	} else {
		link.OutTransactionID, link.InTransactionID = counterID, &id
		link.FromAccountID, link.ToAccountID = targetAccountID, sourceAccountID
	}
	return link
}

type candidateKey struct {
	account string
	amount  int64
}

// indexCandidates keys the candidates of each account by the absolute amounts
// they can be found under (booked and original).
func indexCandidates(candidates []PlanTransaction) map[candidateKey][]PlanTransaction {
	index := map[candidateKey][]PlanTransaction{}
	for _, c := range candidates {
		if c.Source == "mirror" {
			continue
		}
		add := func(amount int64) {
			k := candidateKey{c.AccountID, amount}
			index[k] = append(index[k], c)
		}
		add(abs(c.Amount))
		if c.OriginalAmount != nil && c.OriginalCurrency != nil && abs(*c.OriginalAmount) != abs(c.Amount) {
			add(abs(*c.OriginalAmount))
		}
	}
	return index
}

func candidatesFor(index map[candidateKey][]PlanTransaction, source PlanTransaction, targetID string) []PlanTransaction {
	amounts := []int64{abs(source.Amount)}
	if source.OriginalAmount != nil && abs(*source.OriginalAmount) != amounts[0] {
		amounts = append(amounts, abs(*source.OriginalAmount))
	}
	var found []PlanTransaction
	seen := jsonx.Set{}
	for _, amount := range amounts {
		for _, c := range index[candidateKey{targetID, amount}] {
			if !seen.Has(c.ID) {
				seen.Add(c.ID)
				found = append(found, c)
			}
		}
	}
	return found
}

type pairOption struct {
	source    PlanTransaction
	candidate PlanTransaction
	distance  int
}

// PlanLinks takes every source row whose counterparty IBAN belongs to another
// account of the user and that has no linked or dismissed transfers row yet and
//  1. pairs it with the unique closest opposite row on that account, or
//  2. when that account is filled from transfers, mirrors it there (or asks for
//     the received amount when the currencies differ and none is known).
//
// Pairs are assigned globally, closest dates first, so a row goes to the source
// nearest to it. An ambiguous pair is skipped entirely so the user can link it
// by hand; a row is never used twice. Rows in Pending already wait for an
// amount: they may pair, but are not asked about again.
func PlanLinks(input PlanInput) []PlannedLink {
	byIBAN := accountsByIBAN(input.Accounts)
	used := jsonx.Set{}
	for id := range input.Taken {
		used.Add(id)
	}
	index := indexCandidates(input.Candidates)

	sources := slices.Clone(input.Sources)
	slices.SortStableFunc(sources, func(a, b PlanTransaction) int {
		return cmp.Or(js.Compare(a.BookingDate, b.BookingDate), js.Compare(a.ID, b.ID))
	})
	order := map[string]int{}
	for i, s := range sources {
		order[s.ID] = i
	}
	homes := map[string]*PlanAccount{}
	targets := map[string]*PlanAccount{}
	var options []pairOption
	optionsOf := map[string][]pairOption{}
	for _, source := range sources {
		if source.Source == "mirror" || used.Has(source.ID) || source.Amount == 0 || source.CounterpartyIBAN == nil {
			continue
		}
		target := byIBAN[iban.Normalize(*source.CounterpartyIBAN)]
		home := accountByID(input.Accounts, source.AccountID)
		if target == nil || home == nil || target.ID == home.ID {
			continue
		}
		homes[source.ID], targets[source.ID] = home, target
		var own []pairOption
		for _, c := range candidatesFor(index, source, target.ID) {
			if used.Has(c.ID) || !counterpartMatches(source, *home, *target, c) {
				continue
			}
			if distance := daysApart(source.BookingDate, c.BookingDate); distance <= LinkWindowDays {
				own = append(own, pairOption{source, c, distance})
			}
		}
		optionsOf[source.ID] = own
		options = append(options, own...)
	}

	slices.SortStableFunc(options, func(a, b pairOption) int {
		return cmp.Or(cmp.Compare(a.distance, b.distance), cmp.Compare(order[a.source.ID], order[b.source.ID]),
			js.Compare(a.candidate.ID, b.candidate.ID))
	})
	links := map[string]PlannedLink{}
	skipped := jsonx.Set{}
	for _, o := range options {
		source, candidate := o.source, o.candidate
		if _, linked := links[source.ID]; linked || skipped.Has(source.ID) || used.Has(source.ID) || used.Has(candidate.ID) {
			continue
		}
		rival := slices.ContainsFunc(optionsOf[source.ID], func(x pairOption) bool {
			return x.distance == o.distance && x.candidate.ID != candidate.ID && !used.Has(x.candidate.ID)
		})
		if rival {
			skipped.Add(source.ID)
			continue
		}
		used.Add(source.ID)
		used.Add(candidate.ID)
		id := candidate.ID
		links[source.ID] = sided(PlannedLink{Kind: KindPair, CandidateID: &id}, source, &id, homes[source.ID].ID, targets[source.ID].ID)
	}

	out := []PlannedLink{}
	for _, source := range sources {
		if pair, ok := links[source.ID]; ok {
			out = append(out, pair)
			continue
		}
		home, target := homes[source.ID], targets[source.ID]
		if home == nil || target == nil || used.Has(source.ID) || skipped.Has(source.ID) || !canMirrorOnto(*target, source.BookingDate) {
			continue
		}
		amount := CounterAmount(source, *target)
		used.Add(source.ID)
		if amount == nil {
			if !input.Pending.Has(source.ID) {
				out = append(out, sided(PlannedLink{Kind: KindNeedsAmount}, source, nil, home.ID, target.ID))
			}
			continue
		}
		mirror := &PlannedMirror{
			AccountID:        target.ID,
			BookingDate:      source.BookingDate,
			ValueDate:        source.ValueDate,
			Amount:           *amount,
			Currency:         target.Currency,
			CounterpartyName: home.Name,
			CounterpartyIBAN: home.IBAN,
			Description:      source.Description,
			Reference:        source.Reference,
			ReferenceType:    source.ReferenceType,
		}
		out = append(out, sided(PlannedLink{Kind: KindMirror, Mirror: mirror}, source, nil, home.ID, target.ID))
	}
	return out
}

type MirrorRow struct {
	ID          string `db:"id" json:"id"`
	BookingDate string `db:"booking_date" json:"bookingDate"`
	Amount      int64  `db:"amount" json:"amount"`
	// CounterpartyIBAN is that of the account the mirror was created from.
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	// Reference and Description are copied from the source row.
	Reference   *string `db:"reference" json:"reference"`
	Description *string `db:"description" json:"description"`
}

type IncomingRow struct {
	Key              string  `json:"key"`
	BookingDate      string  `json:"bookingDate"`
	Amount           int64   `json:"amount"`
	CounterpartyIBAN *string `json:"counterpartyIban"`
	Reference        *string `json:"reference"`
	Description      *string `json:"description"`
}

// genericWords are too common in transfer texts to tell two payments apart.
var genericWords = jsonx.NewSet(
	"transfer", "payment", "zahlung", "ueberweisung", "überweisung", "gutschrift", "belastung",
	"dauerauftrag", "standing", "order", "from", "virement", "bonifico", "credit", "debit",
)

var digitsOnly = regexp.MustCompile(`^\d+$`)

func significantWords(text *string) jsonx.Set {
	out := jsonx.Set{}
	if text == nil {
		return out
	}
	separator := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }
	for _, word := range strings.FieldsFunc(js.Lower(*text), separator) {
		if js.Len(word) < 4 || genericWords.Has(word) || (digitsOnly.MatchString(word) && len(word) < 6) {
			continue
		}
		out.Add(word)
	}
	return out
}

func normalizedReference(r *string) string {
	if r == nil {
		return ""
	}
	return reference.Normalize(*r)
}

// sharesSignal: the row and the mirror carry the same reference or share a significant word.
func sharesSignal(row IncomingRow, mirror MirrorRow) bool {
	if r := normalizedReference(row.Reference); r != "" && r == normalizedReference(mirror.Reference) {
		return true
	}
	words := significantWords(row.Description)
	for word := range significantWords(mirror.Description) {
		if words.Has(word) {
			return true
		}
	}
	return false
}

// MatchMirrors decides which real rows take over which mirrors: same amount,
// within the window, and a counterparty that is the mirror's source account.
// Only a row and mirror that both name the same IBAN match outright. Any other
// row (no IBAN, or the mirror has none) only counts when it is the single match
// for that mirror (exact matches count as competition), and it carries the same
// reference or shares a significant description word with it.
// Closest dates are matched first; a mirror is used once. Returns row key -> mirror id.
func MatchMirrors(rows []IncomingRow, mirrors []MirrorRow) map[string]string {
	type pair struct {
		row      IncomingRow
		mirror   MirrorRow
		distance int
		exact    bool
	}
	var pairs []pair
	perMirror := map[string]int{}
	perRow := map[string]int{}
	for _, row := range rows {
		for _, mirror := range mirrors {
			if row.Amount != mirror.Amount {
				continue
			}
			distance := daysApart(row.BookingDate, mirror.BookingDate)
			if distance > LinkWindowDays {
				continue
			}
			rowIBAN, mirrorIBAN := normalized(row.CounterpartyIBAN), normalized(mirror.CounterpartyIBAN)
			both := row.CounterpartyIBAN != nil && mirror.CounterpartyIBAN != nil
			if both && rowIBAN != mirrorIBAN {
				continue
			}
			pairs = append(pairs, pair{row, mirror, distance, both})
			perMirror[mirror.ID]++
			perRow[row.Key]++
		}
	}
	eligible := slices.DeleteFunc(pairs, func(p pair) bool {
		return !p.exact && (perMirror[p.mirror.ID] != 1 || perRow[p.row.Key] != 1 || !sharesSignal(p.row, p.mirror))
	})
	slices.SortStableFunc(eligible, func(a, b pair) int {
		return cmp.Or(cmp.Compare(a.distance, b.distance), js.Compare(a.row.Key, b.row.Key), js.Compare(a.mirror.ID, b.mirror.ID))
	})
	result := map[string]string{}
	usedMirrors := jsonx.Set{}
	for _, p := range eligible {
		if _, done := result[p.row.Key]; done || usedMirrors.Has(p.mirror.ID) {
			continue
		}
		result[p.row.Key] = p.mirror.ID
		usedMirrors.Add(p.mirror.ID)
	}
	return result
}

// GenericWord tells words too common in transfer texts to tell two payments apart.
func GenericWord(word string) bool { return genericWords.Has(word) }
