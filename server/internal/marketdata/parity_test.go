package marketdata

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"integrations/yahoo-finance.registerMarketData":   Register,
		"integrations/yahoo-finance.unregisterMarketData": Unregister,
	}, parity.Skip{
		"integrations/yahoo-finance/scheduler.runRefresh": "the quotes come from a fake provider inside the recording process; client_test.go covers the pass",
	})
}
