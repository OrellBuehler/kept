package tokens

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.OnReset(oauth.ResetLimiters)
	parity.RunRoutes(t, parity.Skip{
		"endpoint:calendar/[file]#GET @ GET /calendar/[token].ics > slows down an address that keeps trying wrong tokens #4":             "counts on wrong tokens the recording process saw before this request; TestLimits covers it",
		"http:POST /oauth/register @ registration endpoint > limits registrations per address #11":                                       "counts on registrations the recording process saw before this request; TestLimits covers it",
		"http:POST /oauth/token @ token and revocation endpoints: request shape > refuses a repeated parameter and an oversized body #2": "the recording keeps the form's fields, not the body whose size is limited; TestLimits covers it",
	}, "(app)/settings/api-tokens*", "(app)/settings/calendar*", "oauth/authorize*", "calendar/*",
		"http:* /oauth/*", "http:* /.well-known/*")
}
