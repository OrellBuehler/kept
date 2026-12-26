package auth

import (
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/scopes"
)

// Form handling shared by the two places an owner decides what a credential may
// do: the API token form and the consent page of an OAuth connection.

var expiresPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ParseExpires reads `YYYY-MM-DD` (valid through the end of that day, UTC), or
// empty for "never". The second result is the problem.
func ParseExpires(value string) (*db.Instant, string) {
	v := js.Trim(value)
	if js.Len(v) > 10 {
		return nil, "Too big: expected string to have <=10 characters"
	}
	if v == "" {
		return nil, ""
	}
	if !expiresPattern.MatchString(v) {
		return nil, "Enter a date."
	}
	year, _ := strconv.Atoi(v[:4])
	month, _ := strconv.Atoi(v[5:7])
	day, _ := strconv.Atoi(v[8:])
	// A day past the end of a month counts into the next one.
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return nil, "Enter a date."
	}
	at := db.Instant(time.Date(year, time.Month(month), day, 23, 59, 59, 999e6, time.UTC).UnixMilli())
	return &at, ""
}

// ParseCredentialAccess checks the permissions and restrictions chosen for a
// credential and returns them in their stored form: implied permissions added,
// ids without repeats, hidden groups in order. A nil id list means all; an
// empty one is refused, never read as "all". A connection cannot hold
// `links:write`.
func ParseCredentialAccess(p *form.Parser, in TokenAccess, connection bool) TokenAccess {
	enum := func(field string, values, options []string) bool {
		ok := true
		for i, v := range values {
			if !slices.Contains(options, v) {
				p.Abort(field+"."+strconv.Itoa(i), form.InvalidOption(options))
				ok = false
			}
		}
		return ok
	}
	ids := func(field string, values []string, max int, none string) bool {
		if values == nil {
			return true
		}
		before := len(p.Issues())
		for i, v := range values {
			p.Text(field+"."+strconv.Itoa(i), v).Min(1).Max(64)
		}
		if len(values) == 0 {
			p.Fail(field, none)
		}
		if len(values) > max {
			p.Fail(field, "Too big: expected array to have <="+strconv.Itoa(max)+" items")
		}
		return len(p.Issues()) == before
	}

	out := TokenAccess{ExpiresAt: in.ExpiresAt}
	scopesOK := enum("scopes", in.Scopes, scopes.All)
	if len(in.Scopes) == 0 {
		p.Fail("scopes", "Choose at least one permission.")
		scopesOK = false
	}
	if scopesOK {
		held := map[string]bool{}
		for _, s := range in.Scopes {
			held[s] = true
			for _, implied := range scopes.Implied[s] {
				held[implied] = true
			}
		}
		for _, s := range scopes.All {
			if held[s] {
				out.Scopes = append(out.Scopes, s)
			}
		}
		if connection && held["links:write"] {
			p.Fail("scopes", "That permission is only available to API tokens.")
		}
	}
	categoriesOK := ids("categoryIds", in.CategoryIDs, MaxTokenCategories, "Choose at least one category.")
	accountsOK := ids("accountIds", in.AccountIDs, MaxTokenAccounts, "Choose at least one account.")
	hiddenOK := enum("hiddenFields", in.HiddenFields, scopes.HiddenFields)
	out.CategoryIDs, out.AccountIDs, out.HiddenFields = uniqueIDs(in.CategoryIDs), uniqueIDs(in.AccountIDs), scopes.NormalizeHidden(in.HiddenFields)
	if scopesOK && categoriesOK && accountsOK && hiddenOK {
		for _, c := range scopes.ScopeConflicts(out.Scopes, scopes.Restrictions{CategoryIDs: out.CategoryIDs, AccountIDs: out.AccountIDs, HiddenFields: out.HiddenFields}) {
			p.Fail("scopes", c.Message)
		}
	}
	return out
}

// ParseTokenName is the name of a new API token.
func ParseTokenName(p *form.Parser, value string) string {
	return p.Text("name", value).Trim().Min(1, "Enter a name for the token.").
		Max(TokenNameMax, "Name must be at most "+strconv.Itoa(TokenNameMax)+" characters.").Get()
}

// ParseHiddenChoice reads a changed choice of hidden groups; false when it
// names something else.
func ParseHiddenChoice(fields []string) ([]string, bool) {
	if slices.ContainsFunc(fields, func(f string) bool { return !slices.Contains(scopes.HiddenFields, f) }) {
		return nil, false
	}
	return scopes.NormalizeHidden(fields), true
}

// CredentialConfirm is the password (and code) with which the owner confirms.
type CredentialConfirm struct {
	Password string
	Code     string
}

func ParseCredentialConfirm(p *form.Parser) CredentialConfirm {
	return CredentialConfirm{
		Password: p.Str("adminPassword").Min(1, "Enter your password to confirm.").Max(256).Get(),
		Code:     p.Maybe("adminCode").Trim().Max(64).Get(),
	}
}

// ConfirmationRefusal turns the error of a failed confirmation into the form's
// status and errors; false for an error that is not the person's doing.
func ConfirmationRefusal(err error) (int, form.Errors, bool) {
	e := errs.As(err)
	if e == nil {
		return 0, nil, false
	}
	switch e.Code {
	case RateLimitedCode:
		return 429, form.Error("form", e.Message), true
	case InvalidCredentials:
		return 400, form.Error("adminPassword", "Your password is incorrect."), true
	case InvalidCode:
		return 400, form.Error("adminCode", "That code is not valid."), true
	case PasskeyRequired:
		return 400, form.Error("form", e.Message), true
	}
	return 0, nil, false
}
