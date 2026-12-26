package home

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.RunRoutes(t, nil, "(app)#*", "(app)?/*", "(app)/forecast*", "(app)/review*", "(app)/search*", "(app)/settings#*", "api/app/v1/reminders*", "api/search-index*")
}
