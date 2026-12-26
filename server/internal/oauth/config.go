// Package oauth is the authorization server of /api/mcp: client registration,
// consent, codes, tokens and the connections they make.
package oauth

// Lifetimes and limits, in one place so a test can read what the code enforces.
const (
	minuteMs = 60_000
	hourMs   = 60 * minuteMs
	dayMs    = 24 * hourMs

	// AccessTokenTTLMs is short, because it is what a leaked header is worth.
	AccessTokenTTLMs = hourMs
	// RefreshTokenTTLMs counts from issue: a client unused for this long signs in again.
	RefreshTokenTTLMs = 30 * dayMs
	// CodeTTLMs runs from approval to redemption of an authorization code. Single use.
	CodeTTLMs = 2 * minuteMs
	// PendingRequestTTLMs is how long a validated request waits for the owner.
	PendingRequestTTLMs = 15 * minuteMs
	// MaxPendingRequestsPerUser: the oldest are dropped, so a stuck client cannot fill the table.
	MaxPendingRequestsPerUser = 10
	// MaxActiveConnections per user, not revoked and not expired.
	MaxActiveConnections = 25

	// MaxClients are registered at most, in total.
	MaxClients = 200
	// RegistrationsPerHour per client address.
	RegistrationsPerHour = 10
	// UnusedClientTTLMs: a client nobody connected through is removed after this long.
	UnusedClientTTLMs = dayMs
	// DeadConnectionRetentionMs keeps revoked and expired connections for the settings page.
	DeadConnectionRetentionMs = 30 * dayMs
	// AuthorizationRetentionMs keeps used and expired codes for replay detection.
	AuthorizationRetentionMs = dayMs
	// ExpiredTokenRetentionMs: a rotated refresh token must stay recognisable as such until it expires.
	ExpiredTokenRetentionMs = dayMs

	// TokenFailuresPerIP: failed token calls per address and window before it must back off.
	TokenFailuresPerIP = 30

	// MaxBodyBytes is the largest body the registration, token and revocation endpoints read.
	MaxBodyBytes = 16 * 1024

	ClientNameMax    = 100
	RedirectURIMax   = 512
	MaxRedirectURIs  = 5
	ClientURIMax     = 512
	StateMax         = 1024
	ScopeParamMax    = 2048
	ResourceParamMax = 2048
)
