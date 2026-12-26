package paperless

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/paperless"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.OnReset(paperless.ResetWebhookState)
	paperless.RetryDelays = nil
	skip := parity.Skip{}
	// Calls that need answers from Paperless.
	for _, id := range []string{
		"settings/paperless > after KEPT_SECRET_KEY changed > load does not throw and flags the connection",
		"settings/paperless > after KEPT_SECRET_KEY changed > sync records a code instead of throwing and sends nothing",
		"page:(app)/settings/paperless?/save @ settings/paperless > after KEPT_SECRET_KEY changed > saving with a blank token is refused; entering the token again repairs it #1",
		"page:(app)/settings/paperless?/save @ settings/paperless > after KEPT_SECRET_KEY changed > saving with a blank token is refused; entering the token again repairs it #3",
		"page:(app)/settings/paperless?/save @ settings/paperless > after KEPT_SECRET_KEY changed > can be disconnected",
		"settings/paperless > save refuses an address change to a server that does not have the linked documents",
		"page:(app)/settings/paperless?/setSource @ settings/paperless > setSource stores a tag or a supported saved view and rejects the rest #1",
		"page:(app)/settings/paperless?/setSource @ settings/paperless > setSource stores a tag or a supported saved view and rejects the rest #2",
		"page:(app)/settings/paperless?/setSource @ settings/paperless > setSource stores a tag or a supported saved view and rejects the rest #3",
		"page:(app)/settings/paperless?/setSource @ settings/paperless > setSource stores a tag or a supported saved view and rejects the rest #4",
		"page:(app)/settings/paperless?/syncNow @ settings/paperless > syncNow imports bills and shows the outcome in the load #2",
		"page:(app)/settings/paperless?/syncNow @ settings/paperless > toggle disables and enables, disconnect removes links but keeps the bills",
		"settings/paperless > test reports versions, and a readable failure for a wrong token",
		"settings/paperless > uploadReport > builds the report, uploads it and returns the upload",
		"settings/paperless > uploadReport > turns Paperless errors into a form message",
		"settings/paperless > uploadReport > uploads the same report only once",
		"POST /api/public/paperless/[token] > answers 202 immediately and imports the document afterwards",
		"POST /api/public/paperless/[token] > a repeated delivery does not create a second bill",
	} {
		skip[id] = "the answers come from a fake Paperless server inside the recording process; covered by the tests against a fake server"
	}
	parity.RunRoutes(t, skip, "(app)/settings/paperless*", "api/public/paperless*")
}
