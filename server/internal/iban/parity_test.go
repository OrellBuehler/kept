package iban_test

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"lib/iban.formatIban":    iban.Format,
		"lib/iban.isQrIban":      iban.IsQR,
		"lib/iban.isValidIban":   iban.Valid,
		"lib/iban.maskIban":      iban.Mask,
		"lib/iban.normalizeIban": iban.Normalize,
	}, nil)
}
