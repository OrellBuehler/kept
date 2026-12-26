package mcp

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/version"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func init() {
	parity.OnReset(ResetLimiters)
	parity.OnReset(externalapi.ResetLimiters)
}

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"mcp/gate.mcpChallenge": Challenge,
	}, nil)
}

const unrecorded = "the limit was reached by earlier requests of the same test that are not in the recording; limiters are reset before each case"

var limited = parity.Skip{
	"http:POST /api/mcp @ mcp gate: authentication > counts refused tokens per address and tells the address to back off #21":                           unrecorded,
	"http:POST /api/mcp @ mcp gate: authentication > counts refused tokens per address and tells the address to back off #22":                           unrecorded,
	"http:POST /api/mcp @ mcp gate: authentication > limits each token's requests per minute, per token #1":                                             unrecorded,
	"http:POST /api/mcp @ mcp gate: OAuth access tokens > limits each connection's requests per minute, per connection #1":                              unrecorded,
	"http:POST /api/mcp @ mcp gate: OAuth access tokens > counts refused access tokens per address, like refused API tokens, and shares the budget #21": unrecorded,
	"http:POST /api/mcp @ mcp gate: OAuth access tokens > counts refused access tokens per address, like refused API tokens, and shares the budget #22": unrecorded,
}

func TestRoutes(t *testing.T) {
	previous := version.Version
	version.Version, web.NoOriginCheck = "0.9.0", true
	defer func() { version.Version, web.NoOriginCheck = previous, false }()
	parity.RunRoutes(t, limited, "http:* /api/mcp*")
	parity.RunRoutes(t, nil, "api/mcp*")
}
