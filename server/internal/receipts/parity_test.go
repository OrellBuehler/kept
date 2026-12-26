package receipts

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"receipts/receipts.addReceipt":    Add,
		"receipts/receipts.listReceipts":  List,
		"receipts/receipts.readReceipt":   Read,
		"receipts/receipts.receiptCounts": Counts,
		"receipts/receipts.removeReceipt": Remove,
	}, nil)
}
