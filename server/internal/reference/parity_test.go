package reference_test

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"lib/references.detectReference":    reference.Detect,
		"lib/references.formatReference":    reference.Format,
		"lib/references.isValidQrr":         reference.ValidQRR,
		"lib/references.isValidScor":        reference.ValidSCOR,
		"lib/references.normalizeReference": reference.Normalize,
	}, nil)
}
