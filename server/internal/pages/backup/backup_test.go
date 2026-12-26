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
		"endpoint:(app)/admin/backup/download#GET @ backup download > serves the database once after confirmation and records it #1": "needs a one-time token issued in the recording process; covered by download_test.go",
	}, "(app)/admin/backup*")
}
