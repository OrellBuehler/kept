package tokens

import (
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/scopes"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var tokenFields = []string{"name", "expires", "restrict", "restrictAccounts"}

func loadTokens(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	tokens, err := auth.ListAPITokens(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	connections, err := oauth.ListConnections(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	data := web.M{
		"tokens": tokens,
		// Apps connected through sign-in (OAuth), newest first.
		"connections":    connections,
		"scopes":         scopes.All,
		"scopeGroups":    scopes.Groups,
		"scopeConflicts": scopes.Conflicts,
	}
	return data, choices(e, user.ID, data)
}

func createToken(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values(tokenFields...)
	p := form.Parse(f)
	name := auth.ParseTokenName(p, f.Value("name"))
	access, errors := readAccess(f, p, false)
	check := form.Parse(f)
	confirmation := auth.ParseCredentialConfirm(check)
	errors = append(errors, check.Errors()...)
	if len(errors) > 0 {
		return web.Fail(400, web.M{"errors": errors, "values": values})
	}

	// Cheap checks first: a refused form must not spend a TOTP step or recovery code.
	if refused := confirm(e, user.ID, confirmation, values); refused != nil {
		return nil, refused
	}
	created, err := auth.CreateAPIToken(e.Ctx, user.ID, auth.NewAPIToken{Name: name, TokenAccess: access})
	if err != nil {
		return web.LedgerFailure("create", err, values)
	}
	return web.M{"created": true, "token": created.Token, "name": created.Info.Name}, nil
}

// hiddenAction changes what a credential must not see.
func hiddenAction(action, field, done string, update func(e *web.Event, userID, id string, hidden []string) error) web.Action {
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
		hidden, known := auth.ParseHiddenChoice(f.All("hidden"))
		if !p.OK() || !known {
			return web.Fail(400, web.M{"errors": form.Error("form", "Choose from the list.")})
		}
		if err := update(e, user.ID, id, hidden); err != nil {
			return web.LedgerFailure(action, err, nil)
		}
		return web.M{done: true}, nil
	}
}

func renameConnection(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	p := form.Parse(f)
	id := form.ID(p, "connectionId")
	name := p.Str("name").Max(200).Get()
	if !p.OK() {
		return web.Fail(400, web.M{"errors": p.Errors()})
	}
	if err := oauth.RenameConnection(e.Ctx, user.ID, id, name); err != nil {
		return web.LedgerFailure("renameConnection", err, nil)
	}
	return web.M{"renamedConnection": true}, nil
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/settings/api-tokens",
		Load:  loadTokens,
		Actions: map[string]web.Action{
			"create": createToken,
			"revoke": idAction("revoke", "tokenId", "revoked", func(e *web.Event, userID, id string) error {
				return auth.RevokeAPIToken(e.Ctx, userID, id)
			}),
			"updateHidden": hiddenAction("updateHidden", "tokenId", "updatedHidden", func(e *web.Event, userID, id string, hidden []string) error {
				return auth.UpdateAPITokenHiddenFields(e.Ctx, userID, id, hidden)
			}),
			"updateConnectionHidden": hiddenAction("updateConnectionHidden", "connectionId", "updatedConnectionHidden", func(e *web.Event, userID, id string, hidden []string) error {
				return oauth.UpdateConnectionHiddenFields(e.Ctx, userID, id, hidden)
			}),
			"revokeConnection": idAction("revokeConnection", "connectionId", "revokedConnection", func(e *web.Event, userID, id string) error {
				return oauth.RevokeConnection(e.Ctx, userID, id)
			}),
			"renameConnection": renameConnection,
		},
	})
}
