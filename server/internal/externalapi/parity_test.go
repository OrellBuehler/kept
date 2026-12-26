package externalapi

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func init() { parity.OnReset(ResetLimiters) }

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"redaction.hiddenOf": HiddenOf,
		"redaction.hides":    Hides,
		"redaction.redactResult": func(table Redactions, id string, value any, hidden []string) (any, error) {
			return Redact(table, id, value, hidden)
		},
		"external-api/links.createLink": CreateLink,
		"external-api/links.linksByEntity": func(ctx context.Context, userID, entityType string, ids []string) (jsonx.Map[[]Link], error) {
			return LinksByEntity(ctx, userID, entityType, ids)
		},
		"external-api/links.sweepOrphanedLinks":            SweepOrphanedLinks,
		"external-api/payments.listUpcomingPaymentDtos":    ListUpcomingPayments,
		"external-api/transactions.listTransactionDetails": ListTransactionDetails,
	}, nil)
}

const stubRouter = "the test stands in its own router for SvelteKit's: the 405 and its Allow header are the stub's"

const requestLocal = "the recorded event carries the credential as a request local, which a replayed event cannot hold; the gate and the scope check are replayed through the http: calls"

var direct = parity.Skip{
	"endpoint:api/external/v1/bills#GET @ token authorization > /src/routes/api/external/v1/bills/+serv… GET rejects a token without bills:read with 403":                          requestLocal,
	"endpoint:api/external/v1/bills/[id]#GET @ token authorization > /src/routes/api/external/v1/bills/[id]/… GET rejects a token without bills:read with 403":                     requestLocal,
	"endpoint:api/external/v1/bills/[id]/links#GET @ token authorization > /src/routes/api/external/v1/bills/[id]/… GET rejects a token without bills:read with 403":               requestLocal,
	"endpoint:api/external/v1/bills/[id]/links#POST @ token authorization > /src/routes/api/external/v1/bills/[id]/… POST rejects a token without links:write with 403":            requestLocal,
	"endpoint:api/external/v1/transactions#GET @ token authorization > /src/routes/api/external/v1/transaction… GET rejects a token without transactions:read with 403":            requestLocal,
	"endpoint:api/external/v1/transactions/[id]#GET @ token authorization > /src/routes/api/external/v1/transaction… GET rejects a token without transactions:read with 403":       requestLocal,
	"endpoint:api/external/v1/transactions/[id]/links#GET @ token authorization > /src/routes/api/external/v1/transaction… GET rejects a token without transactions:read with 403": requestLocal,
	"endpoint:api/external/v1/transactions/[id]/links#POST @ token authorization > /src/routes/api/external/v1/transaction… POST rejects a token without links:write with 403":     requestLocal,
	"endpoint:api/external/v1/categories#GET @ token authorization > /src/routes/api/external/v1/categories/… GET rejects a token without categories:read with 403":                requestLocal,
	"endpoint:api/external/v1/payments/upcoming#GET @ token authorization > /src/routes/api/external/v1/payments/up… GET rejects a token without forecast:read with 403":           requestLocal,
	"endpoint:api/external/v1/recurring-series#GET @ token authorization > /src/routes/api/external/v1/recurring-s… GET rejects a token without recurring:read with 403":           requestLocal,
	"endpoint:api/external/v1/accounts#GET @ token authorization > /src/routes/api/external/v1/accounts/+s… GET rejects a token without accounts:read with 403":                    requestLocal,
	"endpoint:api/external/v1/links/[linkId]#DELETE @ token authorization > /src/routes/api/external/v1/links/[link… DELETE rejects a token without links:write with 403":          requestLocal,
}

func TestRoutes(t *testing.T) {
	web.NoOriginCheck = true
	defer func() { web.NoOriginCheck = false }()
	parity.RunRoutes(t, parity.Skip{"http:POST /api/external/v1/bills @ external API: access > answers unknown paths with JSON 404 and wrong methods with 405": stubRouter}, "http:* /api/external/v1/*")
	// The catch-all's recorded name is that of an export for every method at once,
	// which is registered per method here.
	parity.RunRoutes(t, direct, "api/external/v1/accounts*", "api/external/v1/bills*", "api/external/v1/categories*", "api/external/v1/links*",
		"api/external/v1/me*", "api/external/v1/payments*", "api/external/v1/recurring-series*", "api/external/v1/transactions*")
}
