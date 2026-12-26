package bills

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/pdfread"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
)

// Draft is the form values proposed from an extraction, all as typed. They are
// never saved automatically.
type Draft struct {
	Kind         string `json:"kind"`
	CreditorName string `json:"creditorName"`
	CreditorIBAN string `json:"creditorIban"`

	CreditorStreet      string `json:"creditorStreet"`
	CreditorHouseNumber string `json:"creditorHouseNumber"`
	CreditorPostalCode  string `json:"creditorPostalCode"`
	CreditorTown        string `json:"creditorTown"`
	CreditorCountry     string `json:"creditorCountry"`

	// Amount is a decimal string, "" for an open amount.
	Amount        string `json:"amount"`
	Currency      string `json:"currency"`
	IssueDate     string `json:"issueDate"`
	DueDate       string `json:"dueDate"`
	Reference     string `json:"reference"`
	ReferenceType string `json:"referenceType"`
	Message       string `json:"message"`
	InvoiceNumber string `json:"invoiceNumber"`
}

type DraftResult struct {
	Draft    Draft    `json:"draft"`
	Warnings []string `json:"warnings"`
}

func FromExtraction(extraction pdfread.BillExtraction) DraftResult {
	f := extraction.Fields
	warnings := append([]string{}, extraction.Warnings...)
	currency := "CHF"
	if f.Currency != nil {
		currency = *f.Currency
	}
	amount := ""
	if f.Amount != nil {
		if *f.Amount > 0 {
			amount = money.Decimal(*f.Amount, money.Exponent(currency))
		} else {
			warnings = append(warnings, "The bill has an amount of zero (notification only). Enter the amount to pay or leave it empty for an open amount.")
		}
	}
	d := Draft{
		Kind: "invoice", CreditorName: deref(f.CreditorName), CreditorIBAN: deref(f.CreditorIBAN), Amount: amount,
		Currency: currency, DueDate: deref(f.DueDate), Reference: deref(f.Reference), ReferenceType: deref(f.ReferenceType),
		InvoiceNumber: deref(f.InvoiceNumber),
	}
	if qr := extraction.QR; qr != nil {
		d.IssueDate, d.Message = deref(qr.InvoiceDate), deref(qr.Message)
		d.CreditorStreet, d.CreditorHouseNumber = deref(qr.Creditor.Street), deref(qr.Creditor.HouseNumber)
		d.CreditorPostalCode, d.CreditorTown, d.CreditorCountry = deref(qr.Creditor.PostalCode), deref(qr.Creditor.Town), qr.Creditor.Country
	}
	return DraftResult{d, slices.Clip(warnings)}
}

// QRDraft is what a scanned QR code fills a new bill with.
type QRDraft struct {
	Draft      Draft      `json:"draft"`
	Extraction Extraction `json:"extraction"`
}

// DraftFromQRText is the draft of a bill from the text of its QR code, as a
// camera reads it. It returns a *qrbill.ParseError for any other text.
func DraftFromQRText(text string) (QRDraft, error) {
	qr, err := qrbill.ParsePayload(text)
	if err != nil {
		return QRDraft{}, err
	}
	r := FromExtraction(pdfread.BillExtraction{Source: "qr", QR: qr, Fields: pdfread.FieldsFromQR(qr), Warnings: qr.Warnings})
	return QRDraft{r.Draft, Extraction{"qr", r.Warnings}}, nil
}

// PDFErrorMessage says why a PDF could not be read, by the reader's error code.
func PDFErrorMessage(code string) string {
	switch code {
	case "too_large":
		return "The PDF is larger than 20 MB."
	case "not_pdf":
		return "That file is not a PDF."
	case "encrypted":
		return "The PDF is password protected. Remove the password and upload it again."
	case "too_many_pages":
		return "The PDF has too many pages (limit 200)."
	}
	return "The PDF could not be read."
}
