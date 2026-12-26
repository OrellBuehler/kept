package invest

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	// These searches are answered by a fake provider inside the recording process.
	skip := parity.Skip{}
	for _, id := range []string{"page:(app)/investments?/lookup @ investments page > lookup > returns matches from the provider once market data is on", "page:(app)/investments?/lookup @ investments page > lookup > needs the opt-in, a provider and a search text #3", "page:(app)/investments?/lookup @ investments page > lookup > shows a provider error's message when the search fails", "page:(app)/investments?/lookup @ investments page > lookup > hides the message of an unexpected error"} {
		skip[id] = "stubbed quote provider"
	}
	parity.RunRoutes(t, skip, "(app)/goals*", "(app)/investments*", "(app)/pillar-3a*", "api/pillar-3a*")
}
