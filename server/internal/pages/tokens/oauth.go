package tokens

import (
	"net/url"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/scopes"
	"github.com/OrellBuehler/kept/server/internal/web"
	"github.com/OrellBuehler/kept/server/internal/weburl"
)

// The authorization endpoint and its consent page (/oauth/authorize), for a
// signed-in owner (everyone else is sent to the login page and back).
//
// A request with OAuth parameters is validated and stored once, then the browser
// is sent to the same page with only the id of the stored request:
// `?consent=<id>`. The page and both actions work on that stored request, never
// on parameters the form carries.

const expiredSignIn = "This sign-in request has expired. Start again from the application."

var consentFields = []string{"expires", "restrict", "restrictAccounts"}

func loadConsent(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	query := weburl.Query(e.URL.RawQuery)
	if query.Has("client_id") {
		begun, err := oauth.BeginAuthorization(e.Ctx, user.ID, query, e.URL)
		if err != nil {
			return nil, err
		}
		switch begun.Kind {
		case oauth.Invalid:
			return web.Error(400, begun.Message)
		case oauth.Redirect:
			// The location is the client's own registered redirect URI (matched
			// against its registration), with the error added: the one external
			// redirect this app makes.
			return web.Redirect(303, begun.Location)
		}
		return web.Redirect(303, oauth.AuthorizePath+"?consent="+url.QueryEscape(begun.ID))
	}
	consent, err := oauth.LoadPendingConsent(e.Ctx, user.ID, query.Get("consent"))
	if err != nil {
		return nil, err
	}
	data := web.M{"consent": consent, "scopeGroups": oauth.ConnectionScopeGroups, "scopeConflicts": scopes.Conflicts}
	if consent == nil {
		// A plain form post (no JavaScript) runs the action first and then this
		// load, by which time the answered request is spent: the page then shows
		// the action's "continue" link, not an error.
		if e.Method == "POST" {
			data["accounts"], data["categories"], data["confirmMode"] = []any{}, []any{}, "password"
			return data, nil
		}
		return web.Error(400, expiredSignIn)
	}
	return data, choices(e, user.ID, data)
}

func approve(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values(consentFields...)
	consentID := f.Value("consent")
	pending, err := oauth.LoadPendingConsent(e.Ctx, user.ID, consentID)
	if err != nil {
		return nil, err
	}
	if pending == nil {
		return web.Fail(400, web.M{"errors": form.Error("form", expiredSignIn), "values": values})
	}

	p := form.Parse(f)
	access, errors := readAccess(f, p, true)
	// Only a grant that changes data needs the password: reading is what an
	// assistant is for, writing is what the owner should have to mean.
	writes := p.OK() && oauth.NeedsConfirmation(access.Scopes)
	var confirmation auth.CredentialConfirm
	if writes {
		check := form.Parse(f)
		confirmation = auth.ParseCredentialConfirm(check)
		errors = append(errors, check.Errors()...)
	}
	if len(errors) > 0 {
		return web.Fail(400, web.M{"errors": errors, "values": values})
	}
	if writes {
		// Cheap checks first: a refused form must not spend a TOTP step or recovery code.
		if refused := confirm(e, user.ID, confirmation, values); refused != nil {
			return nil, refused
		}
	}

	to, err := oauth.ApproveAuthorization(e.Ctx, user.ID, consentID, access, e.URL)
	if err != nil {
		return consentFailure(err, values)
	}
	return web.M{"approved": true, "redirectTo": to, "clientName": pending.ClientName}, nil
}

// consentFailure shows an expected error on the consent page, an expired request included.
func consentFailure(err error, values any) (any, error) {
	refusal := errs.As(err)
	if refusal == nil {
		return nil, err
	}
	field := refusal.Field
	if field == "" {
		field = "form"
	}
	return web.Fail(400, web.M{"errors": form.Error(field, refusal.Message), "values": values})
}

func deny(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	consentID := f.Value("consent")
	pending, err := oauth.LoadPendingConsent(e.Ctx, user.ID, consentID)
	if err != nil {
		return nil, err
	}
	to, err := oauth.DenyAuthorization(e.Ctx, user.ID, consentID, e.URL)
	if err != nil {
		return consentFailure(err, web.M{})
	}
	name := "the application"
	if pending != nil {
		name = pending.ClientName
	}
	return web.M{"denied": true, "redirectTo": to, "clientName": name}, nil
}

func metadata(document func(*url.URL) any) map[string]web.Handler {
	return map[string]web.Handler{
		"GET":     func(e *web.Event) (*web.Response, error) { return oauth.MetadataJSON(document(e.URL)), nil },
		"OPTIONS": oauth.Preflight,
	}
}

func init() {
	web.RegisterPage(web.Page{
		Route:   "oauth/authorize",
		Load:    loadConsent,
		Actions: map[string]web.Action{"approve": approve, "deny": deny},
	})
	for route, handle := range map[string]web.Handler{
		"oauth/register": oauth.HandleRegister, "oauth/token": oauth.HandleToken, "oauth/revoke": oauth.HandleRevoke,
	} {
		web.RegisterEndpoint(web.Endpoint{Route: route, Methods: map[string]web.Handler{"POST": handle, "OPTIONS": oauth.Preflight}})
	}
	authorizationServer := func(u *url.URL) any { return oauth.AuthorizationServerMetadata(u) }
	protectedResource := func(u *url.URL) any { return oauth.ProtectedResourceMetadata(u) }
	for route, document := range map[string]func(*url.URL) any{
		".well-known/oauth-authorization-server":       authorizationServer,
		".well-known/oauth-protected-resource":         protectedResource,
		".well-known/oauth-protected-resource/api/mcp": protectedResource,
	} {
		web.RegisterEndpoint(web.Endpoint{Route: route, Methods: metadata(document)})
	}
}
