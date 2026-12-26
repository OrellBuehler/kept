package paymentfiles

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/version"
)

func TestParity(t *testing.T) {
	previous := version.Version
	version.Version = "0.9.0"
	defer func() { version.Version = previous }()
	parity.Run(t, parity.Funcs{
		"payment-files/addresses.fillAddressesFromDocuments": FillAddresses,
		"payment-files/pain001.buildPain001":                 BuildPain001,
		"payment-files/pain001.paymentKind":                  PaymentKind,
		"payment-files/pain001.paymentText":                  PaymentText,
		"payment-files/payment-files.createPaymentFile": func(ctx context.Context, userID string, in Input, now ...int64) (Created, error) {
			if len(now) > 0 {
				return createAt(ctx, userID, in, db.Instant(now[0]))
			}
			return Create(ctx, userID, in)
		},
		"payment-files/payment-files.discardPaymentFile": Discard,
		"payment-files/payment-files.executionDay":       ExecutionDay,
		"payment-files/payment-files.payableBills":       PayableBills,
		"payment-files/payment-files.payingAccounts":     PayingAccounts,
		"payment-files/payment-files.recentPaymentFiles": Recent,
	}, nil)
}
