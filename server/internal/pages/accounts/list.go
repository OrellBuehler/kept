package accounts

import (
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var institutionFields = []string{"name", "bic", "color", "websiteUrl"}

// readLogoUpload is the uploaded logo, nil for none, refused when it cannot be stored.
func readLogoUpload(f *form.Form) ([]byte, error) {
	file := f.File("logo")
	if file == nil || len(file.Data) == 0 {
		return nil, nil
	}
	_, err := ledger.PrepareLogo(file.Data)
	return file.Data, err
}

// submitted is the signed-in user and the form of an action.
func submitted(e *web.Event) (userID string, f *form.Form, err error) {
	user, err := e.RequireUser()
	if err != nil {
		return "", nil, err
	}
	f, err = e.Form()
	return user.ID, f, err
}

func createInstitution(e *web.Event) (any, error) {
	userID, f, err := submitted(e)
	if err != nil {
		return nil, err
	}
	const action = "createInstitution"
	values := f.Values(institutionFields...)
	in, problems := parsed(f, ledger.ParseInstitution)
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	logo, err := readLogoUpload(f)
	if err != nil {
		return web.LedgerFailure(action, err, values)
	}
	created, err := ledger.CreateInstitution(e.Ctx, userID, in)
	if err != nil {
		return web.LedgerFailure(action, err, values)
	}
	if logo != nil {
		_, err = ledger.SetInstitutionLogo(e.Ctx, userID, created.ID, logo)
	}
	return outcome(action, err, values, web.M{"id": created.ID})
}

type institutionUpdate struct {
	ID    string
	Input ledger.InstitutionInput
}

func updateInstitution(e *web.Event) (any, error) {
	userID, f, err := submitted(e)
	if err != nil {
		return nil, err
	}
	const action = "updateInstitution"
	values := f.Values(append([]string{"id"}, institutionFields...)...)
	in, problems := parsed(f, func(p *form.Parser) institutionUpdate {
		input := ledger.ParseInstitution(p)
		return institutionUpdate{form.ID(p, "id"), input}
	})
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	logo, err := readLogoUpload(f)
	if err != nil {
		return web.LedgerFailure(action, err, values)
	}
	// Apps released before the field post no websiteUrl; that keeps the stored link.
	in.Input.WebsiteURL.Set = f.Has("websiteUrl")
	if _, err := ledger.UpdateInstitution(e.Ctx, userID, in.ID, in.Input); err != nil {
		return web.LedgerFailure(action, err, values)
	}
	if logo != nil {
		_, err = ledger.SetInstitutionLogo(e.Ctx, userID, in.ID, logo)
	} else if f.Value("removeLogo") == "1" {
		err = ledger.RemoveInstitutionLogo(e.Ctx, userID, in.ID)
	}
	return outcome(action, err, values, web.M{"id": in.ID})
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/accounts",
		App:   "accounts",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			institutions, err := ledger.ListInstitutions(e.Ctx, user.ID)
			if err != nil {
				return nil, err
			}
			accounts, err := ledger.ListAccounts(e.Ctx, user.ID, "")
			return web.M{"institutions": institutions, "accounts": accounts}, err
		},
		Actions: map[string]web.Action{
			"createInstitution": createInstitution,
			"updateInstitution": updateInstitution,
			"deleteInstitution": web.FormAction("deleteInstitution", []string{"id"}, one("id"),
				func(e *web.Event, userID, id string) (web.M, error) {
					return web.M{"id": id}, ledger.DeleteInstitution(e.Ctx, userID, id)
				}),
			"createAccount": web.FormAction("createAccount", accountFields, ledger.ParseAccount,
				func(e *web.Event, userID string, in ledger.AccountInput) (web.M, error) {
					return accountID(ledger.CreateAccount(e.Ctx, userID, in))
				}),
		},
	})
}

func accountID(a *ledger.AccountView, err error) (web.M, error) {
	if err != nil {
		return nil, err
	}
	return web.M{"id": a.ID}, nil
}
