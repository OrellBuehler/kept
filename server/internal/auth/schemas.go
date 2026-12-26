package auth

import (
	"regexp"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	PasswordMin = 10
	PasswordMax = 256
	UsernameMax = 32
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9._-]+$`)

func usernameRules(f *form.Field) string {
	return f.Trim().Lower().
		Min(3, "Username must be at least 3 characters.").
		Max(UsernameMax, "Username must be at most 32 characters.").
		Match(usernamePattern, "Username may only contain letters, digits, dots, underscores and hyphens.").Get()
}

func passwordRules(f *form.Field) string {
	return f.Min(PasswordMin, "Password must be at least 10 characters.").
		Max(PasswordMax, "Password must be at most 256 characters.").Get()
}

// Fields of the forms about users and sign-in.

func UsernameField(p *form.Parser, name string) string { return usernameRules(p.Str(name)) }

func NewPasswordField(p *form.Parser, name string) string { return passwordRules(p.Str(name)) }

func DisplayNameField(p *form.Parser, name string) *string {
	v := p.Maybe(name).Trim().Max(64, "Display name must be at most 64 characters.").Ptr()
	if v != nil && *v == "" {
		return nil
	}
	return v
}

func RoleField(p *form.Parser, name string) string { return p.Str(name).OneOf(Roles).Get() }

// EnteredPasswordField is a password typed to prove who someone is.
func EnteredPasswordField(p *form.Parser, name, missing string) string {
	return p.Str(name).Min(1, missing).Max(PasswordMax).Get()
}

// AdminPasswordField is the acting administrator's own password, checked again
// before sensitive actions.
func AdminPasswordField(p *form.Parser, name string) string {
	return EnteredPasswordField(p, name, "Enter your password to confirm.")
}

// AdminCodeField is the authenticator or recovery code that confirms an
// administrator action when two-step verification is on.
func AdminCodeField(p *form.Parser, name string) string {
	return p.Maybe(name).Default("").Trim().Max(64).Get()
}

// CodeField is an authenticator or recovery code of a second step.
func CodeField(p *form.Parser, name string) string {
	return p.Str(name).Trim().Min(1, "Enter a code.").Max(64, "That code is too long.").Get()
}

// Login takes any non-empty input, so a malformed username is just "invalid
// credentials". Anything longer than a real username is cut to one character
// past the limit: it can never match an account but still takes the normal path
// (rate limiter, dummy hash), and limiter keys stay small.
type Credentials struct{ Username, Password string }

func ParseCredentials(p *form.Parser) Credentials {
	name := p.Str("username").Trim().Lower().Min(1, "Enter your username.").
		Map(func(v string) string { return js.Head(v, UsernameMax+1) }).Get()
	return Credentials{name, EnteredPasswordField(p, "password", "Enter your password.")}
}

func PasskeyNameField(p *form.Parser, name string) string {
	return p.Str(name).Trim().Min(1, "Enter a name.").Max(64, "Name must be at most 64 characters.").Get()
}
