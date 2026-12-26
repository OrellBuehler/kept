package accounts

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.RunRoutes(t, parity.Skip{}, "(app)/accounts#*", "(app)/accounts?/*", "(app)/accounts/[id]#*", "(app)/accounts/[id]?/*",
		"(app)/payments*", "(app)/institutions*")
}
