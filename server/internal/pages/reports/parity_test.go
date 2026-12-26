package reports

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.RunRoutes(t, nil, "(app)/reports*")
}
