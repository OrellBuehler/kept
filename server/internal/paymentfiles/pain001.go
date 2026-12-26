package paymentfiles

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/version"
)

const (
	namespace = "urn:iso:std:iso:20022:tech:xsd:pain.001.001.09"
	schema    = "pain.001.001.09.ch.03.xsd"

	// domestic is a payment to a Swiss or Liechtenstein IBAN.
	domestic = "domestic"
	sepa     = "sepa"
)

var sepaCountries = strings.Fields("AD AL AT BE BG CY CZ DE DK EE ES FI FR GB GI GR HR HU IE IS IT LT LU LV " +
	"MC MD ME MK MT NL NO PL PT RO RS SE SI SK SM VA")

// PaymentKind is "domestic" or "sepa", nil for a payment a file cannot carry.
func PaymentKind(account, currency string) *string {
	country := js.Head(iban.Normalize(account), 2)
	switch {
	case country == "CH" || country == "LI":
		if currency == "CHF" || currency == "EUR" {
			return new(domestic)
		}
	case currency == "EUR" && slices.Contains(sepaCountries, country):
		return new(sepa)
	}
	return nil
}

var replacements = strings.NewReplacer(
	"\u2018", "'", "\u2019", "'", "\u201a", "'", "\u201b", "'", "\u2032", "'",
	"\u201c", `"`, "\u201d", `"`, "\u201e", `"`, "\u201f", `"`, "\u2033", `"`,
	"\u2010", "-", "\u2011", "-", "\u2012", "-", "\u2013", "-", "\u2014", "-", "\u2015", "-", "\u2212", "-",
	"\u2026", "...")

func allowed(r rune) bool {
	return r >= 0x20 && r <= 0x7e || r >= 0xa1 && r <= 0xac || r >= 0xae && r <= 0x17f || r >= 0x218 && r <= 0x21b || r == 0x20ac
}

// PaymentText is text in the character set of the Swiss Payment Standards, at most max long.
func PaymentText(value *string, max int) string {
	if value == nil {
		return ""
	}
	out := strings.Map(func(r rune) rune {
		if allowed(r) {
			return r
		}
		return -1
	}, js.CollapseSpace(replacements.Replace(norm.NFC.String(*value))))
	return js.Trim(js.Head(js.Trim(js.CollapseSpace(out)), max))
}

type Creditor struct {
	Name        string  `json:"name"`
	IBAN        string  `json:"iban"`
	Street      *string `json:"street"`
	HouseNumber *string `json:"houseNumber"`
	PostalCode  *string `json:"postalCode"`
	Town        string  `json:"town"`
	Country     string  `json:"country"`
}

type Payment struct {
	EndToEndID    string `json:"endToEndId"`
	InstructionID string `json:"instructionId"`
	Amount        int64  `json:"amount"`
	Currency      string `json:"currency"`
	// ExecutionDate is YYYY-MM-DD.
	ExecutionDate string   `json:"executionDate"`
	Creditor      Creditor `json:"creditor"`
	Reference     *string  `json:"reference"`
	ReferenceType *string  `json:"referenceType"`
	Message       *string  `json:"message"`
}

type Debtor struct {
	Name string  `json:"name"`
	IBAN string  `json:"iban"`
	BIC  *string `json:"bic"`
}

// Content is what a payment file says.
type Content struct {
	MessageID string `json:"messageId"`
	// CreatedAt is local time, YYYY-MM-DDTHH:MM:SS.
	CreatedAt       string    `json:"createdAt"`
	InitiatingParty string    `json:"initiatingParty"`
	Debtor          Debtor    `json:"debtor"`
	Payments        []Payment `json:"payments"`
}

var escapeXML = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

// leaf is an element with text; nothing at all when the text is empty.
func leaf(name, value string) string {
	if value == "" {
		return ""
	}
	return "<" + name + ">" + escapeXML.Replace(value) + "</" + name + ">"
}

// node is an element around others; nothing at all when they are all empty.
func node(name string, children ...string) string {
	inner := strings.Join(children, "")
	if inner == "" {
		return ""
	}
	return "<" + name + ">" + inner + "</" + name + ">"
}

func account(name, number string) string {
	return node(name, node("Id", leaf("IBAN", iban.Normalize(number))))
}

func controlSum(payments []Payment) string {
	digits, total := 0, int64(0)
	for _, p := range payments {
		digits = max(digits, money.Exponent(p.Currency))
	}
	for _, p := range payments {
		amount := p.Amount
		for range digits - money.Exponent(p.Currency) {
			amount *= 10
		}
		total += amount
	}
	return money.Decimal(total, digits)
}

var bicPattern = regexp.MustCompile(`^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$`)

func debtorAgent(d Debtor) string {
	id := node("ClrSysMmbId", node("ClrSysId", leaf("Cd", "CHBCC")), leaf("MmbId", js.Slice(iban.Normalize(d.IBAN), 4, 9)))
	if d.BIC != nil && bicPattern.MatchString(*d.BIC) {
		id = leaf("BICFI", *d.BIC)
	}
	return node("DbtrAgt", node("FinInstnId", id))
}

func remittance(p Payment, kind string) (string, error) {
	referenceType, reference := "", ""
	if p.ReferenceType != nil {
		referenceType = *p.ReferenceType
	}
	if referenceType == "QRR" || referenceType == "SCOR" {
		reference = PaymentText(p.Reference, 35)
	}
	if iban.IsQR(p.Creditor.IBAN) && (referenceType != "QRR" || reference == "") {
		return "", errors.New("a QR-IBAN needs a QR reference")
	}
	message := PaymentText(p.Message, 140)
	if reference == "" {
		return node("RmtInf", leaf("Ustrd", message)), nil
	}
	tp := node("CdOrPrtry", leaf("Prtry", "QRR"))
	if referenceType == "SCOR" {
		tp = node("CdOrPrtry", leaf("Cd", "SCOR")) + leaf("Issr", "ISO")
	}
	additional := ""
	// SEPA allows no additional text next to a reference.
	if kind == domestic {
		additional = leaf("AddtlRmtInf", message)
	}
	return node("RmtInf", node("Strd", node("CdtrRefInf", node("Tp", tp), leaf("Ref", reference)), additional)), nil
}

func transfer(p Payment, kind string) (string, error) {
	info, err := remittance(p, kind)
	if err != nil {
		return "", err
	}
	c, longest := p.Creditor, 140
	if kind == sepa {
		longest = 70
	}
	return node("CdtTrfTxInf",
		node("PmtId", leaf("InstrId", p.InstructionID), leaf("EndToEndId", p.EndToEndID)),
		node("Amt", `<InstdAmt Ccy="`+escapeXML.Replace(p.Currency)+`">`+money.Decimal(p.Amount, money.Exponent(p.Currency))+"</InstdAmt>"),
		node("Cdtr",
			leaf("Nm", PaymentText(&c.Name, longest)),
			node("PstlAdr",
				leaf("StrtNm", PaymentText(c.Street, 70)),
				leaf("BldgNb", PaymentText(c.HouseNumber, 16)),
				leaf("PstCd", PaymentText(c.PostalCode, 16)),
				leaf("TwnNm", PaymentText(&c.Town, 35)),
				leaf("Ctry", c.Country))),
		account("CdtrAcct", c.IBAN),
		info), nil
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9-]{1,35}$`)

type group struct {
	key, kind string
	payments  []Payment
}

// BuildPain001 writes an ISO 20022 pain.001.001.09 credit transfer file following
// the Swiss Payment Standards.
func BuildPain001(file Content) (string, error) {
	if len(file.Payments) == 0 {
		return "", errors.New("empty payment file")
	}
	ids := []string{file.MessageID}
	var groups []*group
	for _, p := range file.Payments {
		ids = append(ids, p.InstructionID, p.EndToEndID)
		kind := PaymentKind(p.Creditor.IBAN, p.Currency)
		if kind == nil {
			return "", errors.New("unsupported payment")
		}
		key := p.ExecutionDate + " " + p.Currency + " " + *kind
		i := slices.IndexFunc(groups, func(g *group) bool { return g.key == key })
		if i < 0 {
			i, groups = len(groups), append(groups, &group{key: key, kind: *kind})
		}
		groups[i].payments = append(groups[i].payments, p)
	}
	for _, id := range ids {
		if !identifier.MatchString(id) {
			return "", errors.New("invalid identifier in payment file")
		}
	}
	slices.SortFunc(groups, func(a, b *group) int { return cmp.Compare(a.key, b.key) })

	parts := []string{node("GrpHdr",
		leaf("MsgId", file.MessageID),
		leaf("CreDtTm", file.CreatedAt),
		leaf("NbOfTxs", strconv.Itoa(len(file.Payments))),
		leaf("CtrlSum", controlSum(file.Payments)),
		node("InitgPty",
			leaf("Nm", PaymentText(&file.InitiatingParty, 70)),
			node("CtctDtls",
				node("Othr", leaf("ChanlTp", "NAME"), leaf("Id", "Kept")),
				node("Othr", leaf("ChanlTp", "VRSN"), leaf("Id", version.Version)))))}
	for i, g := range groups {
		service := ""
		if g.kind == sepa {
			service = node("PmtTpInf", node("SvcLvl", leaf("Cd", "SEPA")))
		}
		block := []string{
			leaf("PmtInfId", js.Head(file.MessageID, 30)+"-P"+strconv.Itoa(i+1)),
			leaf("PmtMtd", "TRF"),
			// One debit per bill, so that each one can be matched to its bill.
			leaf("BtchBookg", "false"),
			leaf("NbOfTxs", strconv.Itoa(len(g.payments))),
			leaf("CtrlSum", controlSum(g.payments)),
			service,
			node("ReqdExctnDt", leaf("Dt", g.payments[0].ExecutionDate)),
			node("Dbtr", leaf("Nm", PaymentText(&file.Debtor.Name, 70))),
			account("DbtrAcct", file.Debtor.IBAN),
			debtorAgent(file.Debtor),
		}
		for _, p := range g.payments {
			t, err := transfer(p, g.kind)
			if err != nil {
				return "", err
			}
			block = append(block, t)
		}
		parts = append(parts, node("PmtInf", block...))
	}
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<Document xmlns="` + namespace + `" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="` + namespace + " " + schema + `">` +
		node("CstmrCdtTrfInitn", parts...) +
		"</Document>\n", nil
}
