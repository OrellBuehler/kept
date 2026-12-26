package safenet

import (
	"context"
	"net/http"
	"os"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func useEnv(env map[string]string) {
	os.Unsetenv("KEPT_NOTIFY_BLOCK_PRIVATE")
	os.Unsetenv("KEPT_ALLOW_PRIVATE_NETWORK")
	for k, v := range env {
		os.Setenv(k, v)
	}
}

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"net/ip.ipv6Bytes": func(address string) any {
			if b := IPv6Bytes(address); b != nil {
				return b
			}
			return nil
		},
		"net/private-network.isPrivateAddress":     IsPrivateAddress,
		"net/private-network.isPrivateLiteralHost": IsPrivateLiteralHost,
		"net/private-network.privateNetworkAllowedForUser": func(ctx context.Context, userID string, env map[string]string) (bool, error) {
			useEnv(env)
			return PrivateNetworkAllowedForUser(ctx, userID)
		},
		"net/private-network.privateNetworkAllowed": func(role string, env map[string]string) bool {
			useEnv(env)
			return PrivateNetworkAllowed(role)
		},
		"net/pinned-fetch.pinnedFetch": func(ctx context.Context, url string) error {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return err
			}
			res, err := PinnedFetch(req, Options{})
			if err == nil {
				res.Body.Close()
			}
			return err
		},
	}, parity.Skip{
		"net/pinned-fetch.requestPinned": "every call talks to a server the recording test started on a random port; covered by fetch_test.go",
	})
}
