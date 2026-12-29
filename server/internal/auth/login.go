package auth

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
)

type LoginResult struct {
	User    SessionUser
	Token   string
	Session SessionInfo
}

// Authentication is a full login, or the second step it still needs.
type Authentication struct {
	Login *LoginResult
	// Pending is the short-lived half-authenticated state; it goes into a cookie.
	Pending *PendingToken
}

// IssueLogin is the full login of a user whose factors are all satisfied;
// method is the last of them, see StartSession.
func IssueLogin(ctx context.Context, userID, method string) (*LoginResult, error) {
	row, err := FindUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, userNotFound()
	}
	if err := PurgeExpiredSessions(ctx); err != nil {
		return nil, err
	}
	if err := ClearSecondFactorFailures(ctx, row.ID); err != nil {
		return nil, err
	}
	token, session, err := StartSession(ctx, row.ID, method)
	if err != nil {
		return nil, err
	}
	return &LoginResult{SessionUser{ID: row.ID, Username: row.Username, DisplayName: row.DisplayName, Role: row.Role}, token, session}, nil
}

// Authenticate returns nil for any credential failure (unknown user and wrong
// password are indistinguishable) and a RateLimitedError when blocked. With a
// second factor the password alone does not log in: a pending state is returned
// and no session exists yet. username must be trimmed and lowercased.
func Authenticate(ctx context.Context, username, password, ip string) (*Authentication, error) {
	// Reserved before anything slow so parallel guesses are counted at once. A
	// username under distributed guessing is throttled: its attempts queue up
	// (bounded; the excess is rate limited) and run one at a time.
	attempt, err := LoginLimiter.Reserve(username, ip)
	if err != nil {
		return nil, err
	}
	row, ok, err := func() (*UserRef, bool, error) {
		defer attempt.Done()
		attempt.WaitTurn()
		row, err := FindUserByUsername(ctx, username)
		if err != nil {
			return nil, false, err
		}
		if row == nil {
			VerifyAgainstDummy(password)
			return nil, false, nil
		}
		return &UserRef{row.ID, row.Username}, VerifyPassword(password, row.PasswordHash), nil
	}()
	if err != nil || row == nil {
		return nil, err
	}
	if !ok {
		// Detached: the time it takes would tell that the account exists.
		bg.Go(ctx, func(ctx context.Context) error { return recordRefused(ctx, row.ID, "password") })
		return nil, nil
	}
	attempt.Release()
	second, err := HasSecondFactor(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	if second {
		pending, err := CreatePendingLogin(ctx, row.ID, clock.Now())
		if err != nil {
			return nil, err
		}
		return &Authentication{Pending: &pending}, nil
	}
	login, err := IssueLogin(ctx, row.ID, "password")
	if err != nil {
		return nil, err
	}
	LoginLimiter.RecordSuccess(username, ip)
	return &Authentication{Login: login}, nil
}

// RecordLoginSuccess marks the client address as known for the user after a
// full login, second factor included.
func RecordLoginSuccess(ctx context.Context, userID, ip string) error {
	row, err := FindUserByID(ctx, userID)
	if err == nil && row != nil {
		LoginLimiter.RecordSuccess(row.Username, ip)
	}
	return err
}

// PendingExpiredError is the error of a second step without a live pending login.
func PendingExpiredError() error { return Err(PendingExpired, "Your sign-in expired. Start again.") }

// CompleteSecondFactor is the second step with a TOTP or recovery code. nil for
// a wrong code; an AuthError "pending_expired" without a live pending login and
// a RateLimitedError when blocked, by the client address or by the account's
// own count of wrong codes, which is the same from every address.
func CompleteSecondFactor(ctx context.Context, pendingToken, code, ip string) (*LoginResult, error) {
	now := db.Now()
	pending, err := GetPendingLogin(ctx, pendingToken, now)
	if err != nil {
		return nil, err
	}
	if pending == nil {
		return nil, PendingExpiredError()
	}
	ctx = audit.SignedIn(ctx, pending.UserID, "")
	attempt := SecondFactorLimiter.Acquire(pending.UserID, ip)
	if err := attempt.Err(); err != nil {
		return nil, err
	}
	claimed, err := ClaimPendingAttempt(ctx, pending.ID)
	if err != nil {
		return nil, err
	}
	if claimed == nil {
		return nil, PendingExpiredError()
	}
	ok, err := func() (bool, error) {
		if err := ClaimSecondFactorAttempt(ctx, pending.UserID, now); err != nil {
			attempt.Release()
			return false, err
		}
		ok, err := VerifySecondFactorCode(ctx, pending.UserID, code, now)
		if err != nil {
			// An error is not a wrong guess: give the slot back.
			attempt.Release()
			if refund := RefundSecondFactorAttempt(ctx, pending.UserID); refund != nil {
				return false, refund
			}
		}
		return ok, err
	}()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, RefuseSecondStep(ctx, *pending, *claimed, "code")
	}
	attempt.Release()
	consumed, err := ConsumePendingLogin(ctx, pending.ID)
	if err != nil {
		return nil, err
	}
	if !consumed {
		return nil, PendingExpiredError()
	}
	result, err := IssueLogin(ctx, pending.UserID, "code")
	if err != nil {
		return nil, err
	}
	LoginLimiter.RecordSuccess(result.User.Username, ip)
	return result, nil
}
