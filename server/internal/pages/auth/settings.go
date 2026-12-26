package authpages

import (
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/qrcode"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// reauthFailure answers a form whose password, code or target was refused.
func reauthFailure(err error) (any, error) {
	if _, limited := auth.RetryAfterMinutes(err); limited {
		return refused(429, formError(err.Error()))
	}
	e := errs.As(err)
	if e == nil || e.Name != "AuthError" {
		return nil, err
	}
	field := "form"
	switch e.Code {
	case auth.InvalidCredentials:
		field = "password"
	case auth.InvalidCode:
		field = "code"
	}
	return refused(400, form.Error(field, e.Message))
}

// action is a form of the signed-in person: parse it, refuse it, or run.
func action[T any](parse func(p *form.Parser) T, run func(e *web.Event, user *auth.SessionUser, in T) (any, error)) web.Action {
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
		in := parse(p)
		if !p.OK() {
			return refused(400, p.Errors())
		}
		return run(e, user, in)
	}
}

func sessionID(e *web.Event) string {
	if e.Session == nil {
		return ""
	}
	return e.Session.ID
}

func password(p *form.Parser) string {
	return auth.EnteredPasswordField(p, "password", "Enter your password.")
}

type proof struct{ password, code string }

func passwordAndCode(p *form.Parser) proof {
	return proof{password(p), auth.CodeField(p, "code")}
}

type passwords struct{ current, next string }

func accountPage() web.Page {
	return web.Page{
		Route: "(app)/settings/account",
		App:   "settings/account",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			return web.M{"user": user}, nil
		},
		Actions: map[string]web.Action{"changePassword": action(func(p *form.Parser) passwords {
			return passwords{auth.EnteredPasswordField(p, "currentPassword", "Enter your current password."),
				auth.NewPasswordField(p, "newPassword")}
		}, func(e *web.Event, user *auth.SessionUser, in passwords) (any, error) {
			err := auth.ChangePassword(e.Ctx, user.ID, in.current, in.next, sessionID(e))
			if _, limited := auth.RetryAfterMinutes(err); limited {
				return refused(429, formError(err.Error()))
			}
			if errs.Is(err, auth.InvalidCredentials) {
				return refused(400, form.Error("currentPassword", "Current password is incorrect."))
			}
			if err != nil {
				return nil, err
			}
			return web.M{"success": true}, nil
		})},
	}
}

type enrolment struct {
	Secret string `json:"secret"`
	QR     string `json:"qr"`
}

func securityLoad(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	pending, err := auth.GetPendingTotpEnrolment(e.Ctx, user.ID, user.Username)
	if err != nil {
		return nil, err
	}
	status, err := auth.GetTwoFactorStatus(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	reauthed, err := auth.HasRecentReauth(e.Ctx, sessionID(e), db.Now())
	if err != nil {
		return nil, err
	}
	passkeys, err := auth.ListPasskeys(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	var shown *enrolment
	if pending != nil {
		qr, err := qrcode.DataURL(pending.URI)
		if err != nil {
			return nil, err
		}
		shown = &enrolment{pending.Secret, qr}
	}
	return web.M{"status": status, "reauthed": reauthed, "passkeys": passkeys, "enrolment": shown}, nil
}

func done(what string, err error) (any, error) {
	if err != nil {
		return reauthFailure(err)
	}
	return web.M{what: true}, nil
}

func securityPage() web.Page {
	limiter := auth.TwoFactorManageLimiter
	return web.Page{
		Route: "(app)/settings/security",
		Load:  securityLoad,
		Actions: map[string]web.Action{
			"startTotp": action(password, func(e *web.Event, user *auth.SessionUser, in string) (any, error) {
				err := auth.ReauthenticatePasswordOnly(e.Ctx, user.ID, in, limiter)
				if err == nil {
					_, err = auth.StartTotpEnrolment(e.Ctx, user.ID, user.Username)
				}
				return done("started", err)
			}),
			"cancelTotp": func(e *web.Event) (any, error) {
				user, err := e.RequireUser()
				if err != nil {
					return nil, err
				}
				if err := auth.CancelTotpEnrolment(e.Ctx, user.ID); err != nil {
					return nil, err
				}
				return web.M{"cancelled": true}, nil
			},
			"confirmTotp": action(func(p *form.Parser) proof {
				code := auth.CodeField(p, "code")
				return proof{password(p), code}
			}, func(e *web.Event, user *auth.SessionUser, in proof) (any, error) {
				if err := auth.ReauthenticatePasswordOnly(e.Ctx, user.ID, in.password, limiter); err != nil {
					return reauthFailure(err)
				}
				codes, err := auth.ConfirmTotpEnrolment(e.Ctx, user.ID, in.code, db.Now())
				if err != nil {
					return reauthFailure(err)
				}
				return web.M{"recoveryCodes": codes}, nil
			}),
			"disableTotp": action(passwordAndCode, func(e *web.Event, user *auth.SessionUser, in proof) (any, error) {
				err := auth.DisableTotp(e.Ctx, user.ID, in.password, in.code, limiter)
				if err == nil {
					err = auth.InvalidateUserSessions(e.Ctx, user.ID, sessionID(e))
				}
				return done("disabled", err)
			}),
			"regenerateRecoveryCodes": action(passwordAndCode, func(e *web.Event, user *auth.SessionUser, in proof) (any, error) {
				codes, err := auth.RegenerateRecoveryCodes(e.Ctx, user.ID, in.password, in.code, limiter)
				if err != nil {
					return reauthFailure(err)
				}
				return web.M{"recoveryCodes": codes}, nil
			}),
			// For accounts that only have passkeys: no code to type, the step-up of the last minutes counts.
			"renewRecoveryCodes": func(e *web.Event) (any, error) {
				user, err := e.RequireUser()
				if err != nil {
					return nil, err
				}
				recent, err := auth.HasRecentReauth(e.Ctx, sessionID(e), db.Now())
				if err != nil {
					return nil, err
				}
				if !recent {
					return refused(403, formError("Confirm it is you before making new codes."))
				}
				status, err := auth.GetTwoFactorStatus(e.Ctx, user.ID)
				if err != nil {
					return nil, err
				}
				if status.TotpEnabled {
					return refused(400, formError("Use your authenticator code."))
				}
				codes, err := auth.RenewRecoveryCodes(e.Ctx, user.ID)
				if err != nil {
					return reauthFailure(err)
				}
				return web.M{"recoveryCodes": codes}, nil
			},
			"stepUp": func(e *web.Event) (any, error) {
				if _, err := e.RequireUser(); err != nil {
					return nil, err
				}
				if e.Session == nil {
					return refused(401, formError("No session."))
				}
				return action(func(p *form.Parser) proof {
					return proof{password(p), p.Maybe("code").Default("").Trim().Max(64).Get()}
				}, func(e *web.Event, user *auth.SessionUser, in proof) (any, error) {
					return done("reauthed", auth.StepUpSession(e.Ctx, user.ID, e.Session.ID, in.password, in.code, limiter))
				})(e)
			},
			"renamePasskey": action(func(p *form.Parser) [2]string {
				return [2]string{p.Str("id").Min(1, "Missing passkey.").Get(), auth.PasskeyNameField(p, "name")}
			}, func(e *web.Event, user *auth.SessionUser, in [2]string) (any, error) {
				return done("renamed", auth.RenamePasskey(e.Ctx, user.ID, in[0], in[1]))
			}),
			"deletePasskey": func(e *web.Event) (any, error) {
				if _, err := e.RequireUser(); err != nil {
					return nil, err
				}
				recent, err := auth.HasRecentReauth(e.Ctx, sessionID(e), db.Now())
				if err != nil {
					return nil, err
				}
				if !recent {
					return refused(403, formError("Confirm your password before removing a passkey."))
				}
				return action(func(p *form.Parser) string { return p.Str("id").Min(1, "Missing passkey.").Get() },
					func(e *web.Event, user *auth.SessionUser, id string) (any, error) {
						err := auth.DeletePasskey(e.Ctx, user.ID, id)
						if err == nil {
							err = auth.InvalidateUserSessions(e.Ctx, user.ID, sessionID(e))
						}
						return done("deleted", err)
					})(e)
			},
		},
	}
}

func init() {
	web.RegisterPage(accountPage())
	web.RegisterPage(securityPage())
}
