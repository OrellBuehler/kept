package inbox

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"inbox/inbox.setLastScan": SetLastScan,
	}, parity.Skip{
		"inbox/inbox.scanInbox": "the files of the recorded watch folder are not captured; covered by inbox_test.go",
	})
}
