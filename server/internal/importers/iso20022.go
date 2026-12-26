package importers

import (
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

// Shared ISO 20022 cash-management parsing for camt.053 (statement) and camt.054
// (debit/credit notification). Both carry the same Ntry structure; they differ
// only in the container and in that a notification has no balances. Elements
// are read by local name and meaning, never by a fixed per-version path, so
// .001.02 / .04 / .08 and other versions share one code path (Sts as text or
// Sts/Cd, Cdtr/Nm or Cdtr/Pty/Nm, Dt or DtTm).
//
// Sign:      from CdtDbtInd only (CRDT +, DBIT -), for balances and entries.
// Reversal:  CdtDbtInd is the direction of the reversal entry itself, so the sign
//            comes from it unchanged and `reversal` is only a flag. The original
//            payment's roles are the opposite of the entry's direction.
// Batches:   an Ntry with >= 2 TxDtls is split into one transaction per TxDtls
//            only when every TxDtls carries its own amount in the booked currency
//            and those sum exactly to the entry amount. Otherwise the entry is ONE
//            transaction and, as it is ambiguous which TxDtls would describe it,
//            their counterparty, reference and remittance text are not used.
// Counterparty: DBIT -> Cdtr/CdtrAcct, CRDT -> Dbtr/DbtrAcct. For reversals the
//            original operation's role is tried first, then the entry-direction
//            role. Normal entries never fall back (that would be the account holder).
//
// Only booked entries (Sts BOOK) are imported. The input is size-limited and
// DOCTYPE/ENTITY declarations are rejected (no XXE, no entity expansion); the
// predefined XML entities and numeric references are decoded in a single pass.
//
// External ids, in order of preference (NtryRef is never used: many banks number
// entries per file, so a booking has a different one in each overlapping file):
//  1. `acsr:<AcctSvcrRef>`, at entry level or else at TxDtls level. For split
//     batches with an entry-level reference `/<key>` is appended, the TxDtls
//     AcctSvcrRef, EndToEndId or TxId, else the position.
//  2. `uetr:<UETR>`, then `e2e:<EndToEndId>:<date>:<amount>[:<party>]` and
//     `txid:<TxId>:<date>:<amount>[:<party>]` (date, amount and counterparty
//     because those ids are chosen by the payer and may be reused).
//  3. `hash:<sha256>` of the booking content, without statement id or position.
//
// The legacy ids are those earlier versions derived (NtryRef-based or the older,
// smaller hash) so already imported rows are still recognised.

type camtSpec struct {
	message, container, item string
}

const maxInputChars = 25_000_000

var camtOptions = xmlOptions{trim: true, lists: []string{"Stmt", "Ntfctn", "Ntry", "Bal", "NtryDtls", "TxDtls", "Ustrd", "Strd"}}

var (
	datePrefix    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	currencyCode  = regexp.MustCompile(`^[A-Z]{3}$`)
	decimalNumber = regexp.MustCompile(`^\d+(\.\d+)?$`)
	entityRef     = regexp.MustCompile(`&(#x[0-9a-fA-F]+|#\d+|[a-z]+);`)
	forbiddenDecl = regexp.MustCompile(`(?i)<!DOCTYPE|<!ENTITY`)
	documentTag   = regexp.MustCompile(`<(?:[\w.-]+:)?Document\b([^>]*)>`)
	xmlnsAttr     = regexp.MustCompile(`xmlns(?::[\w.-]+)?[` + jsSpace + `]*=[` + jsSpace + `]*["']([^"']*)["']`)
	messageID     = regexp.MustCompile(`^([a-z]+\.\d{3}\.\d{3}\.\d{2})(?:\.[^\n\r\x{2028}\x{2029}]*)?$`)
)

func isRec(v any) bool { _, ok := v.(map[string]any); return ok }

func field(v any, key string) any {
	m, _ := v.(map[string]any)
	return m[key]
}

func asArray(v any) []any {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		return x
	}
	return []any{v}
}

func walk(v any, path ...string) any {
	for _, key := range path {
		if a, ok := v.([]any); ok {
			v = a[0]
		}
		v = field(v, key)
	}
	return v
}

func node(v any, path ...string) any {
	r := walk(v, path...)
	if a, ok := r.([]any); ok {
		return a[0]
	}
	return r
}

func list(v any, path ...string) []any { return asArray(walk(v, path...)) }

func decodeEntities(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return entityRef.ReplaceAllStringFunc(s, func(m string) string {
		body := m[1 : len(m)-1]
		if body[0] != '#' {
			if v, ok := predefinedEntities[body]; ok {
				return v
			}
			return m
		}
		digits, base := body[1:], 10
		if digits[0] == 'x' {
			digits, base = digits[1:], 16
		}
		cp, err := strconv.ParseInt(digits, base, 64)
		valid := err == nil && (cp == 0x9 || cp == 0xa || cp == 0xd || cp >= 0x20 && cp <= 0xd7ff ||
			cp >= 0xe000 && cp <= 0xfffd || cp >= 0x10000 && cp <= 0x10ffff)
		if !valid {
			fail(`Invalid numeric character reference "` + m + `"`)
		}
		return string(rune(cp))
	})
}

// textOf is the trimmed text of an element, "" when it has none.
func textOf(v any) string {
	switch x := v.(type) {
	case []any:
		return textOf(x[0])
	case string:
		return js.Trim(decodeEntities(x))
	case map[string]any:
		if t, ok := x["#text"]; ok {
			return textOf(t)
		}
	}
	return ""
}

func firstText(v any, paths ...[]string) string {
	for _, p := range paths {
		if t := textOf(node(v, p...)); t != "" {
			return t
		}
	}
	return ""
}

func readDate(v any, what string) string {
	return readDateText(firstText(v, []string{"Dt"}, []string{"DtTm"}), what)
}

func readDateText(raw, what string) string {
	if raw == "" {
		return ""
	}
	if datePrefix.MatchString(raw) {
		if _, err := time.Parse(time.DateOnly, raw[:10]); err == nil {
			return raw[:10]
		}
	}
	fail("Invalid " + what + ` date "` + raw + `"`)
	return ""
}

type amount struct {
	value    int64
	currency string
}

func readAmount(v any, what string) *amount {
	raw := textOf(v)
	if raw == "" {
		return nil
	}
	ccy := textOf(field(v, "@_Ccy"))
	if !currencyCode.MatchString(ccy) {
		fail(what + `: missing or invalid currency "` + ccy + `"`)
	}
	if !decimalNumber.MatchString(raw) {
		fail(what + `: invalid amount "` + raw + `" (must be a non-negative decimal)`)
	}
	decimals := money.Exponent(ccy)
	whole, fraction, _ := strings.Cut(raw, ".")
	if len(fraction) > decimals {
		if strings.Trim(fraction[decimals:], "0") != "" {
			fail(what + `: amount "` + raw + `" has more decimals than ` + ccy + " allows")
		}
		fraction = fraction[:decimals]
	}
	if fraction != "" {
		whole += "." + fraction
	}
	value, err := money.Parse(whole, decimals)
	if err != nil {
		fail(what + `: amount "` + raw + `" is out of range`)
	}
	return &amount{value, ccy}
}

func signed(value int64, credit bool) int64 {
	if credit {
		return value
	}
	return -value
}

func readIndicator(v any, what string) bool {
	raw := textOf(v)
	if raw != "CRDT" && raw != "DBIT" {
		fail(what + `: CdtDbtInd must be CRDT or DBIT, got "` + raw + `"`)
	}
	return raw == "CRDT"
}

func checkNamespace(xml string, spec camtSpec) {
	root := documentTag.FindStringSubmatch(xml)
	if root == nil {
		fail("Not a " + spec.message + " file: no <Document> root element")
	}
	var namespaces, messages []string
	for _, m := range xmlnsAttr.FindAllStringSubmatch(root[1], -1) {
		namespaces = append(namespaces, m[1])
		last := m[1][strings.LastIndexAny(m[1], "/:")+1:]
		if id := messageID.FindStringSubmatch(last); id != nil {
			messages = append(messages, id[1])
		}
	}
	if len(messages) > 0 {
		wanted := spec.message + ".001."
		if !slices.ContainsFunc(messages, func(m string) bool { return strings.HasPrefix(m, wanted) }) {
			fail("Not a " + spec.message + " file: found " + messages[0])
		}
	} else if len(namespaces) > 0 {
		fail("Not a " + spec.message + " file: unrecognized namespace " + namespaces[0])
	}
}

func pickBalance(bals []any, codes ...string) *NormalizedBalance {
	for _, code := range codes {
		i := slices.IndexFunc(bals, func(b any) bool { return textOf(node(b, "Tp", "CdOrPrtry", "Cd")) == code })
		if i < 0 {
			continue
		}
		bal := bals[i]
		what := "Balance " + code
		a := readAmount(field(bal, "Amt"), what)
		if a == nil {
			fail(what + " has no amount")
		}
		credit := readIndicator(field(bal, "CdtDbtInd"), what)
		date := readDate(field(bal, "Dt"), "balance "+code)
		if date == "" {
			fail(what + " has no date")
		}
		return &NormalizedBalance{signed(a.value, credit), a.currency, date}
	}
	return nil
}

func normalizeIban(v any) string { return js.Upper(js.StripSpace(textOf(v))) }

func readReference(tx any) (ref, kind string) {
	for _, strd := range list(tx, "RmtInf", "Strd") {
		raw := textOf(node(strd, "CdtrRefInf", "Ref"))
		if raw == "" {
			continue
		}
		ref = js.StripSpace(raw)
		declared := firstText(strd, []string{"CdtrRefInf", "Tp", "CdOrPrtry", "Prtry"}, []string{"CdtrRefInf", "Tp", "CdOrPrtry", "Cd"})
		switch {
		case declared == reference.QRR || declared == reference.SCOR:
			kind = declared
		case reference.ValidQRR(ref):
			kind = reference.QRR
		case reference.ValidSCOR(ref):
			kind = reference.SCOR
		}
		return ref, kind
	}
	return "", ""
}

func readDescription(tx, entry any) string {
	var parts []string
	for _, u := range list(tx, "RmtInf", "Ustrd") {
		if t := textOf(u); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, " ")
	}
	if t := textOf(node(tx, "AddtlTxInf")); t != "" {
		return t
	}
	return textOf(field(entry, "AddtlNtryInf"))
}

type party struct{ name, iban string }

func readParty(tx any, role string) party {
	p := node(tx, "RltdPties", role)
	return party{
		name: firstText(p, []string{"Nm"}, []string{"Pty", "Nm"}),
		iban: normalizeIban(node(tx, "RltdPties", role+"Acct", "Id", "IBAN")),
	}
}

func readCounterparty(tx any, credit, reversal bool, ownIban string) party {
	entryRole, otherRole := "Cdtr", "Dbtr"
	if credit {
		entryRole, otherRole = "Dbtr", "Cdtr"
	}
	// A reversal undoes an original operation of the opposite direction, so the original
	// counterparty is usually reported in the other role; banks are inconsistent, so try both.
	// The statement's own account is never a counterparty.
	roles := []string{entryRole}
	if reversal {
		roles = []string{otherRole, entryRole}
	}
	for _, role := range roles {
		p := readParty(tx, role)
		if (p.name != "" || p.iban != "") && (ownIban == "" || p.iban != ownIban) {
			return p
		}
	}
	return party{}
}

func readOriginal(sources []any, booked amount, credit bool) (*int64, *string) {
	for _, source := range sources {
		for _, kind := range []string{"InstdAmt", "TxAmt"} {
			a := readAmount(node(source, "AmtDtls", kind, "Amt"), "Original amount")
			if a != nil && a.currency != booked.currency {
				v := signed(a.value, credit)
				return &v, &a.currency
			}
		}
	}
	return nil, nil
}

func txAmount(tx any) *amount {
	if a := readAmount(node(tx, "Amt"), "TxDtls amount"); a != nil {
		return a
	}
	return readAmount(node(tx, "AmtDtls", "TxAmt", "Amt"), "TxDtls amount")
}

func refText(v any) string {
	r := textOf(v)
	if js.Upper(r) == "NOTPROVIDED" {
		return ""
	}
	return r
}

func txRef(tx any, name string) string { return refText(node(tx, "Refs", name)) }

func detailKey(tx any, index int) string {
	for _, k := range [][2]string{{"a:", "AcctSvcrRef"}, {"e:", "EndToEndId"}, {"t:", "TxId"}} {
		if r := txRef(tx, k[1]); r != "" {
			return k[0] + r
		}
	}
	return "i:" + strconv.Itoa(index)
}

func parseCamtEntry(entry any, accountKey, ownIban string, n int) []draft {
	what := "Ntry #" + strconv.Itoa(n)
	booked := readAmount(field(entry, "Amt"), what+" Amt")
	if booked == nil {
		fail(what + " has no amount")
	}
	credit := readIndicator(field(entry, "CdtDbtInd"), what)
	rvsl := js.Lower(textOf(field(entry, "RvslInd")))
	reversal := rvsl == "true" || rvsl == "1"
	bookingDate := readDate(field(entry, "BookgDt"), what+" booking")
	if bookingDate == "" {
		fail(what + " has no booking date (BookgDt)")
	}
	valueDate := opt(readDate(field(entry, "ValDt"), what+" value"))
	entrySigned := signed(booked.value, credit)

	var txs []any
	for _, d := range list(entry, "NtryDtls") {
		txs = append(txs, list(d, "TxDtls")...)
	}
	entryRef := refText(field(entry, "AcctSvcrRef"))
	ntryRef := refText(field(entry, "NtryRef"))

	// nil is the entry without details.
	parts := []any{nil}
	split := false
	if len(txs) >= 2 {
		amounts := make([]*amount, len(txs))
		for i, tx := range txs {
			amounts[i] = txAmount(tx)
		}
		if !slices.ContainsFunc(amounts, func(a *amount) bool { return a == nil || a.currency != booked.currency }) {
			total := int64(0)
			for _, a := range amounts {
				if total += a.value; total > money.MaxSafe {
					fail(what + ": amounts are out of range")
				}
			}
			if total == booked.value {
				split, parts = true, txs
			}
		}
	} else if len(txs) == 1 {
		parts = txs
	}

	out := make([]draft, 0, len(parts))
	for index, tx := range parts {
		own := *booked
		if split {
			own = *txAmount(tx)
		}
		value := signed(own.value, credit)
		var cp party
		var ref, kind string
		if tx != nil {
			cp = readCounterparty(tx, credit, reversal, ownIban)
			ref, kind = readReference(tx)
		}
		description := readDescription(tx, entry)
		sources := []any{entry}
		if split {
			sources = []any{tx}
		} else if tx != nil {
			sources = []any{tx, entry}
		}
		originalAmount, originalCurrency := readOriginal(sources, own, credit)
		t := NormalizedTransaction{
			BookingDate: bookingDate, ValueDate: valueDate, Amount: value, Currency: own.currency,
			OriginalAmount: originalAmount, OriginalCurrency: originalCurrency,
			CounterpartyName: opt(cp.name), CounterpartyIban: opt(cp.iban), Description: opt(description),
			Reference: opt(ref), ReferenceType: opt(kind), Reversal: reversal,
		}

		var baseID string
		if entryRef != "" {
			baseID = "acsr:" + entryRef
			if split {
				baseID += "/" + detailKey(tx, index)
			}
			out = append(out, draft{tx: t, baseID: baseID})
			continue
		}
		txAcsr, uetr, e2e, txID := txRef(tx, "AcctSvcrRef"), txRef(tx, "UETR"), txRef(tx, "EndToEndId"), txRef(tx, "TxId")
		// EndToEndId and TxId are chosen by the payer and may be reused for different payees on
		// the same day, so the counterparty is part of the id.
		when := bookingDate + ":" + strconv.FormatInt(value, 10)
		if key := counterpartyKey(t.CounterpartyName, t.CounterpartyIban); key != "" {
			when += ":" + key
		}
		switch {
		case txAcsr != "":
			baseID = "acsr:" + txAcsr
		case uetr != "":
			baseID = "uetr:" + uetr
		case e2e != "":
			baseID = "e2e:" + e2e + ":" + when
		case txID != "":
			baseID = "txid:" + txID + ":" + when
		default:
			baseID = "hash:" + hashParts(accountKey, bookingDate, valueDate, value, own.currency,
				t.CounterpartyIban, t.CounterpartyName, t.Reference, t.Description,
				opt(textOf(field(entry, "AddtlNtryInf"))), reversal)
		}

		var legacy string
		if ntryRef != "" {
			legacy = fmt.Sprintf("ntry:%s:%s:%d", ntryRef, bookingDate, entrySigned)
			if split {
				legacy += "/" + detailKey(tx, index)
			}
		} else {
			legacy = "hash:" + hashParts(accountKey, bookingDate, valueDate, value, own.currency,
				t.CounterpartyIban, t.Reference, t.Description, reversal)
		}
		out = append(out, draft{t, baseID, legacy})
	}
	return out
}

func parseReport(stmt any, index int, spec camtSpec) NormalizedStatement {
	what := spec.item + " #" + strconv.Itoa(index+1)
	accountIban := normalizeIban(node(stmt, "Acct", "Id", "IBAN"))
	otherID := textOf(node(stmt, "Acct", "Id", "Othr", "Id"))
	if accountIban == "" && otherID == "" {
		fail(what + " has no account identification (Acct/Id/IBAN or Othr/Id)")
	}

	var bals []any
	for _, b := range asArray(field(stmt, "Bal")) {
		if isRec(b) {
			bals = append(bals, b)
		}
	}
	opening := pickBalance(bals, "OPBD", "PRCD")
	closing := pickBalance(bals, "CLBD")

	entries := asArray(field(stmt, "Ntry"))
	for i, e := range entries {
		if !isRec(e) {
			fail(what + ": Ntry #" + strconv.Itoa(i+1) + " is empty")
		}
	}

	currency := textOf(node(stmt, "Acct", "Ccy"))
	if currency == "" {
		if opening != nil {
			currency = opening.Currency
		} else if closing != nil {
			currency = closing.Currency
		} else if len(entries) > 0 {
			if a := readAmount(field(entries[0], "Amt"), what+" Ntry #1 Amt"); a != nil {
				currency = a.currency
			}
		}
	}
	if !currencyCode.MatchString(currency) {
		fail(what + ": cannot determine the account currency")
	}

	accountKey := accountIban
	if accountKey == "" {
		accountKey = "other:" + otherID
	}
	var drafts []draft
	for i, entry := range entries {
		sts := textOf(field(entry, "Sts"))
		if sts == "" {
			sts = firstText(entry, []string{"Sts", "Cd"}, []string{"Sts", "Prtry"})
		}
		if sts == "" {
			fail(what + ": Ntry #" + strconv.Itoa(i+1) + " has no status (Sts)")
		}
		if sts != "BOOK" {
			continue
		}
		drafts = append(drafts, parseCamtEntry(entry, accountKey, accountIban, i+1)...)
	}

	statement := NormalizedStatement{
		AccountIban: opt(accountIban), Currency: currency,
		StatementID:    opt(textOf(field(stmt, "Id"))),
		FromDate:       opt(readDateText(textOf(node(stmt, "FrToDt", "FrDtTm")), what+" from")),
		ToDate:         opt(readDateText(textOf(node(stmt, "FrToDt", "ToDtTm")), what+" to")),
		OpeningBalance: opening, ClosingBalance: closing,
	}
	if accountIban == "" {
		statement.AccountOtherID = opt(otherID)
	}
	statement.Transactions = assignExternalIDs(drafts, map[string]int{})
	return statement
}

// parseCamtDocument reads a camt.05x document into one statement per Stmt / Ntfctn.
func parseCamtDocument(xml string, spec camtSpec) (statements []NormalizedStatement, err error) {
	defer catch(&err)
	if js.Trim(xml) == "" {
		fail("Empty file: expected a " + spec.message + " XML document")
	}
	if len(xml) > maxInputChars && js.Len(xml) > maxInputChars {
		fail(fmt.Sprintf("File too large: more than %d characters", maxInputChars))
	}
	content := strings.TrimPrefix(xml, "\ufeff")
	if forbiddenDecl.MatchString(content) {
		fail("DOCTYPE and ENTITY declarations are not allowed in " + spec.message + " files")
	}
	if p := validateXML(content); p != nil {
		fail(fmt.Sprintf("Invalid XML: %s (line %d)", p.message, p.line))
	}
	checkNamespace(content, spec)

	tree, err := parseXMLTree(content, camtOptions)
	if err != nil {
		fail("Invalid XML: " + err.Error())
	}
	doc, ok := tree["Document"]
	if !ok {
		fail("Not a " + spec.message + " file: no <Document> root element")
	}
	if a, ok := doc.([]any); ok {
		doc = a[0]
	}
	container := node(doc, spec.container)
	if !isRec(container) {
		fail("Not a " + spec.message + " file: <Document> has no " + spec.container + " element (is this a different message type?)")
	}
	reports := asArray(field(container, spec.item))
	if len(reports) == 0 {
		plural := "notifications"
		if spec.item == "Stmt" {
			plural = "statements"
		}
		fail(spec.message + " file contains no " + plural + " (" + spec.item + ")")
	}
	for i, r := range reports {
		if !isRec(r) {
			fail(spec.item + " #" + strconv.Itoa(i+1) + " is empty")
		}
		statements = append(statements, parseReport(r, i, spec))
	}
	return statements, nil
}
