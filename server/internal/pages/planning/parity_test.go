package planning

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.RunRoutes(t, nil, "(app)/recurring*", "(app)/taxes*", "(app)/pension*")
}
