package bills

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/pdfread"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
	"github.com/OrellBuehler/kept/server/internal/qrcode"
)

// PaymentCode is the QR code of a bill's PDF as a picture.
type PaymentCode struct {
	State string `json:"state"`
	SVG   string `json:"svg"`
	// Amount is what the code asks for, nil when it leaves the amount open.
	Amount    *int64 `json:"amount"`
	Remaining *int64 `json:"remaining"`
	Currency  string `json:"currency"`
}

// slipOfBill is the slip the bill pays with, -1 when that cannot be told: the
// amount may differ; IBAN, currency and reference may not.
func slipOfBill(slips []pdfread.PaymentSlip, bill qrbill.SlipValues) int {
	var at []int
	var fits []qrbill.SlipValues
	for i, s := range slips {
		if v := qrbill.SlipValuesOf(s.QR); qrbill.SameReference(v, bill) {
			at, fits = append(at, i), append(fits, v)
		}
	}
	if len(fits) == 1 {
		return at[0]
	}
	if i := qrbill.MatchingSlip(fits, bill); i != nil {
		return at[*i]
	}
	named := -1
	for i, v := range fits {
		if bill.Message == nil || v.Message == nil || *v.Message != *bill.Message {
			continue
		}
		if named >= 0 {
			return -1
		}
		named = at[i]
	}
	return named
}

// PaymentCodeOf has found false when the bill's PDF has no readable QR-bill code,
// and a nil code when none of its codes names the bill's IBAN, currency and
// reference.
func PaymentCodeOf(ctx context.Context, userID string, bill WithStatus) (code *PaymentCode, found bool, err error) {
	if bill.DocumentID == nil {
		return nil, false, nil
	}
	extraction, err := extractionOf(ctx, userID, *bill.DocumentID, false)
	if err != nil || len(extraction.Slips) == 0 {
		return nil, false, err
	}
	i := slipOfBill(extraction.Slips, *bill.SlipValues())
	if i < 0 {
		return nil, true, nil
	}
	slip := extraction.Slips[i]
	svg, err := qrcode.SVG(slip.Text)
	return &PaymentCode{"ok", svg, qrbill.SlipValuesOf(slip.QR).Amount, bill.Remaining, bill.Currency}, true, err
}
