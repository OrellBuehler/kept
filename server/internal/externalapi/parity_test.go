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
	"NZ-OVwcsV85cVQzdSEMxKO0G": requestLocal,
	"m_t53kuetAiQuIY0LIW1KJ6d": requestLocal,
	"9F5yOoe7c1KEjKo1mGPWRftt": requestLocal,
	"CE17kPcwGqPsjra8K8jySIbf": requestLocal,
	"FhAnz1iFeKcuQgeblGWMr8cm": requestLocal,
	"dSJAjqDlnsQKsYkMo257ebA6": requestLocal,
	"3SoRx-l_Z5UaxAojRt8WRr1s": requestLocal,
	"bHJqZWN56gOc1EXM8B7NLX9N": requestLocal,
	"Om5bfLY3oHMStUlboGYTQOyO": requestLocal,
	"rYl4lY9T69p1Ko3OAxLbd_ei": requestLocal,
	"OzlMqERY5QQ5WOkv94frzYpn": requestLocal,
	"61Z778OAjCd4DHjekGIHGguK": requestLocal,
	"CvQw6mPeNt0hwLvcMEAHTJGT": requestLocal,
}

func TestRoutes(t *testing.T) {
	web.NoOriginCheck = true
	defer func() { web.NoOriginCheck = false }()
	parity.RunRoutes(t, parity.Skip{"kgSlRfEcktHf5K94g_ibZnMZ": stubRouter}, "http:* /api/external/v1/*")
	// The catch-all's recorded name is that of an export for every method at once,
	// which is registered per method here.
	parity.RunRoutes(t, direct, "api/external/v1/accounts*", "api/external/v1/bills*", "api/external/v1/categories*", "api/external/v1/links*",
		"api/external/v1/me*", "api/external/v1/payments*", "api/external/v1/recurring-series*", "api/external/v1/transactions*")
}
