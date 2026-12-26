package settings

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.RunRoutes(t, parity.Skip{
		"page:(app)/settings/notifications?/testChannel @ settings/notifications > sends a test message, toggles and deletes": "the test stubs fetch so that the webhook at a made-up host answers; delivery is covered in internal/notifications",
		"page:(app)/settings/market-data?/refresh @ settings/market-data > refreshes and returns the summary":                 "the quotes come from a fake provider inside the recording process; internal/investments covers the refresh",
	}, "(app)/settings/categories*", "(app)/settings/preferences*", "(app)/settings/notifications*", "(app)/settings/market-data*")
}
