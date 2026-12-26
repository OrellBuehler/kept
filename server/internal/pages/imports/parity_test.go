package imports

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.RunRoutes(t, nil, "(app)/import#*", "(app)/import?/*", "(app)/import/*", "(app)/accounts/[id]/imports*", "api/imports*")
}
