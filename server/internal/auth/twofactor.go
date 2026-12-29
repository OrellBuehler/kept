package auth

import (
	"context"
	"log"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/model"
)

const (
	RecoveryCodeCount = 10
	recoveryLength    = 16
	// MaxSecondFactorFailures: wrong second-factor codes an account may enter
	// at login per WindowMs, whatever the client address.
	MaxSecondFactorFailures = 10
	ReauthWindowMs          = 5 * 60 * 1000
)

type TwoFactorStatus struct {
	TotpEnabled  bool  `json:"totpEnabled"`
	PasskeyCount int64 `json:"passkeyCount"`
	// Enabled: logging in needs more than the password.
	Enabled                bool  `json:"enabled"`
	RecoveryCodesRemaining int64 `json:"recoveryCodesRemaining"`
}

type totpState struct {
	ConfirmedAt *db.Instant `db:"confirmed_at"`
}

func totpStateOf(ctx context.Context, userID string) (*totpState, error) {
	return db.First[totpState](ctx, "SELECT confirmed_at FROM totp_credentials WHERE user_id = ? LIMIT 1", userID)
}

func GetTwoFactorStatus(ctx context.Context, userID string) (TwoFactorStatus, error) {
	var out TwoFactorStatus
	totp, err := totpStateOf(ctx, userID)
	if err != nil {
		return out, err
	}
	out.TotpEnabled = totp != nil && totp.ConfirmedAt != nil
	if out.PasskeyCount, err = db.Value[int64](ctx, "SELECT count(*) FROM passkeys WHERE user_id = ?", userID); err != nil {
		return out, err
	}
	if out.TotpEnabled || out.PasskeyCount > 0 {
		out.RecoveryCodesRemaining, err = db.Value[int64](ctx, "SELECT count(*) FROM recovery_codes WHERE user_id = ? AND used_at IS NULL", userID)
	}
	out.Enabled = out.TotpEnabled || out.PasskeyCount > 0
	return out, err
}

func HasSecondFactor(ctx context.Context, userID string) (bool, error) {
	s, err := GetTwoFactorStatus(ctx, userID)
	return s.Enabled, err
}

type TotpEnrolment struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
}

// GetPendingTotpEnrolment is the unconfirmed secret of an enrolment in progress, or nil.
func GetPendingTotpEnrolment(ctx context.Context, userID, username string) (*TotpEnrolment, error) {
	row, err := db.First[string](ctx, "SELECT secret FROM totp_credentials WHERE user_id = ? AND confirmed_at IS NULL LIMIT 1", userID)
	if err != nil || row == nil {
		return nil, err
	}
	secret, err := crypto.Decrypt(*row)
	if crypto.IsUnreadable(err) {
		// KEPT_SECRET_KEY changed mid-enrolment: treat it as not started; starting again replaces it.
		log.Print("totp enrolment skipped secret_unreadable")
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &TotpEnrolment{secret, OtpauthURI(secret, username)}, nil
}

// StartTotpEnrolment starts (or restarts) enrolment with a fresh secret. It
// fails when the authenticator app is already on.
func StartTotpEnrolment(ctx context.Context, userID, username string) (*TotpEnrolment, error) {
	secret := GenerateTotpSecret()
	encrypted, err := crypto.Encrypt(secret)
	if err != nil {
		return nil, err
	}
	err = db.TxLock(ctx, "totp-enrolment:"+userID, func(ctx context.Context) error {
		existing, err := totpStateOf(ctx, userID)
		if err != nil {
			return err
		}
		if existing != nil && existing.ConfirmedAt != nil {
			return Err(TotpAlreadyEnabled, "Authenticator app is already enabled.")
		}
		if _, err := db.Delete(ctx, "totp_credentials", "user_id = ?", userID); err != nil {
			return err
		}
		_, err = db.Insert(ctx, "totp_credentials", db.Values{"user_id": userID, "secret": encrypted})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &TotpEnrolment{secret, OtpauthURI(secret, username)}, nil
}

func CancelTotpEnrolment(ctx context.Context, userID string) error {
	_, err := db.Delete(ctx, "totp_credentials", "user_id = ? AND confirmed_at IS NULL", userID)
	return err
}

func newRecoveryCode() string { return groups(randomReadable(recoveryLength)) }

func NormalizeRecoveryCode(input string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, js.Lower(input))
}

func hashRecoveryCode(code string) string { return HashToken(NormalizeRecoveryCode(code)) }

// replaceRecoveryCodes replaces the set atomically and returns the new codes.
func replaceRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	codes := make([]string, RecoveryCodeCount)
	err := db.Tx(ctx, func(ctx context.Context) error {
		if _, err := db.Delete(ctx, "recovery_codes", "user_id = ?", userID); err != nil {
			return err
		}
		rows := make([]db.Values, len(codes))
		for i := range codes {
			codes[i] = newRecoveryCode()
			rows[i] = db.Values{"user_id": userID, "code_hash": hashRecoveryCode(codes[i])}
		}
		return db.InsertAll(ctx, "recovery_codes", rows, "")
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// recoveryLock serialises what decides whether an account has recovery codes:
// its factors and the codes.
func recoveryLock(userID string) string { return "recovery-codes:" + userID }

// IssueMissingRecoveryCodes is for a new passkey: a first set of codes, or nil
// when the account still has unused ones (or no factor any more).
func IssueMissingRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	return db.TxValue(ctx, recoveryLock(userID), func(ctx context.Context) ([]string, error) {
		status, err := GetTwoFactorStatus(ctx, userID)
		if err != nil || !status.Enabled || status.RecoveryCodesRemaining > 0 {
			return nil, err
		}
		return replaceRecoveryCodes(ctx, userID)
	})
}

// RemoveSecondFactor runs remove and drops the recovery codes with the account's
// last second factor; they stay as long as another one is left.
func RemoveSecondFactor(ctx context.Context, userID string, remove func(ctx context.Context) error) error {
	return db.TxLock(ctx, recoveryLock(userID), func(ctx context.Context) error {
		if err := remove(ctx); err != nil {
			return err
		}
		if has, err := HasSecondFactor(ctx, userID); err != nil || has {
			return err
		}
		_, err := db.Delete(ctx, "recovery_codes", "user_id = ?", userID)
		return err
	})
}

// ConsumeTotpCode checks a code against the stored secret and records the
// matched time step, so the same code (or an older one) is never accepted
// twice. The record is a compare-and-set on the step that was read: of two
// parallel attempts with the same code only one wins. confirming accepts the
// code of an enrolment that is not confirmed yet, and confirms it.
func ConsumeTotpCode(ctx context.Context, userID, code string, now db.Instant, confirming bool) (bool, error) {
	row, err := db.First[model.TotpCredential](ctx, "SELECT "+db.Cols[model.TotpCredential]("")+
		" FROM totp_credentials WHERE user_id = ? LIMIT 1", userID)
	// Confirming twice in parallel must not both pass: the check in
	// ConfirmTotpEnrolment is not atomic with this one.
	if err != nil || row == nil || confirming == (row.ConfirmedAt != nil) {
		return false, err
	}
	secret, err := crypto.Decrypt(row.Secret)
	if crypto.IsUnreadable(err) {
		// KEPT_SECRET_KEY changed: no authenticator code can match; recovery codes and an admin reset still work.
		log.Print("totp code rejected secret_unreadable")
		return false, nil
	}
	if err != nil {
		return false, err
	}
	step, err := VerifyTotp(secret, code, now.Ms(), row.LastStep)
	if err != nil || step == nil {
		return false, err
	}
	set := db.Values{"last_step": *step}
	state := "confirmed_at IS NOT NULL"
	if confirming {
		set["confirmed_at"], state = now, "confirmed_at IS NULL"
	}
	n, err := db.Update(ctx, "totp_credentials", set, "user_id = ? AND last_step = ? AND secret = ? AND "+state,
		userID, row.LastStep, row.Secret)
	return n == 1, err
}

func invalidCode() error { return Err(InvalidCode, "That code is not valid.") }

// ConfirmTotpEnrolment confirms enrolment with a code from the app and returns
// the recovery codes (shown once).
func ConfirmTotpEnrolment(ctx context.Context, userID, code string, now db.Instant) ([]string, error) {
	row, err := totpStateOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	if row == nil || row.ConfirmedAt != nil {
		return nil, Err(TotpNotPending, "No enrolment in progress.")
	}
	ok, err := ConsumeTotpCode(ctx, userID, code, now, true)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, invalidCode()
	}
	codes, err := db.TxValue(ctx, recoveryLock(userID), func(ctx context.Context) ([]string, error) {
		return replaceRecoveryCodes(ctx, userID)
	})
	if err != nil {
		return nil, err
	}
	return codes, LogEvent(ctx, "totp_enabled", userID, "", Subject{})
}

// ConsumeRecoveryCode is use-once: the row is only claimed if it was unused.
func ConsumeRecoveryCode(ctx context.Context, userID, input string) (bool, error) {
	normalized := NormalizeRecoveryCode(input)
	if len(normalized) != recoveryLength {
		return false, nil
	}
	n, err := db.Update(ctx, "recovery_codes", db.Values{"used_at": db.Now()}, "user_id = ? AND code_hash = ? AND used_at IS NULL",
		userID, hashRecoveryCode(normalized))
	if err != nil || n != 1 {
		return false, err
	}
	return true, LogEvent(ctx, "recovery_code_used", userID, "", Subject{})
}

// VerifySecondFactorCode is the second-step check: a 6 digit authenticator
// code, otherwise a recovery code.
func VerifySecondFactorCode(ctx context.Context, userID, input string, now db.Instant) (bool, error) {
	if code := js.StripSpace(input); sixDigits.MatchString(code) {
		return ConsumeTotpCode(ctx, userID, code, now, false)
	}
	return ConsumeRecoveryCode(ctx, userID, input)
}

// ClaimSecondFactorAttempt claims one of the account's second-factor attempts
// before the code is checked. The cap is enforced by the UPDATE itself, so
// parallel guesses (from any address, over any number of pending logins)
// cannot exceed it. A RateLimitedError once the window's attempts are spent.
func ClaimSecondFactorAttempt(ctx context.Context, userID string, now db.Instant) error {
	if _, err := db.Update(ctx, "users", db.Values{"second_factor_failures": 0, "second_factor_failures_since": now},
		"id = ? AND (second_factor_failures_since IS NULL OR second_factor_failures_since <= ?)", userID, now.Add(-WindowMs)); err != nil {
		return err
	}
	n, err := db.Exec(ctx, "UPDATE users SET second_factor_failures = second_factor_failures + 1, updated_at = ? WHERE id = ? AND second_factor_failures < ?",
		db.Now(), userID, MaxSecondFactorFailures)
	if err != nil || n == 1 {
		return err
	}
	since, err := db.First[struct {
		Since *db.Instant `db:"second_factor_failures_since"`
	}](ctx, "SELECT second_factor_failures_since FROM users WHERE id = ? LIMIT 1", userID)
	if err != nil {
		return err
	}
	started := now.Ms()
	if since != nil && since.Since != nil {
		started = since.Since.Ms()
	}
	wait := started + WindowMs - now.Ms()
	return RateLimited(max(1, (wait+59_999)/60_000))
}

// RefundSecondFactorAttempt gives a claimed attempt back when the check failed
// for a reason other than the code.
func RefundSecondFactorAttempt(ctx context.Context, userID string) error {
	_, err := db.Exec(ctx, "UPDATE users SET second_factor_failures = second_factor_failures - 1, updated_at = ? WHERE id = ? AND second_factor_failures > 0",
		db.Now(), userID)
	return err
}

// ClearSecondFactorFailures: a completed login starts the account's count afresh.
func ClearSecondFactorFailures(ctx context.Context, userID string) error {
	_, err := db.Update(ctx, "users", db.Values{"second_factor_failures": 0, "second_factor_failures_since": nil},
		"id = ? AND second_factor_failures > 0", userID)
	return err
}

// checkPassword re-checks a signed-in user's password with a limiter attempt
// held: a wrong credential keeps the attempt counted, any other failure gives
// it back. The caller releases the returned attempt once all is verified.
func checkPassword(ctx context.Context, userID, password string, limiter *Limiter) (*Attempt, error) {
	attempt := limiter.Acquire(userID, "-")
	if err := attempt.Err(); err != nil {
		return nil, err
	}
	hash, err := passwordHashOf(ctx, userID)
	if err != nil {
		refundOnFault(attempt, err)
		return nil, err
	}
	if !VerifyPassword(password, hash) {
		return nil, Err(InvalidCredentials, "Password is incorrect.")
	}
	return attempt, nil
}

func refundOnFault(attempt *Attempt, err error) {
	if !isAuthError(err) {
		attempt.Release()
	}
}

// ReauthenticatePasswordOnly is reserved for the passkey step-up, where the
// WebAuthn assertion is the proof of possession, and for starting enrolment.
func ReauthenticatePasswordOnly(ctx context.Context, userID, password string, limiter *Limiter) error {
	attempt, err := checkPassword(ctx, userID, password, limiter)
	if err == nil {
		attempt.Release()
	}
	return err
}

func passkeyRequired() error { return Err(PasskeyRequired, "Confirm with one of your passkeys.") }

// Reauthenticate is password plus a second-factor code. A user whose only factor
// is a passkey has no authenticator code: a recovery code, or else the passkey
// step-up.
func Reauthenticate(ctx context.Context, userID, password, code string, limiter *Limiter, now db.Instant) error {
	status, err := GetTwoFactorStatus(ctx, userID)
	if err != nil {
		return err
	}
	if !status.TotpEnabled && status.PasskeyCount > 0 && js.Trim(code) == "" {
		return passkeyRequired()
	}
	attempt, err := checkPassword(ctx, userID, password, limiter)
	if err != nil {
		return err
	}
	if status.Enabled {
		ok, err := VerifySecondFactorCode(ctx, userID, code, now)
		if err != nil {
			refundOnFault(attempt, err)
			return err
		}
		if !ok {
			return invalidCode()
		}
	}
	attempt.Release()
	return nil
}

// StepUpSession is password (and code with a second factor), valid
// for ReauthWindowMs afterwards.
func StepUpSession(ctx context.Context, userID, sessionID, password, code string, limiter *Limiter) error {
	now := clock.Now()
	if err := Reauthenticate(ctx, userID, password, code, limiter, now); err != nil {
		return err
	}
	return MarkSessionReauthenticated(ctx, userID, sessionID, now)
}

func MarkSessionReauthenticated(ctx context.Context, userID, sessionID string, now db.Instant) error {
	_, err := db.Update(ctx, "sessions", db.Values{"reauth_at": now}, "id = ? AND user_id = ?", sessionID, userID)
	return err
}

// HasRecentReauth: sessionID "" is false.
func HasRecentReauth(ctx context.Context, sessionID string, now db.Instant) (bool, error) {
	if sessionID == "" {
		return false, nil
	}
	row, err := db.First[struct {
		At *db.Instant `db:"reauth_at"`
	}](ctx, "SELECT reauth_at FROM sessions WHERE id = ? LIMIT 1", sessionID)
	return row != nil && row.At != nil && now-*row.At <= ReauthWindowMs, err
}

func totpNotEnabled(ctx context.Context, userID string) error {
	status, err := GetTwoFactorStatus(ctx, userID)
	if err == nil && !status.TotpEnabled {
		err = Err(TotpNotEnabled, "Authenticator app is not enabled.")
	}
	return err
}

func DisableTotp(ctx context.Context, userID, password, code string, limiter *Limiter) error {
	if err := totpNotEnabled(ctx, userID); err != nil {
		return err
	}
	if err := Reauthenticate(ctx, userID, password, code, limiter, clock.Now()); err != nil {
		return err
	}
	err := RemoveSecondFactor(ctx, userID, func(ctx context.Context) error {
		_, err := db.Delete(ctx, "totp_credentials", "user_id = ?", userID)
		return err
	})
	if err != nil {
		return err
	}
	return LogEvent(ctx, "totp_disabled", userID, "", Subject{})
}

func RegenerateRecoveryCodes(ctx context.Context, userID, password, code string, limiter *Limiter) ([]string, error) {
	if err := totpNotEnabled(ctx, userID); err != nil {
		return nil, err
	}
	if err := Reauthenticate(ctx, userID, password, code, limiter, clock.Now()); err != nil {
		return nil, err
	}
	return RenewRecoveryCodes(ctx, userID)
}

// RenewRecoveryCodes replaces the codes of an account with a second factor. The
// caller has confirmed the user (step-up).
func RenewRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	codes, err := db.TxValue(ctx, recoveryLock(userID), func(ctx context.Context) ([]string, error) {
		has, err := HasSecondFactor(ctx, userID)
		if err != nil {
			return nil, err
		}
		if !has {
			return nil, Err(NoSecondFactor, "Add a passkey or an authenticator app first.")
		}
		return replaceRecoveryCodes(ctx, userID)
	})
	if err != nil {
		return nil, err
	}
	return codes, LogEvent(ctx, "recovery_codes_regenerated", userID, "", Subject{})
}

// ResetTwoFactor is the administrator's recovery path for a lost device: it
// removes every second factor and pending login of the user and signs their
// other sessions out.
func ResetTwoFactor(ctx context.Context, actorID, targetID, keepSessionID string, record InTransaction[UserRef]) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		target, err := userRef(ctx, "id = ?", targetID)
		if err != nil {
			return err
		}
		for _, table := range []string{"totp_credentials", "recovery_codes", "passkeys", "auth_challenges"} {
			if _, err := db.Delete(ctx, table, "user_id = ?", targetID); err != nil {
				return err
			}
		}
		if actorID != targetID {
			keepSessionID = ""
		}
		if err := InvalidateUserSessions(ctx, targetID, keepSessionID); err != nil {
			return err
		}
		if err := LogEvent(ctx, "two_factor_reset", targetID, actorID, Subject{}); err != nil {
			return err
		}
		if record == nil {
			return nil
		}
		return record(ctx, target)
	})
}

func UsersWithTwoFactor(ctx context.Context) (map[string]bool, error) {
	ids, err := db.All[string](ctx, "SELECT user_id FROM totp_credentials WHERE confirmed_at IS NOT NULL UNION SELECT user_id FROM passkeys")
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}
