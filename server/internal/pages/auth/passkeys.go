package authpages

import (
	"fmt"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const (
	passkeyRefused = "The passkey could not be verified."
	signInExpired  = "Your sign-in expired. Start again."
)

func invalidRequest() error { return web.NewError(400, "Invalid request") }

// body reads a JSON body and checks it with parse, which also says whether the
// members that are not plain texts are right.
func body[T any](e *web.Event, parse func(m map[string]any, p *form.Parser) (T, bool)) (T, error) {
	var zero T
	m, err := web.ReadJSONBody(e)
	if err != nil {
		return zero, err
	}
	p := form.ParseJSON(m)
	in, ok := parse(m, p)
	if !ok || !p.OK() {
		return zero, invalidRequest()
	}
	return in, nil
}

func emptyBody(e *web.Event) error {
	_, err := web.ReadJSONBody(e)
	return err
}

func credential(v any) (auth.CredentialResponse, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return auth.CredentialResponse{}, false
	}
	p := form.ParseJSON(m)
	out := auth.CredentialResponse{
		ID:    p.Str("id").Min(1).Max(1024).Get(),
		RawID: p.Str("rawId").Min(1).Max(1024).Get(),
		Type:  p.Str("type").OneOf([]string{"public-key"}).Get(),
	}
	out.Response, ok = m["response"].(map[string]any)
	_, extensions := m["clientExtensionResults"].(map[string]any)
	if attachment, sent := m["authenticatorAttachment"]; sent && attachment != "platform" && attachment != "cross-platform" {
		return out, false
	}
	return out, ok && extensions && p.OK()
}

// maybeText is a member that may be missing but is otherwise a text.
func maybeText(m map[string]any, name string) (string, bool, bool) {
	v, sent := m[name]
	s, isText := v.(string)
	return s, sent, !sent || isText
}

func reauthRequired() *web.Response {
	return web.JSON(403, jsonx.Object{{Key: "message", Value: "Confirm your password first."}, {Key: "code", Value: "reauth_required"}})
}

type ceremony struct {
	Options     any    `json:"options"`
	ChallengeID string `json:"challengeId,omitempty"`
}

func startCeremony(e *web.Event, kind, userID, challenge string, options any) (*web.Response, error) {
	id, err := auth.CreateWebauthnChallenge(e.Ctx, kind, userID, challenge, db.Now())
	if err != nil {
		return nil, err
	}
	return web.JSON(200, jsonx.Object{{Key: "options", Value: options}, {Key: "challengeId", Value: id}}), nil
}

// signedInReauthed is the signed-in user within their step-up window.
func signedInReauthed(e *web.Event) (*auth.SessionUser, *web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, nil, err
	}
	recent, err := auth.HasRecentReauth(e.Ctx, sessionID(e), db.Now())
	if err != nil || !recent {
		return nil, reauthRequired(), err
	}
	return user, nil, nil
}

func registerOptions(e *web.Event) (*web.Response, error) {
	user, no, err := signedInReauthed(e)
	if user == nil {
		return no, err
	}
	if err := emptyBody(e); err != nil {
		return nil, err
	}
	config, err := auth.RelyingParty(e.URL)
	if err != nil {
		return nil, err
	}
	options, err := auth.BeginRegistration(e.Ctx, *user, config)
	if err != nil {
		return nil, err
	}
	return startCeremony(e, auth.PasskeyRegisterKind, user.ID, options.Challenge, options)
}

type registration struct {
	challengeID, name string
	credential        auth.CredentialResponse
}

func registerVerify(e *web.Event) (*web.Response, error) {
	user, no, err := signedInReauthed(e)
	if user == nil {
		return no, err
	}
	in, err := body(e, func(m map[string]any, p *form.Parser) (registration, bool) {
		c, ok := credential(m["credential"])
		return registration{p.Str("challengeId").Min(1).Max(128).Get(), auth.PasskeyNameField(p, "name"), c}, ok
	})
	if err != nil {
		return nil, err
	}
	challenge, err := auth.TakeWebauthnChallenge(e.Ctx, in.challengeID, auth.PasskeyRegisterKind, user.ID, db.Now())
	if err != nil {
		return nil, err
	}
	if challenge == "" {
		return web.Message(400, "The registration expired. Please try again."), nil
	}
	config, err := auth.RelyingParty(e.URL)
	if err != nil {
		return nil, err
	}
	passkey, err := auth.FinishRegistration(e.Ctx, user.ID, in.name, in.credential, challenge, config)
	if err != nil {
		return nil, err
	}
	if passkey == nil {
		return web.Message(400, passkeyRefused), nil
	}
	codes, err := auth.IssueMissingRecoveryCodes(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	// null, not an empty list, when no codes were issued.
	var shown any
	if codes != nil {
		shown = codes
	}
	return web.JSON(201, web.M{"passkey": passkey, "recoveryCodes": shown}), nil
}

// stepUpOptions: step-up for passkey-only users, a fresh assertion from one of
// the caller's own passkeys.
func stepUpOptions(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	if err := emptyBody(e); err != nil {
		return nil, err
	}
	status, err := auth.GetTwoFactorStatus(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if status.TotpEnabled {
		return web.Message(400, "Use your authenticator code."), nil
	}
	if status.PasskeyCount == 0 {
		return web.Message(400, "No passkeys registered."), nil
	}
	config, err := auth.RelyingParty(e.URL)
	if err != nil {
		return nil, err
	}
	options, err := auth.BeginAuthentication(e.Ctx, user.ID, config)
	if err != nil {
		return nil, err
	}
	return startCeremony(e, auth.PasskeyStepUpKind, user.ID, options.Challenge, options)
}

type stepUp struct {
	challengeID, password string
	credential            auth.CredentialResponse
}

// stepUpVerify: password plus a fresh assertion from the caller's own passkey
// starts the step-up window.
func stepUpVerify(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	if e.Session == nil {
		return web.Message(401, "No session."), nil
	}
	status, err := auth.GetTwoFactorStatus(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if status.TotpEnabled {
		return web.Message(400, "Use your authenticator code."), nil
	}
	in, err := body(e, func(m map[string]any, p *form.Parser) (stepUp, bool) {
		c, ok := credential(m["credential"])
		return stepUp{p.Str("challengeId").Min(1).Max(128).Get(), p.Str("password").Min(1).Max(auth.PasswordMax).Get(), c}, ok
	})
	if err != nil {
		return nil, err
	}
	challenge, err := auth.TakeWebauthnChallenge(e.Ctx, in.challengeID, auth.PasskeyStepUpKind, user.ID, db.Now())
	if err != nil {
		return nil, err
	}
	verified := ""
	if challenge != "" {
		config, err := auth.RelyingParty(e.URL)
		if err != nil {
			return nil, err
		}
		if verified, err = auth.FinishAuthentication(e.Ctx, in.credential, challenge, config, user.ID); err != nil {
			return nil, err
		}
	}
	if verified != user.ID {
		return web.Message(400, passkeyRefused), nil
	}
	if err := auth.ReauthenticatePasswordOnly(e.Ctx, user.ID, in.password, auth.TwoFactorManageLimiter); err != nil {
		if _, limited := auth.RetryAfterMinutes(err); limited {
			return web.Message(429, err.Error()), nil
		}
		if a := errs.As(err); a != nil && a.Name == "AuthError" {
			return web.Message(400, "Password is incorrect."), nil
		}
		return nil, err
	}
	if err := auth.MarkSessionReauthenticated(e.Ctx, user.ID, e.Session.ID, db.Now()); err != nil {
		return nil, err
	}
	return web.JSON(200, web.M{"reauthed": true}), nil
}

// loginOptions is public. "second_factor" needs the pending-login cookie and
// only offers that user's passkeys; "passwordless" starts a usernameless
// ceremony.
func loginOptions(e *web.Event) (*web.Response, error) {
	mode, err := body(e, func(_ map[string]any, p *form.Parser) (string, bool) {
		return p.Str("mode").OneOf([]string{"passwordless", "second_factor"}).Get(), true
	})
	if err != nil {
		return nil, err
	}
	config, err := auth.RelyingParty(e.URL)
	if err != nil {
		return nil, err
	}
	if gate := auth.PasskeyOptionsLimiter.Acquire("options", auth.ClientKey(e.Address)); !gate.Allowed {
		return web.Message(429, fmt.Sprintf("Too many attempts, try again in %d minutes.", gate.RetryAfterMinutes)), nil
	}
	if mode == "passwordless" {
		options, err := auth.BeginAuthentication(e.Ctx, "", config)
		if err != nil {
			return nil, err
		}
		return startCeremony(e, auth.PasskeyLoginKind, "", options.Challenge, options)
	}
	pending, err := auth.GetPendingLogin(e.Ctx, pendingToken(e), db.Now())
	if err != nil {
		return nil, err
	}
	if pending == nil {
		return web.Message(401, signInExpired), nil
	}
	status, err := auth.GetTwoFactorStatus(e.Ctx, pending.UserID)
	if err != nil {
		return nil, err
	}
	if status.PasskeyCount == 0 {
		return web.Message(400, "No passkeys registered."), nil
	}
	options, err := auth.BeginAuthentication(e.Ctx, pending.UserID, config)
	if err != nil {
		return nil, err
	}
	if err := auth.SetPendingChallenge(e.Ctx, pending.ID, options.Challenge); err != nil {
		return nil, err
	}
	return web.JSON(200, ceremony{Options: options}), nil
}

type assertion struct {
	challengeID, redirectTo string
	credential              auth.CredentialResponse
}

// passwordless verifies a sign-in without a password; a non-nil response is the
// refusal.
func passwordless(e *web.Event, in assertion, config auth.WebauthnConfig, ip string) (string, *web.Response, error) {
	attempt := auth.PasskeyLoginLimiter.Acquire("passkey", ip)
	if err := attempt.Err(); err != nil {
		return "", web.Message(429, err.Error()), nil
	}
	challenge, err := auth.TakeWebauthnChallenge(e.Ctx, in.challengeID, auth.PasskeyLoginKind, "", db.Now())
	if err != nil || challenge == "" {
		return "", web.Message(400, passkeyRefused), err
	}
	found, err := auth.FinishAuthentication(e.Ctx, in.credential, challenge, config, "")
	if err != nil || found == "" {
		return "", web.Message(400, passkeyRefused), err
	}
	attempt.Release()
	return found, nil, nil
}

// secondStep verifies the passkey of a password login; the pending cookie says
// whose passkeys are acceptable.
func secondStep(e *web.Event, in assertion, config auth.WebauthnConfig, ip string) (string, *web.Response, error) {
	expired := func(err error) (string, *web.Response, error) {
		deletePendingCookie(e.Cookies)
		return "", web.Message(401, signInExpired), err
	}
	pending, err := auth.GetPendingLogin(e.Ctx, pendingToken(e), db.Now())
	if err != nil {
		return "", nil, err
	}
	if pending == nil {
		return expired(nil)
	}
	attempt := auth.SecondFactorLimiter.Acquire(pending.UserID, ip)
	if err := attempt.Err(); err != nil {
		return "", web.Message(429, err.Error()), nil
	}
	claimed, err := auth.ClaimPendingAttempt(e.Ctx, pending.ID)
	if err != nil {
		return "", nil, err
	}
	if claimed == nil {
		return expired(nil)
	}
	verified, err := func() (string, error) {
		challenge, err := auth.TakePendingChallenge(e.Ctx, pending.ID)
		if err != nil || challenge == "" {
			return "", err
		}
		return auth.FinishAuthentication(e.Ctx, in.credential, challenge, config, pending.UserID)
	}()
	if err != nil {
		attempt.Release()
		return "", nil, err
	}
	if verified == "" {
		return "", web.Message(400, passkeyRefused), auth.RefuseSecondStep(e.Ctx, *pending, *claimed, "passkey")
	}
	attempt.Release()
	consumed, err := auth.ConsumePendingLogin(e.Ctx, pending.ID)
	if err != nil {
		return "", nil, err
	}
	if !consumed {
		return expired(nil)
	}
	deletePendingCookie(e.Cookies)
	return verified, nil, nil
}

// loginVerify is public. With a challengeId this is passwordless sign-in;
// without one it is the second step of a password login. Passkeys are always
// user-verified, so either path ends in a full session.
func loginVerify(e *web.Event) (*web.Response, error) {
	in, err := body(e, func(m map[string]any, _ *form.Parser) (assertion, bool) {
		var out assertion
		var ok bool
		out.credential, ok = credential(m["credential"])
		id, sent, isText := maybeText(m, "challengeId")
		if !isText || sent && (id == "" || js.Len(id) > 128) {
			return out, false
		}
		out.challengeID = id
		to, _, isText := maybeText(m, "redirectTo")
		out.redirectTo = to
		return out, ok && isText
	})
	if err != nil {
		return nil, err
	}
	config, err := auth.RelyingParty(e.URL)
	if err != nil {
		return nil, err
	}
	ip := auth.ClientKey(e.Address)
	verify := secondStep
	if in.challengeID != "" {
		verify = passwordless
	}
	userID, no, err := verify(e, in, config, ip)
	if err != nil {
		return nil, err
	}
	if no != nil {
		return no, nil
	}
	result, err := auth.IssueLogin(e.Ctx, userID, "passkey")
	if err != nil {
		return nil, err
	}
	if err := auth.RecordLoginSuccess(e.Ctx, userID, ip); err != nil {
		return nil, err
	}
	if err := signIn(e, result); err != nil {
		return nil, err
	}
	return web.JSON(200, web.M{"redirectTo": auth.SafeRedirect(in.redirectTo)}), nil
}

func post(route string, h web.Handler) {
	web.RegisterEndpoint(web.Endpoint{Route: route, Methods: map[string]web.Handler{"POST": h}})
}

func init() {
	post("api/auth/passkey/register/options", registerOptions)
	post("api/auth/passkey/register/verify", registerVerify)
	post("api/auth/passkey/stepup/options", stepUpOptions)
	post("api/auth/passkey/stepup/verify", stepUpVerify)
	post("api/auth/passkey/login/options", loginOptions)
	post("api/auth/passkey/login/verify", loginVerify)
}
