package invest

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	// These searches are answered by a fake provider inside the recording process.
	skip := parity.Skip{}
	for _, id := range []string{"lE85oW9Z-B5PFB6L4klhlqlw", "KTxXkjAwSl3o3UiIG4MIQyuc", "qgh3bOiK8UnOlL1eMW2v-VIi", "8bNYJnBYryfTxuBcXYO4izJU"} {
		skip[id] = "stubbed quote provider"
	}
	parity.RunRoutes(t, skip, "(app)/goals*", "(app)/investments*", "(app)/pillar-3a*", "api/pillar-3a*")
}
