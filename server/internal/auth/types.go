// Package auth has local users, their sessions and second factors, and the
// credentials (API tokens, connections) that act for them.
package auth

import (
	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

const (
	RoleAdmin  = "admin"
	RoleMember = "member"
)

var Roles = []string{RoleAdmin, RoleMember}

type SessionUser struct {
	ID          string  `db:"id" json:"id"`
	Username    string  `db:"username" json:"username"`
	DisplayName *string `db:"display_name" json:"displayName"`
	Role        string  `db:"role" json:"role"`
}

type SessionInfo struct {
	// ID is the SHA-256 of the session token, never the token itself.
	ID        string     `json:"id"`
	ExpiresAt db.Instant `json:"expiresAt"`
}

// Codes of authentication errors.
const (
	UsernameTaken         = "username_taken"
	SetupClosed           = "setup_closed"
	InvalidCredentials    = "invalid_credentials"
	UserNotFound          = "user_not_found"
	CannotDeleteSelf      = "cannot_delete_self"
	CannotDeleteLastAdmin = "cannot_delete_last_admin"
	CannotResetSelf       = "cannot_reset_self"
	InvalidCode           = "invalid_code"
	PasskeyRequired       = "passkey_required"
	PendingExpired        = "pending_expired"
	TotpAlreadyEnabled    = "totp_already_enabled"
	TotpNotPending        = "totp_not_pending"
	TotpNotEnabled        = "totp_not_enabled"
	PasskeyNotFound       = "passkey_not_found"
	NoSecondFactor        = "no_second_factor"
	Forbidden             = "forbidden"
)

func Err(code, message string) *errs.Error {
	return &errs.Error{Code: code, Message: message, Name: "AuthError"}
}

func isAuthError(err error) bool {
	e := errs.As(err)
	return e != nil && e.Name == "AuthError"
}

// Kinds of credentials a grant comes from.
const (
	KindAPIToken      = "api_token"
	KindMCPConnection = "mcp_connection"
)

type Credential struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Grant is what a credential may do and see, resolved once per request. Both
// token surfaces read only this. The embedded visibility narrows every query.
type Grant struct {
	UserID     string     `json:"userId"`
	Credential Credential `json:"credential"`
	// Name is a display snapshot of the credential's name, for the change log.
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
	visibility.Visibility
}

func (g *Grant) HasScope(scope string) bool {
	for _, s := range g.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// Actor is the change-log actor of a request made with this grant; kind is audit.API or audit.MCP.
func (g *Grant) Actor(kind string) audit.Actor {
	return audit.Actor{Kind: kind, UserID: g.UserID, TokenID: &g.Credential.ID, Label: &g.Name}
}
