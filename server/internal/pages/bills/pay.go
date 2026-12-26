package bills

import (
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/paymentfiles"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/bills/pay",
		App:   "bills/pay",
		Load:  pay,
		Actions: map[string]web.Action{
			"fillAddresses": fillAddresses,
			"saveAddress": web.FormAction("saveAddress", nil, paymentfiles.ParseNewAddress,
				func(e *web.Event, userID string, in paymentfiles.NewAddress) (web.M, error) {
					saved, err := bills.SetCreditorAddress(e.Ctx, userID, in.BillID, in.Address, func(now bills.View) bool {
						current := ""
						if now.CreditorIBAN != nil {
							current = *now.CreditorIBAN
						}
						return current != in.CreditorIBAN
					})
					if err == nil && !saved {
						err = errs.New(errs.Conflict, "The IBAN of this bill has changed. Reload the page and try again.")
					}
					return nil, err
				}),
			"discardFile": web.FormAction("discardFile", nil, func(p *form.Parser) string { return form.ID(p, "id") },
				func(e *web.Event, userID, id string) (web.M, error) {
					return nil, paymentfiles.Discard(e.Ctx, userID, id)
				}),
		},
	})
	web.RegisterEndpoint(web.Endpoint{
		Route:   "(app)/bills/pay/file",
		App:     "bills/pay/file",
		AppForm: true,
		Methods: map[string]web.Handler{"POST": paymentFile},
	})
}

func pay(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	payable, err := paymentfiles.PayableBills(e.Ctx, user.ID, today())
	if err != nil {
		return nil, err
	}
	from, err := paymentfiles.PayingAccounts(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	asked, preselected := e.URL.Query()["bill"], []string{}
	for _, b := range payable.Bills {
		if slices.Contains(asked, b.ID) {
			preselected = append(preselected, b.ID)
		}
	}
	name, err := paymentfiles.LastDebtorName(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if name == nil {
		name = &user.Username
		if user.DisplayName != nil && *user.DisplayName != "" {
			name = user.DisplayName
		}
		name = new(js.Head(*name, 70))
	}
	recent, err := paymentfiles.Recent(e.Ctx, user.ID)
	return web.M{
		"today": today(), "bills": payable.Bills, "paidCheckFailed": payable.PaidCheckFailed, "preselected": preselected,
		"accounts": from.Accounts, "defaultAccountId": from.DefaultAccountID, "debtorName": name, "recentFiles": recent,
	}, err
}

func fillAddresses(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	p := form.Parse(f)
	ids := paymentfiles.ParseBillIDs(p, f.All("billIds"))
	if !p.OK() {
		messages := []string{}
		for _, i := range p.Issues() {
			messages = append(messages, i.Message)
		}
		return web.Refuse("fillAddresses", form.Errors{{Field: "form", Messages: messages}}, web.M{})
	}
	result, err := paymentfiles.FillAddresses(e.Ctx, user.ID, ids)
	if err != nil {
		return nil, err
	}
	return web.Done("fillAddresses", web.M{"filled": result.Filled, "notFound": result.NotFound}), nil
}

// paymentFile is a POST, not a link: creating a file records that its bills are in one.
func paymentFile(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	refuse := func(status int, message string) (*web.Response, error) {
		return web.JSON(status, jsonx.Object{{Key: "message", Value: message}}), nil
	}
	if !strings.Contains(e.Header.Get("Content-Type"), "form") {
		return refuse(400, "Send the form.")
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	in, p := paymentfiles.Parse(f)
	if !p.OK() {
		return refuse(400, p.Issues()[0].Message)
	}
	file, err := paymentfiles.Create(e.Ctx, user.ID, in)
	if refused := errs.As(err); refused != nil {
		if refused.Code == errs.Conflict {
			return refuse(409, refused.Message)
		}
		return refuse(400, refused.Message)
	}
	if err != nil {
		return nil, err
	}
	return web.NewResponse(200, "application/xml; charset=utf-8", []byte(file.XML)).
		Set("Content-Disposition", `attachment; filename="`+file.FileName+`"`).
		Set("Cache-Control", "no-store"), nil
}
