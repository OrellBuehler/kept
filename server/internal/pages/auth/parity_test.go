package authpages_test

import (
	"testing"

	_ "github.com/OrellBuehler/kept/server/internal/pages/auth"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/version"
)

func TestParity(t *testing.T) {
	version.Version = "0.9.0"
	const filled = "the rate limit was filled by the earlier requests of the recorded test; TestSignInLimits covers it"
	parity.RunRoutes(t, parity.Skip{
		"page:(app)/settings/security#load @ settings/security > load shows enrolment secret only while pending and never leaks key material #2":            "the QR image of the enrolment comes from another PNG encoder; TestQREncode compares the symbol",
		"endpoint:api/app/v1/auth/login#POST @ app API: sign-in limits > answers 429 with Retry-After and a JSON message after repeated wrong passwords #2": filled,
		"endpoint:api/app/v1/auth/verify#POST @ app API: sign-in limits > answers 429 with Retry-After for repeated wrong codes #6":                         filled,
	},
		"login*", "logout*", "(app)/settings/security*", "(app)/settings/account*", "(app)/admin/users*",
		"api/auth/passkey/*", "api/app/v1/auth/*", "api/app/v1/server*", "api/app/v1/session*")
}
