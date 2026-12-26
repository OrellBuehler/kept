package accounts

import (
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// logo serves an institution's image. It was uploaded by a person, so the
// headers keep it from being anything but a picture.
func logo(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	stored, err := ledger.ReadInstitutionLogo(e.Ctx, user.ID, e.Params["id"])
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	etag := `"` + stored.Version + `"`
	res := web.NewResponse(200, stored.Mime, stored.Bytes)
	if e.Header.Get("If-None-Match") == etag {
		res = web.NewResponse(304, "", nil)
	} else {
		res.Set("Content-Length", strconv.Itoa(len(stored.Bytes)))
	}
	return res.Set("ETag", etag).
		Set("Cache-Control", "private, max-age=31536000, immutable").
		Set("X-Content-Type-Options", "nosniff").
		Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox").
		Set("Referrer-Policy", "no-referrer"), nil
}

func init() {
	web.RegisterEndpoint(web.Endpoint{Route: "(app)/institutions/[id]/logo", App: "institutions/[id]/logo", Methods: map[string]web.Handler{"GET": logo}})
}
