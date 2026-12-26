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
	"fjRQ6mMwnadP_M99THoKIij9": unrecorded,
	"_cs5cng8f1CU5YvdBw6Oq6Ut": unrecorded,
	"eNs5Vt4yEI7od19Kst7eFpSa": unrecorded,
	"iO_VsvS4t0CEaSArpyd9fw7s": unrecorded,
	"AOcsFn0TXe78VgLyd4fDK21c": unrecorded,
	"Xm8lXMceJ_VbyLeDcXH-kU27": unrecorded,
}

func TestRoutes(t *testing.T) {
	previous := version.Version
	version.Version, web.NoOriginCheck = "0.9.0", true
	defer func() { version.Version, web.NoOriginCheck = previous, false }()
	parity.RunRoutes(t, limited, "http:* /api/mcp*")
	parity.RunRoutes(t, nil, "api/mcp*")
}
