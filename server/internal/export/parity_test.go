package export

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"export/csv.csvAmount":           CsvAmount,
		"export/csv.toCsv":               ToCsv,
		"export/file-names.safeFileName": SafeFileName,
		"export/payments.paymentsCsv":    PaymentsCsv,
		"export/file-names.extensionOf":  ExtensionOf,
		"export/file-names.uniqueName": func(taken []string, base, ext string) string {
			return UniqueName(jsonx.NewSet(taken...), base, ext)
		},
	}, nil)
}
