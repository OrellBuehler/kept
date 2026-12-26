package qrbill_test

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"bills/qr-bill.parseBillInformation": qrbill.ParseBillInformation,
		"bills/qr-bill.parseQrBillPayload":   qrbill.ParsePayload,
		"bills/slips.billsBySlip":            qrbill.BillsBySlip,
		"bills/slips.matchingSlip":           qrbill.MatchingSlip,
		"bills/text-extract.extractFromText": qrbill.ExtractFromText,
		"lib/bill-slips.slipsWarning":        qrbill.SlipsWarning,
	}, nil)
}
