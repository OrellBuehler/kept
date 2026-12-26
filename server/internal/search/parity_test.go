package search

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"search/device-index.searchIndex": func(ctx context.Context, userID string, o struct {
			Today string `json:"today"`
		}) (*Index, error) {
			return DeviceIndex(ctx, userID, o.Today)
		},
		"search/search.searchEverything": Everything,
	}, nil)
}
