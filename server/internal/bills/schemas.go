// Package bills keeps the bills of a user, the payments linked to them, the
// matching that suggests those links and the uploaded bill files.
package bills

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

var (
	Kinds             = []string{"invoice", "credit_note"}
	ReferenceTypes    = []string{"QRR", "SCOR", "NON"}
	DocumentSources   = []string{"upload", "integration"}
	AllocationOrigins = []string{"auto", "user"}
	StatusNames       = []string{"open", "paid", "overpaid", "partially_paid", "credit_due", "cancelled"}
)

const (
	// MaxAmount is the largest accepted amount in minor units (keeps sums well inside safe integers).
	MaxAmount      = 1_000_000_000_000
	NotesMaxLength = 2000
)

// Input is what a person or an import says about a bill. A nil amount is an open-amount bill.
type Input struct {
	Kind         string  `json:"kind"`
	CreditorName *string `json:"creditorName"`
	CreditorIBAN *string `json:"creditorIban"`
	AddressInput
	Amount            *int64  `json:"amount"`
	Currency          string  `json:"currency"`
	IssueDate         *string `json:"issueDate"`
	DueDate           *string `json:"dueDate"`
	Reference         *string `json:"reference"`
	ReferenceType     *string `json:"referenceType"`
	Message           *string `json:"message"`
	InvoiceNumber     *string `json:"invoiceNumber"`
	ExpectedAccountID *string `json:"expectedAccountId"`
	Notes             *string `json:"notes"`
	TaxYear           *int64  `json:"taxYear"`
}

// AddressInput is the creditor's address in an Input. An update may leave parts
// out, for callers that do not know about them; see Update.
type AddressInput struct {
	CreditorStreet      ledger.Patch `json:"creditorStreet"`
	CreditorHouseNumber ledger.Patch `json:"creditorHouseNumber"`
	CreditorPostalCode  ledger.Patch `json:"creditorPostalCode"`
	CreditorTown        ledger.Patch `json:"creditorTown"`
	CreditorCountry     ledger.Patch `json:"creditorCountry"`
}

func (a AddressInput) fields() [5]ledger.Patch {
	return [5]ledger.Patch{a.CreditorStreet, a.CreditorHouseNumber, a.CreditorPostalCode, a.CreditorTown, a.CreditorCountry}
}

var FormFields = []string{
	"kind", "creditorName", "creditorIban", "creditorStreet", "creditorHouseNumber", "creditorPostalCode", "creditorTown",
	"creditorCountry", "amount", "currency", "issueDate", "dueDate", "reference", "referenceType", "message", "invoiceNumber", "expectedAccountId", "notes", "taxYear",
}

var (
	countryCode = regexp.MustCompile(`^[A-Z]{2}$`)
	yearPattern = regexp.MustCompile(`^\d{4}$`)
	qrrShape    = regexp.MustCompile(`^\d{27}$`)
)

func inferReferenceType(ref string) *string {
	switch {
	case qrrShape.MatchString(ref):
		return new("QRR")
	case strings.HasPrefix(ref, "RF"):
		return new("SCOR")
	}
	return nil
}

// ParseAddress reads the parts of the creditor's address.
func ParseAddress(p *form.Parser) Address {
	return Address{
		CreditorStreet:      form.OptionalText(p, "creditorStreet", qrbill.MaxStreet, "Street"),
		CreditorHouseNumber: form.OptionalText(p, "creditorHouseNumber", qrbill.MaxHouseNumber, "House number"),
		CreditorPostalCode:  form.OptionalText(p, "creditorPostalCode", qrbill.MaxPostalCode, "Postal code"),
		CreditorTown:        form.OptionalText(p, "creditorTown", qrbill.MaxTown, "Town"),
		CreditorCountry:     p.Opt("creditorCountry").Trim().Upper().Match(countryCode, "Enter a two-letter country code, e.g. CH.").Ptr(),
	}
}

func parseAddressInput(p *form.Parser) AddressInput {
	var set [5]ledger.Patch
	for i, v := range ParseAddress(p).Fields() {
		set[i] = ledger.Patch{Set: p.Has(AddressFields[i]), Value: v}
	}
	return AddressInput{set[0], set[1], set[2], set[3], set[4]}
}

func ParseBill(p *form.Parser) Input {
	var in Input
	if v, ok := p.Raw("kind"); !ok || v == "" {
		in.Kind = "invoice"
	} else {
		in.Kind = p.Str("kind").OneOf(Kinds, "Choose invoice or credit note.").Get()
	}
	in.CreditorName = form.OptionalText(p, "creditorName", 140, "Creditor")
	in.CreditorIBAN = p.Opt("creditorIban").IBAN().Ptr()
	in.AddressInput = parseAddressInput(p)
	rawAmount := p.Maybe("amount").Get()
	in.Currency = p.Str("currency").Currency().Get()
	in.IssueDate = form.OptionalDate(p, "issueDate")
	in.DueDate = form.OptionalDate(p, "dueDate")
	rawReference := form.OptionalText(p, "reference", 35, "Reference")
	in.ReferenceType = p.Opt("referenceType").OneOf(ReferenceTypes, "Choose QRR, SCOR or NON.").Ptr()
	in.Message = form.OptionalText(p, "message", 500, "Message")
	in.InvoiceNumber = form.OptionalText(p, "invoiceNumber", 100, "Invoice number")
	in.ExpectedAccountID = form.OptionalID(p, "expectedAccountId")
	in.Notes = form.OptionalText(p, "notes", NotesMaxLength, "Notes")
	in.TaxYear = p.Opt("taxYear").Trim().Match(yearPattern, "Enter a four-digit year.").
		Int(1900, 2200, "Enter a year between 1900 and 2200.")
	if !p.OK() {
		return in
	}

	if in.CreditorName == nil && in.CreditorIBAN == nil {
		p.Fail("creditorName", "Enter who the bill is from, or an IBAN.")
	}

	if raw := js.Trim(rawAmount); raw != "" {
		v, problem := form.ParseMoney(raw, in.Currency)
		switch {
		case problem != "":
			p.Fail("amount", problem)
		case v <= 0:
			p.Fail("amount", "Amount must be greater than zero. Leave it empty for an open amount.")
		case v > MaxAmount:
			p.Fail("amount", "Amount is too large.")
		default:
			in.Amount = &v
		}
	}

	if in.IssueDate != nil && in.DueDate != nil && *in.DueDate < *in.IssueDate {
		p.Fail("dueDate", "The due date cannot be before the issue date.")
	}

	if rawReference != nil {
		ref := reference.Normalize(*rawReference)
		in.Reference = &ref
		if in.ReferenceType == nil {
			in.ReferenceType = inferReferenceType(ref)
		}
		switch t := in.ReferenceType; {
		case t == nil:
			p.Fail("reference", "Enter a QR reference (27 digits) or a creditor reference (RF…).")
		case *t == "NON":
			p.Fail("reference", "Remove the reference or choose the QRR or SCOR type.")
		case *t == "QRR" && !reference.ValidQRR(ref):
			p.Fail("reference", "Not a valid QR reference (27 digits with a check digit).")
		case *t == "SCOR" && !reference.ValidSCOR(ref):
			p.Fail("reference", "Not a valid creditor reference (RF…).")
		}
	} else if t := in.ReferenceType; t != nil && (*t == "QRR" || *t == "SCOR") {
		p.Fail("reference", "Enter the reference or clear the reference type.")
	}

	if in.CreditorIBAN != nil {
		qrIBAN := iban.IsQR(*in.CreditorIBAN)
		isQRR := in.ReferenceType != nil && *in.ReferenceType == "QRR"
		if qrIBAN && !isQRR {
			p.Fail("reference", "A QR-IBAN requires a QR reference (QRR).")
		} else if !qrIBAN && isQRR {
			p.Fail("referenceType", "A QR reference (QRR) requires a QR-IBAN.")
		}
		v := iban.Normalize(*in.CreditorIBAN)
		in.CreditorIBAN = &v
	}
	return in
}

// ParseSlipQuery reads `?slip=` of the new bill page; anything but a slip number means none was chosen.
func ParseSlipQuery(value string) *int64 {
	text := js.Trim(value)
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		u, err := strconv.ParseUint(text, 0, 64)
		if err != nil || len(text) < 3 || !strings.ContainsAny(text[1:2], "xXoObB") {
			return nil
		}
		n = float64(u)
	}
	if n != math.Trunc(n) || n < 1 || n > 1<<53 {
		return nil
	}
	return new(int64(n))
}

// ParseDocumentID reads the optional attachment reference accepted by the create form.
func ParseDocumentID(p *form.Parser) *string { return form.OptionalID(p, "documentId") }

type AllocateForm struct{ TransactionID, Amount string }

func ParseAllocate(p *form.Parser) AllocateForm {
	return AllocateForm{form.ID(p, "transactionId"), p.Str("amount").Trim().Min(1, "Enter an amount.").Get()}
}

type ConfirmForm struct{ BillID, TransactionID, Amount string }

func ParseConfirm(p *form.Parser) ConfirmForm {
	return ConfirmForm{form.ID(p, "billId"), form.ID(p, "transactionId"), p.Str("amount").Trim().Min(1, "Enter an amount.").Get()}
}

type DismissForm struct{ BillID, TransactionID string }

func ParseDismiss(p *form.Parser) DismissForm {
	return DismissForm{form.ID(p, "billId"), form.ID(p, "transactionId")}
}

func ParseDismissForBill(p *form.Parser) string { return form.ID(p, "transactionId") }

func ParseRemoveAllocation(p *form.Parser) string { return form.ID(p, "allocationId") }
