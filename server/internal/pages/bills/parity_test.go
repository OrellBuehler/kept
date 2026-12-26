package bills

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/version"
)

func TestParity(t *testing.T) {
	version.Version = "0.9.0"
	parity.RunRoutes(t, nil, "(app)/bills*", "api/bills/*")
}
