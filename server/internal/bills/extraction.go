package bills

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/pdfread"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
)

const cacheLimit = 50

var (
	cacheMu    sync.Mutex
	cache      = map[string]pdfread.BillExtraction{}
	cacheOrder []string
)

// CacheExtraction remembers an extraction so the form shown after an upload does
// not scan the PDF again.
func CacheExtraction(userID, documentID string, extraction pdfread.BillExtraction) {
	k := userID + ":" + documentID
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if _, ok := cache[k]; ok {
		cacheOrder = slices.DeleteFunc(cacheOrder, func(o string) bool { return o == k })
	}
	cache[k] = extraction
	cacheOrder = append(cacheOrder, k)
	if len(cacheOrder) > cacheLimit {
		delete(cache, cacheOrder[0])
		cacheOrder = cacheOrder[1:]
	}
}

func ClearExtractionCache() {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	clear(cache)
	cacheOrder = nil
}

type SlipOption struct {
	// Number is 1-based in reading order: the `slip` query parameter of the new bill page.
	Number       int     `json:"number"`
	Page         int     `json:"page"`
	Amount       *int64  `json:"amount"`
	Currency     string  `json:"currency"`
	CreditorName string  `json:"creditorName"`
	Reference    *string `json:"reference"`
	Message      *string `json:"message"`
	// Selected is the slip the draft is filled in from.
	Selected bool `json:"selected"`
	// BillID is the bill already made from this slip.
	BillID *string `json:"billId"`
}

type DocumentDraft struct {
	Draft      *Draft     `json:"draft"`
	Extraction Extraction `json:"extraction"`
	// Slips is empty unless the PDF has more than one slip.
	Slips []SlipOption `json:"slips"`
}

type DraftOptions struct {
	Refresh bool `json:"refresh"`
	// Slip is the number of the slip to fill in.
	Slip *int64 `json:"slip"`
	// Like fills in the slip these values were taken from.
	Like *qrbill.SlipValues `json:"like"`
}

func (in Input) SlipValues() *qrbill.SlipValues {
	return &qrbill.SlipValues{CreditorIBAN: in.CreditorIBAN, Reference: in.Reference, Amount: in.Amount, Currency: in.Currency, Message: in.Message}
}

func (v View) SlipValues() *qrbill.SlipValues {
	return &qrbill.SlipValues{CreditorIBAN: v.CreditorIBAN, Reference: v.Reference, Amount: v.Amount, Currency: v.Currency, Message: v.Message}
}

// forSlip is the extraction as if slip were the one the form is prefilled from.
func forSlip(extraction pdfread.BillExtraction, slip pdfread.PaymentSlip) pdfread.BillExtraction {
	if slip.Primary {
		return extraction
	}
	var primaryOnly []string
	if extraction.QR != nil {
		primaryOnly = extraction.QR.Warnings
	}
	warnings := []string{}
	for _, w := range extraction.Warnings {
		if !slices.Contains(primaryOnly, w) {
			warnings = append(warnings, w)
		}
	}
	extraction.QR, extraction.Fields = slip.QR, slip.Fields
	extraction.Warnings = append(warnings, slip.QR.Warnings...)
	return extraction
}

func chooseSlip(ctx context.Context, userID, documentID string, slips []pdfread.PaymentSlip, options DraftOptions) (int, []*string, error) {
	values := make([]qrbill.SlipValues, len(slips))
	for i, s := range slips {
		values[i] = qrbill.SlipValuesOf(s.QR)
	}
	made, err := qrbill.BillsOfDocument(ctx, userID, documentID)
	if err != nil {
		return 0, nil, err
	}
	billed := qrbill.BillsBySlip(values, made)
	primary := slices.IndexFunc(slips, func(s pdfread.PaymentSlip) bool { return s.Primary })
	chosen := -1
	switch {
	case options.Slip != nil && *options.Slip >= 1 && *options.Slip <= int64(len(slips)):
		chosen = int(*options.Slip) - 1
	case options.Like != nil:
		if i := qrbill.MatchingSlip(values, *options.Like); i != nil {
			chosen = *i
		}
	case primary >= 0 && billed[primary] != nil:
		chosen = slices.Index(billed, nil)
	}
	if chosen < 0 {
		chosen = max(primary, 0)
	}
	return chosen, billed, nil
}

// extractionOf is the cached extraction of a stored document, reading the PDF
// when there is none.
func extractionOf(ctx context.Context, userID, documentID string, refresh bool) (pdfread.BillExtraction, error) {
	cacheMu.Lock()
	extraction, cached := cache[userID+":"+documentID]
	cacheMu.Unlock()
	if cached && !refresh {
		return extraction, nil
	}
	document, err := ReadDocument(ctx, userID, documentID)
	if err != nil {
		return extraction, err
	}
	read, err := pdfread.ExtractBillFromPDF(ctx, document.Bytes, pdfread.ExtractOptions{})
	if err != nil {
		return extraction, err
	}
	CacheExtraction(userID, documentID, *read)
	return *read, nil
}

// DraftForDocument is the extraction of a stored document as a form draft. A PDF
// that cannot be read yields no draft and the reason as a warning, so the user
// can still fill the form by hand. With several payment slips and none asked
// for, the draft is of the slip the reader prefills from, or once that has a
// bill, of the first one without.
func DraftForDocument(ctx context.Context, userID, documentID string, options DraftOptions) (DocumentDraft, error) {
	var none DocumentDraft
	extraction, err := extractionOf(ctx, userID, documentID, options.Refresh)
	if err != nil {
		var unreadable *pdfread.Error
		if !errors.As(err, &unreadable) {
			return none, err
		}
		log.Printf("bill extraction failed %s", unreadable.Code)
		return DocumentDraft{Extraction: Extraction{"none", []string{PDFErrorMessage(unreadable.Code)}}, Slips: []SlipOption{}}, nil
	}
	slips, source := extraction.Slips, extraction.Source
	if len(slips) < 2 {
		r := FromExtraction(extraction)
		return DocumentDraft{&r.Draft, Extraction{source, r.Warnings}, []SlipOption{}}, nil
	}
	chosen, billed, err := chooseSlip(ctx, userID, documentID, slips, options)
	if err != nil {
		return none, err
	}
	r := FromExtraction(forSlip(extraction, slips[chosen]))
	out := DocumentDraft{&r.Draft, Extraction{source, r.Warnings}, make([]SlipOption, len(slips))}
	for i, s := range slips {
		out.Slips[i] = SlipOption{
			Number: i + 1, Page: s.Page, Amount: qrbill.SlipValuesOf(s.QR).Amount, Currency: s.QR.Currency,
			CreditorName: s.QR.Creditor.Name, Reference: s.QR.Reference, Message: s.QR.Message,
			Selected: i == chosen, BillID: billed[i],
		}
	}
	return out, nil
}
