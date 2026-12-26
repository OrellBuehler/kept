package bills

import (
	"errors"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func init() {
	web.RegisterEndpoint(web.Endpoint{
		Route:   "api/bills/read-code",
		App:     "bills/read-code",
		Methods: map[string]web.Handler{"POST": readCode},
	})
}

// readCode reads the text of a QR-bill code. Nothing is stored; the text is never logged.
func readCode(e *web.Event) (*web.Response, error) {
	const notAQRBill = "This is not a Swiss QR-bill."
	if _, err := e.RequireUser(); err != nil {
		return nil, err
	}
	v, err := web.ReadJSON(e, 20_000)
	if err != nil {
		return nil, err
	}
	body, _ := v.(map[string]any)
	text, ok := body["text"].(string)
	if !ok {
		return nil, web.NewError(400, "Expected a JSON object with a text")
	}
	if js.Len(text) > 2000 {
		return nil, web.NewError(422, notAQRBill)
	}
	draft, err := bills.DraftFromQRText(text)
	if wrong := (*qrbill.ParseError)(nil); errors.As(err, &wrong) {
		if wrong.Field == "header" {
			return nil, web.NewError(422, notAQRBill)
		}
		return nil, web.NewError(422, "The QR-bill code is invalid ("+wrong.Field+"). Enter the bill by hand.")
	}
	if err != nil {
		return nil, err
	}
	return web.JSON(200, draft), nil
}
