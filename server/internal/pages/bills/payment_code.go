package bills

import (
	"errors"
	"log"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/pdfread"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func init() {
	web.RegisterEndpoint(web.Endpoint{
		Route:   "(app)/bills/[id]/payment-code",
		Methods: map[string]web.Handler{"GET": paymentCode},
	})
}

func paymentCode(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	bill, err := bills.ViewOf(e.Ctx, user.ID, e.Params["id"], today())
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	if bill.Status != "open" && bill.Status != "partially_paid" {
		return nil, web.NewError(404, "There is nothing to pay on this bill.")
	}
	code, found, err := bills.PaymentCodeOf(e.Ctx, user.ID, bill)
	if unreadable := (*pdfread.Error)(nil); errors.As(err, &unreadable) {
		log.Printf("bill extraction failed %s", unreadable.Code)
	} else if err != nil {
		return nil, web.OrNotFound(err)
	}
	if !found {
		return nil, web.NewError(404, "The QR code could not be read from the PDF.")
	}
	var body any = code
	if code == nil {
		body = web.M{"state": "changed"}
	}
	return web.JSON(200, body).Set("Cache-Control", "private, no-store"), nil
}
