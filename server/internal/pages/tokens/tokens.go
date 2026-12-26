// Package tokens answers where credentials are made and used: the API token and
// calendar settings, the OAuth authorization server's pages and endpoints, and
// the calendar feed.
package tokens

import (
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type categoryChoice struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parentId"`
}

// choices are what the restrictions of a credential are picked from, and how the
// owner confirms.
func choices(e *web.Event, userID string, data web.M) error {
	categories, err := ledger.ListCategories(e.Ctx, userID)
	if err != nil {
		return err
	}
	picks := make([]categoryChoice, len(categories))
	for i, c := range categories {
		picks[i] = categoryChoice{c.ID, c.Name, c.ParentID}
	}
	accounts, err := ledger.ListAccountNames(e.Ctx, userID)
	if err != nil {
		return err
	}
	mode, err := auth.AdminConfirmMode(e.Ctx, userID)
	data["categories"], data["accounts"], data["confirmMode"] = picks, accounts, mode
	return err
}

// accessFrom reads the access fields the token form and the consent page share.
func accessFrom(f *form.Form) auth.TokenAccess {
	in := auth.TokenAccess{Scopes: f.All("scope"), HiddenFields: f.All("hidden")}
	if f.Value("restrict") == "on" {
		in.CategoryIDs = f.All("categoryId")
	}
	if f.Value("restrictAccounts") == "on" {
		in.AccountIDs = f.All("accountId")
	}
	return in
}

// readAccess parses the access fields and the expiry, adding the problems to errors.
func readAccess(f *form.Form, p *form.Parser, connection bool) (auth.TokenAccess, form.Errors) {
	expires, problem := auth.ParseExpires(f.Value("expires"))
	in := accessFrom(f)
	in.ExpiresAt = expires
	access := auth.ParseCredentialAccess(p, in, connection)
	errors := p.Errors()
	if problem != "" {
		errors.Add("expires", problem)
	}
	return access, errors
}

// confirm checks the password (and code): nil when right, else the refused form or the failure.
func confirm(e *web.Event, userID string, in auth.CredentialConfirm, values any) (refused error) {
	sessionID := ""
	if e.Session != nil {
		sessionID = e.Session.ID
	}
	err := auth.ConfirmAdmin(e.Ctx, userID, sessionID, in.Password, in.Code, auth.APITokenConfirmLimiter)
	if err == nil {
		return nil
	}
	status, errors, ok := auth.ConfirmationRefusal(err)
	if !ok {
		return err
	}
	_, refused = web.Fail(status, web.M{"errors": errors, "values": values})
	return refused
}

// idAction is a form that names one credential, with fields of its own refused
// without an action name.
func idAction(action, field, done string, run func(e *web.Event, userID, id string) error) web.Action {
	return func(e *web.Event) (any, error) {
		user, err := e.RequireUser()
		if err != nil {
			return nil, err
		}
		f, err := e.Form()
		if err != nil {
			return nil, err
		}
		p := form.Parse(f)
		id := form.ID(p, field)
		if !p.OK() {
			return web.Fail(400, web.M{"errors": p.Errors()})
		}
		if err := run(e, user.ID, id); err != nil {
			return web.LedgerFailure(action, err, nil)
		}
		return web.M{done: true}, nil
	}
}
