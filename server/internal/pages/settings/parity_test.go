package settings

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.RunRoutes(t, parity.Skip{
		"TzVjdMU7OhCpMje_SiTm29n4": "the test stubs fetch so that the webhook at a made-up host answers; delivery is covered in internal/notifications",
		"KtuGH8q3zFGZgCiuvD-IcYOA": "the quotes come from a fake provider inside the recording process; internal/investments covers the refresh",
	}, "(app)/settings/categories*", "(app)/settings/preferences*", "(app)/settings/notifications*", "(app)/settings/market-data*")
}
