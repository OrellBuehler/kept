package preferences

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"preferences.getPreferences": Get,
		"preferences.updatePreferences": func(ctx context.Context, userID string, patch json.RawMessage) (Preferences, error) {
			return Update(ctx, userID, func(p *Preferences) { _ = json.Unmarshal(patch, p) })
		},
	}, nil)
}
