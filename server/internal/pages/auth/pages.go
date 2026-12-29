// Package authpages answers the pages and endpoints of signing in, the first
// run, a person's own account and second factors, and the administration of
// users.
package authpages

import (
	"sync"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func pendingCookieOptions() web.CookieOptions {
	return web.CookieOptions{Path: "/", Insecure: auth.CookiesInsecure()}
}

func setPendingCookie(c *web.Cookies, p auth.PendingToken) {
	o := pendingCookieOptions()
	o.Expires = p.ExpiresAt.Time()
	c.Set(auth.PendingCookie, p.Token, o)
}

func deletePendingCookie(c *web.Cookies) { c.Delete(auth.PendingCookie, pendingCookieOptions()) }

func pendingToken(e *web.Event) string {
	v, _ := e.Cookies.Get(auth.PendingCookie)
	return v
}

// signIn gives the browser the new session and ends the one it had.
func signIn(e *web.Event, login *auth.LoginResult) error {
	if e.Session != nil {
		if err := auth.InvalidateSession(e.Ctx, e.Session.ID); err != nil {
			return err
		}
	}
	web.SetSessionCookie(e.Cookies, login.Token, login.Session.ExpiresAt)
	return nil
}

func formError(message string) form.Errors { return form.Error("form", message) }

func refused(status int, errors form.Errors) (any, error) {
	return web.Fail(status, web.M{"errors": errors})
}

func refusedWith(status int, errors form.Errors, values jsonx.Object) (any, error) {
	return web.Fail(status, web.M{"errors": errors, "values": values})
}

func toLogin(redirectTo string) (any, error) {
	return web.Redirect(303, "/login?redirectTo="+js.EncodeURIComponent(redirectTo))
}

// formOrQuery is a submitted field, or the query parameter when it was not sent.
func formOrQuery(e *web.Event, f *form.Form, name string) string {
	if v, ok := f.Get(name); ok {
		return v
	}
	return e.Query(name)
}

func login(e *web.Event) (any, error) {
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values("username")
	p := form.Parse(f)
	in := auth.ParseCredentials(p)
	requested := p.Maybe("redirectTo").Ptr()
	if !p.OK() {
		return refusedWith(400, p.Errors(), values)
	}
	result, err := auth.Authenticate(e.Ctx, in.Username, in.Password, auth.ClientKey(e.Address))
	if _, limited := auth.RetryAfterMinutes(err); limited {
		return refusedWith(429, formError(err.Error()), values)
	}
	if err != nil {
		return nil, err
	}
	if result == nil {
		return refusedWith(400, formError("Invalid username or password."), values)
	}
	to := e.Query("redirectTo")
	if requested != nil {
		to = *requested
	}
	to = auth.SafeRedirect(to)
	if result.Pending != nil {
		setPendingCookie(e.Cookies, *result.Pending)
		return web.Redirect(303, "/login/verify?redirectTo="+js.EncodeURIComponent(to))
	}
	if err := signIn(e, result.Login); err != nil {
		return nil, err
	}
	return web.Redirect(303, to)
}

const appSignInExpired = "This sign-in has expired or was already used. Go back to the app and start again."

// appSignInCallback is the return address of an approved request. The code
// reaches only the device the approval happened on; the app there adds the
// secret it kept.
func appSignInCallback(request, code string) string {
	return "ch.orellbuehler.kept://signin?request=" + formEncode(request) + "&code=" + formEncode(code)
}

func approveAppPage() web.Page {
	return web.Page{
		Route: "login/app",
		// The web half of an app's sign-in through the browser: anyone without a
		// session was sent to /login and back here.
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			var request *string
			if q := e.URL.Query(); q.Has("request") {
				v := q.Get("request")
				request = &v
			}
			open, err := auth.IsOpenAppSignIn(e.Ctx, e.Query("request"))
			if err != nil {
				return nil, err
			}
			name := user.Username
			if user.DisplayName != nil {
				name = *user.DisplayName
			}
			return web.M{"request": request, "open": open, "name": name, "username": user.Username}, nil
		},
		Actions: map[string]web.Action{"default": func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			f, err := e.Form()
			if err != nil {
				return nil, err
			}
			id := formOrQuery(e, f, "request")
			code := ""
			if n := js.Len(id); n >= 1 && n <= 200 {
				if code, err = auth.ApproveAppSignIn(e.Ctx, id, user.ID); err != nil {
					return nil, err
				}
			}
			if code == "" {
				return refused(400, formError(appSignInExpired))
			}
			// Not a redirect: the page's form-action policy only allows this
			// origin, so the page itself opens the app.
			return web.M{"callback": appSignInCallback(id, code)}, nil
		}},
	}
}

func verifyLoad(e *web.Event) (any, error) {
	to := auth.SafeRedirect(e.Query("redirectTo"))
	if e.User != nil {
		return web.Redirect(303, to)
	}
	pending, err := auth.GetPendingLogin(e.Ctx, pendingToken(e), db.Now())
	if err != nil {
		return nil, err
	}
	if pending == nil {
		deletePendingCookie(e.Cookies)
		return toLogin(to)
	}
	status, err := auth.GetTwoFactorStatus(e.Ctx, pending.UserID)
	if err != nil {
		return nil, err
	}
	return web.M{"redirectTo": to, "totp": status.TotpEnabled, "passkeys": status.PasskeyCount > 0,
		"recoveryCodes": status.RecoveryCodesRemaining > 0}, nil
}

func verify(e *web.Event) (any, error) {
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	to := auth.SafeRedirect(formOrQuery(e, f, "redirectTo"))
	p := form.Parse(f)
	code := auth.CodeField(p, "code")
	p.Maybe("redirectTo")
	if !p.OK() {
		return refused(400, p.Errors())
	}
	result, err := auth.CompleteSecondFactor(e.Ctx, pendingToken(e), code, auth.ClientKey(e.Address))
	if _, limited := auth.RetryAfterMinutes(err); limited {
		return refused(429, formError(err.Error()))
	}
	if errs.Is(err, auth.PendingExpired) {
		deletePendingCookie(e.Cookies)
		return toLogin(to)
	}
	if err != nil {
		return nil, err
	}
	if result == nil {
		pending, err := auth.GetPendingLogin(e.Ctx, pendingToken(e), db.Now())
		if err != nil {
			return nil, err
		}
		if pending == nil {
			deletePendingCookie(e.Cookies)
			return toLogin(to)
		}
		return refused(400, formError("That code is not valid."))
	}
	deletePendingCookie(e.Cookies)
	if err := signIn(e, result); err != nil {
		return nil, err
	}
	return web.Redirect(303, to)
}

func cancelVerify(e *web.Event) (any, error) {
	pending, err := auth.GetPendingLogin(e.Ctx, pendingToken(e), db.Now())
	if err != nil {
		return nil, err
	}
	if pending != nil {
		if err := auth.DeletePendingLogin(e.Ctx, pending.ID); err != nil {
			return nil, err
		}
	}
	deletePendingCookie(e.Cookies)
	return web.Redirect(303, "/login")
}

// One password hash at a time: parallel setup attempts queue up and then see
// that setup is done.
var setupQueue sync.Mutex

func setup(e *web.Event) (any, error) {
	n, err := auth.CountUsers(e.Ctx)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		return web.Redirect(303, "/login")
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values("username", "displayName")
	p := form.Parse(f)
	in := auth.NewUser{Username: auth.UsernameField(p, "username"), Password: auth.NewPasswordField(p, "password"),
		DisplayName: auth.DisplayNameField(p, "displayName")}
	if !p.OK() {
		return refusedWith(400, p.Errors(), values)
	}
	attempt := auth.SetupLimiter.Acquire("setup", auth.ClientKey(e.Address))
	if err := attempt.Err(); err != nil {
		return refusedWith(429, formError(err.Error()), values)
	}
	user, err := func() (auth.SessionUser, error) {
		setupQueue.Lock()
		defer setupQueue.Unlock()
		return auth.CreateFirstAdmin(e.Ctx, in)
	}()
	if errs.Is(err, auth.SetupClosed) {
		return web.Redirect(303, "/login")
	}
	if err != nil {
		return nil, err
	}
	attempt.Release()
	token, session, err := auth.StartSession(e.Ctx, user.ID, "setup")
	if err != nil {
		return nil, err
	}
	web.SetSessionCookie(e.Cookies, token, session.ExpiresAt)
	return web.Redirect(303, "/")
}

func init() {
	web.RegisterPage(web.Page{
		Route: "login",
		Load: func(e *web.Event) (any, error) {
			to := auth.SafeRedirect(e.Query("redirectTo"))
			if e.User != nil {
				return web.Redirect(303, to)
			}
			return web.M{"redirectTo": to}, nil
		},
		Actions: map[string]web.Action{"default": login},
	})
	web.RegisterPage(approveAppPage())
	web.RegisterPage(web.Page{
		Route: "login/verify", Load: verifyLoad,
		Actions: map[string]web.Action{"verify": verify, "cancel": cancelVerify},
	})
	web.RegisterPage(web.Page{
		Route: "logout",
		Load:  func(*web.Event) (any, error) { return web.Redirect(303, "/") },
		Actions: map[string]web.Action{"default": func(e *web.Event) (any, error) {
			if e.User != nil {
				if err := auth.EndSession(e.Ctx, e.User.ID, e.Session.ID); err != nil {
					return nil, err
				}
			}
			web.DeleteSessionCookie(e.Cookies)
			return web.Redirect(303, "/login")
		}},
	})
	web.RegisterPage(web.Page{
		Route: "setup",
		Load: func(e *web.Event) (any, error) {
			n, err := auth.CountUsers(e.Ctx)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return web.Redirect(303, "/login")
			}
			return web.M{}, nil
		},
		Actions: map[string]web.Action{"default": setup},
	})
}
