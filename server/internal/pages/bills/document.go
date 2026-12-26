package bills

import (
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var rfc5987 = strings.NewReplacer("'", "%27", "(", "%28", ")", "%29", "*", "%2A")

func init() {
	web.RegisterEndpoint(web.Endpoint{
		Route:   "(app)/bills/[id]/document",
		App:     "bills/[id]/document",
		Methods: map[string]web.Handler{"GET": document},
	})
}

func document(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	bill, err := bills.Get(e.Ctx, user.ID, e.Params["id"])
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	if bill.DocumentID == nil {
		return nil, web.NewError(404, "This bill has no document.")
	}
	d, err := bills.ReadDocument(e.Ctx, user.ID, *bill.DocumentID)
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	return web.NewResponse(200, "application/pdf", d.Bytes).
		Set("Content-Length", strconv.Itoa(len(d.Bytes))).
		Set("Content-Disposition", "inline; filename*=UTF-8''"+rfc5987.Replace(js.EncodeURIComponent(d.Meta.FileName))).
		Set("X-Content-Type-Options", "nosniff").
		Set("Content-Security-Policy", "default-src 'none'; object-src 'none'; frame-ancestors 'self'").
		Set("Cache-Control", "private, no-store").
		Set("Referrer-Policy", "no-referrer"), nil
}
