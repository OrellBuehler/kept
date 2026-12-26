package holdings

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"investments/overview.investmentsOverview": func(ctx context.Context, userID, today string) (Investments, error) {
			return InvestmentsOverview(ctx, userID, today, visibility.Unrestricted)
		},
		"pillar3a/overview.pillar3aOverview": Pillar3aOverview,
	}, nil)
}
