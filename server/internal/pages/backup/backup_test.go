package backup

import (
	"os"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	// The calls were recorded on SQLite; on PostgreSQL every page here answers differently.
	if os.Getenv("KEPT_PARITY_POSTGRES") != "" {
		t.Skip("backups copy the SQLite file")
	}
	parity.RunRoutes(t, parity.Skip{
		// The one call that downloads: its token lived in the memory of the recording process.
		"0WFbB3HTbLqjCFYs5v4eZLmX": "needs a one-time token issued in the recording process; covered by download_test.go",
	}, "(app)/admin/backup*")
}
