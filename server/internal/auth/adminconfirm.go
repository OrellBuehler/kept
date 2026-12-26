package auth

import (
	"context"
	"slices"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/crypto"
)

// ConfirmAdmin checks the acting person again before a sensitive action:
//   - with an authenticator app: password plus a current code (or a recovery code);
//   - with passkeys only: password plus a passkey step-up of this session within
//     ReauthWindowMs (done on the security page), since a code cannot be typed;
//   - without a second factor: password only.
//
// The errors are AuthError (invalid_credentials, invalid_code,
// passkey_required) or RateLimitedError.
func ConfirmAdmin(ctx context.Context, userID, sessionID, password, code string, limiter *Limiter) error {
	status, err := GetTwoFactorStatus(ctx, userID)
	if err != nil {
		return err
	}
	if status.TotpEnabled {
		return Reauthenticate(ctx, userID, password, code, limiter, clock.Now())
	}
	if status.PasskeyCount > 0 {
		recent, err := HasRecentReauth(ctx, sessionID, clock.Now())
		if err != nil {
			return err
		}
		if !recent {
			return Err(PasskeyRequired, "Confirm with one of your passkeys on the security page first.")
		}
	}
	return ReauthenticatePasswordOnly(ctx, userID, password, limiter)
}

// AdminConfirmMode is which extra proof the administrator's forms ask for:
// "password", "totp" or "passkey".
func AdminConfirmMode(ctx context.Context, userID string) (string, error) {
	status, err := GetTwoFactorStatus(ctx, userID)
	switch {
	case err != nil:
		return "", err
	case status.TotpEnabled:
		return "totp", nil
	case status.PasskeyCount > 0:
		return "passkey", nil
	}
	return "password", nil
}

const (
	DownloadTokenTtlMs = 60_000
	maxDownloadTokens  = 100
)

type downloadToken struct {
	token, userID string
	expiresAt     int64
}

var (
	downloadMu     sync.Mutex
	downloadTokens []downloadToken
)

// IssueDownloadToken makes a one-time token that lets a password-confirmed
// administrator start a file download (a plain link cannot carry the
// password). Bound to the user, short-lived.
func IssueDownloadToken(userID string, now int64) string {
	downloadMu.Lock()
	defer downloadMu.Unlock()
	downloadTokens = slices.DeleteFunc(downloadTokens, func(t downloadToken) bool { return t.expiresAt <= now })
	if len(downloadTokens) >= maxDownloadTokens {
		downloadTokens = downloadTokens[1:]
	}
	token := crypto.Token(32)
	downloadTokens = append(downloadTokens, downloadToken{token, userID, now + DownloadTokenTtlMs})
	return token
}

// ConsumeDownloadToken uses a token up; true when it was this user's and still valid.
func ConsumeDownloadToken(token, userID string, now int64) bool {
	downloadMu.Lock()
	defer downloadMu.Unlock()
	i := slices.IndexFunc(downloadTokens, func(t downloadToken) bool { return token != "" && t.token == token })
	if i < 0 {
		return false
	}
	entry := downloadTokens[i]
	downloadTokens = slices.Delete(downloadTokens, i, i+1)
	return entry.userID == userID && entry.expiresAt > now
}

// ResetDownloadTokens forgets all tokens. Tests only.
func ResetDownloadTokens() {
	downloadMu.Lock()
	defer downloadMu.Unlock()
	downloadTokens = nil
}
