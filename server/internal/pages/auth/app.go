package authpages

import (
	"fmt"
	"net/url"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/version"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// apiLevel is the version of the /api/app/v1 contract; raised when an app has
// to know that something was added.
const apiLevel = 1

func formEncode(s string) string { return url.QueryEscape(s) }

// appBody reads and checks a JSON body of the app API; the response is the
// refusal to send instead.
func appBody[T any](e *web.Event, parse func(p *form.Parser) T) (T, *web.Response) {
	var zero T
	m, no := web.ReadAppBody(e)
	if no != nil {
		return zero, no
	}
	p := form.ParseJSON(m)
	in := parse(p)
	if !p.OK() {
		return zero, web.Message(400, p.Issues()[0].Message)
	}
	return in, nil
}

func tooMany(gate *auth.Attempt) *web.Response {
	return web.TooManyRequests(gate.RetryAfterMs, fmt.Sprintf("Too many attempts, try again in %d minutes.", gate.RetryAfterMinutes))
}

func tooManyAfter(err error, minutes int64) *web.Response {
	return web.TooManyRequests(minutes*60_000, err.Error())
}

func signedIn(login *auth.LoginResult) *web.Response {
	return web.JSON(200, jsonx.Object{{Key: "status", Value: "ok"}, {Key: "token", Value: login.Token},
		{Key: "expiresAt", Value: login.Session.ExpiresAt.ISO()}, {Key: "user", Value: login.User}})
}

// appBrowser starts a sign-in through the browser, for what the app's own form
// cannot do (passkeys, a password manager that fills by web address). The app
// opens the path on this server in a browser, the user signs in there and
// approves, and the browser returns to the app with a one-time code, which the
// app trades with the request and the secret for a session. The secret never
// leaves the app and the code only reaches the device the approval happened on:
// neither alone is worth anything.
func appBrowser(e *web.Event) (*web.Response, error) {
	if gate := auth.AppSignInLimiter.Acquire("start", auth.ClientKey(e.Address)); !gate.Allowed {
		return tooMany(gate), nil
	}
	started, err := auth.CreateAppSignIn(e.Ctx, db.Now())
	if err != nil {
		return nil, err
	}
	return web.JSON(200, jsonx.Object{{Key: "request", Value: started.Request}, {Key: "secret", Value: started.Secret},
		{Key: "path", Value: "/login/app?request=" + js.EncodeURIComponent(started.Request)},
		{Key: "expiresAt", Value: started.ExpiresAt.ISO()}}), nil
}

// appToken is the last step of a sign-in through the browser. 409 while it is
// not approved yet, 410 when it expired, was used, or secret or code are not
// its own.
func appToken(e *web.Event) (*web.Response, error) {
	if gate := auth.AppSignInLimiter.Acquire("token", auth.ClientKey(e.Address)); !gate.Allowed {
		return tooMany(gate), nil
	}
	in, no := appBody(e, func(p *form.Parser) [3]string {
		text := func(name string) string { return p.Str(name).Min(1).Max(200).Get() }
		return [3]string{text("request"), text("secret"), text("code")}
	})
	if no != nil {
		return no, nil
	}
	taken, err := auth.TakeAppSignIn(e.Ctx, in[0], in[1], in[2], db.Now())
	if err != nil {
		return nil, err
	}
	if taken == nil {
		return web.Message(410, signInExpired), nil
	}
	if taken.Pending {
		return web.Message(409, "Finish signing in in the browser first."), nil
	}
	result, err := auth.IssueLogin(e.Ctx, taken.UserID, "browser")
	if err != nil {
		return nil, err
	}
	return signedIn(result), nil
}

// appLogin signs an app in: a session token the app sends as bearer token from
// then on, or a pending token when the account needs a code (then auth/verify).
// It shares the login rate limits with the web.
func appLogin(e *web.Event) (*web.Response, error) {
	in, no := appBody(e, auth.ParseCredentials)
	if no != nil {
		return no, nil
	}
	result, err := auth.Authenticate(e.Ctx, in.Username, in.Password, auth.ClientKey(e.Address))
	if minutes, limited := auth.RetryAfterMinutes(err); limited {
		return tooManyAfter(err, minutes), nil
	}
	if err != nil {
		return nil, err
	}
	if result == nil {
		return web.Message(401, "Invalid username or password."), nil
	}
	if result.Pending == nil {
		return signedIn(result.Login), nil
	}
	pending, err := auth.GetPendingLogin(e.Ctx, result.Pending.Token, db.Now())
	if err != nil {
		return nil, err
	}
	totp := true
	if pending != nil {
		status, err := auth.GetTwoFactorStatus(e.Ctx, pending.UserID)
		if err != nil {
			return nil, err
		}
		totp = status.TotpEnabled
	}
	// totp is false for an account that only has passkeys: the app cannot use
	// those, a recovery code is the way in.
	return web.JSON(200, jsonx.Object{{Key: "status", Value: "second_factor"}, {Key: "pendingToken", Value: result.Pending.Token},
		{Key: "expiresAt", Value: result.Pending.ExpiresAt.ISO()}, {Key: "totp", Value: totp}}), nil
}

// appVerify is the second sign-in step: an authenticator or recovery code for
// the pending token of auth/login.
func appVerify(e *web.Event) (*web.Response, error) {
	in, no := appBody(e, func(p *form.Parser) [2]string {
		return [2]string{p.Str("pendingToken").Min(1).Max(200).Get(), auth.CodeField(p, "code")}
	})
	if no != nil {
		return no, nil
	}
	result, err := auth.CompleteSecondFactor(e.Ctx, in[0], in[1], auth.ClientKey(e.Address))
	if minutes, limited := auth.RetryAfterMinutes(err); limited {
		return tooManyAfter(err, minutes), nil
	}
	if errs.Is(err, auth.PendingExpired) {
		return web.Message(410, err.Error()), nil
	}
	if err != nil {
		return nil, err
	}
	if result == nil {
		pending, err := auth.GetPendingLogin(e.Ctx, in[0], db.Now())
		if err != nil {
			return nil, err
		}
		if pending == nil {
			return web.Message(410, signInExpired), nil
		}
		return web.Message(400, "That code is not valid."), nil
	}
	return signedIn(result), nil
}

func appLogout(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	if e.Session != nil {
		if err := auth.EndSession(e.Ctx, user.ID, e.Session.ID); err != nil {
			return nil, err
		}
	}
	return web.JSON(200, web.M{"ok": true}), nil
}

// appServer lets an app check that the address it was given is a Kept server
// before it asks for a password.
func appServer(e *web.Event) (*web.Response, error) {
	n, err := auth.CountUsers(e.Ctx)
	if err != nil {
		return nil, err
	}
	return web.JSON(200, jsonx.Object{{Key: "app", Value: "kept"}, {Key: "version", Value: version.Version},
		{Key: "apiLevel", Value: apiLevel}, {Key: "setupRequired", Value: n == 0}}), nil
}

// appSession is who is signed in, with what every screen needs.
func appSession(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	overdue, err := dashboard.OverdueBillCount(e.Ctx, user.ID, today)
	if err != nil {
		return nil, err
	}
	prefs, err := preferences.Get(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	status, err := auth.GetTwoFactorStatus(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	var expires *string
	if e.Session != nil {
		v := e.Session.ExpiresAt.ISO()
		expires = &v
	}
	return web.JSON(200, jsonx.Object{{Key: "user", Value: user}, {Key: "today", Value: today}, {Key: "overdueBills", Value: overdue},
		{Key: "preferences", Value: prefs}, {Key: "twoFactor", Value: status.Enabled}, {Key: "sessionExpiresAt", Value: expires}}), nil
}

func get(route string, h web.Handler) {
	web.RegisterEndpoint(web.Endpoint{Route: route, Methods: map[string]web.Handler{"GET": h}})
}

func init() {
	post("api/app/v1/auth/browser", appBrowser)
	post("api/app/v1/auth/browser/token", appToken)
	post("api/app/v1/auth/login", appLogin)
	post("api/app/v1/auth/verify", appVerify)
	post("api/app/v1/auth/logout", appLogout)
	get("api/app/v1/server", appServer)
	get("api/app/v1/session", appSession)
	get("api/health", func(*web.Event) (*web.Response, error) { return web.JSON(200, web.M{"status": "ok"}), nil })
}
