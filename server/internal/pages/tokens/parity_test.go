package tokens

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.OnReset(oauth.ResetLimiters)
	parity.RunRoutes(t, parity.Skip{
		"9XNKQ6R5-IEzIMZiTuUxPEtb": "counts on wrong tokens the recording process saw before this request; TestLimits covers it",
		"1jabz1z4mf2o0kzm2z8XixXS": "counts on registrations the recording process saw before this request; TestLimits covers it",
		"LSfp3Uo-4y2-UxB_H6ZbAMYP": "the recording keeps the form's fields, not the body whose size is limited; TestLimits covers it",
	}, "(app)/settings/api-tokens*", "(app)/settings/calendar*", "oauth/authorize*", "calendar/*",
		"http:* /oauth/*", "http:* /.well-known/*")
}
