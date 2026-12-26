package auth

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/model"
)

const (
	PendingCookie = "kept_pending"
	// PendingLoginTtlMs: the half-authenticated state (password ok, second factor outstanding) is short-lived.
	PendingLoginTtlMs     = 5 * 60 * 1000
	PasskeyChallengeTtlMs = 5 * 60 * 1000
	// MaxPendingAttempts: wrong second-factor attempts before the password has to be entered again.
	MaxPendingAttempts = 5
	// AppSignInTtlMs: an app's sign-in through the browser, time to sign in on the web and return.
	AppSignInTtlMs = 10 * 60 * 1000
)

// Kinds of challenges.
const (
	kindLogin           = "login"
	kindAppSignIn       = "app_signin"
	PasskeyRegisterKind = "passkey_register"
	PasskeyLoginKind    = "passkey_login"
	PasskeyStepUpKind   = "passkey_stepup"
)

type PendingLogin struct {
	ID        string  `db:"id" json:"id"`
	UserID    string  `db:"user_id" json:"userId"`
	Attempts  int64   `db:"attempts" json:"attempts"`
	Challenge *string `db:"challenge" json:"challenge"`
}

func PurgeExpiredChallenges(ctx context.Context, now db.Instant) error {
	_, err := db.Delete(ctx, "auth_challenges", "expires_at < ?", now)
	return err
}

// PendingToken is what the pending cookie holds.
type PendingToken struct {
	Token     string     `json:"token"`
	ExpiresAt db.Instant `json:"expiresAt"`
}

func CreatePendingLogin(ctx context.Context, userID string, now db.Instant) (PendingToken, error) {
	out := PendingToken{crypto.Token(32), now.Add(PendingLoginTtlMs)}
	if err := PurgeExpiredChallenges(ctx, now); err != nil {
		return PendingToken{}, err
	}
	_, err := db.Insert(ctx, "auth_challenges", db.Values{"id": HashToken(out.Token), "user_id": userID, "kind": kindLogin, "expires_at": out.ExpiresAt})
	return out, err
}

// GetPendingLogin returns nil when the token names no live pending login.
func GetPendingLogin(ctx context.Context, token string, now db.Instant) (*PendingLogin, error) {
	if token == "" {
		return nil, nil
	}
	id := HashToken(token)
	row, err := db.First[model.AuthChallenge](ctx, "SELECT "+db.Cols[model.AuthChallenge]("")+
		" FROM auth_challenges WHERE id = ? AND kind = ? LIMIT 1", id, kindLogin)
	if err != nil || row == nil || row.UserID == nil || *row.UserID == "" {
		return nil, err
	}
	if row.ExpiresAt <= now {
		_, err := db.Delete(ctx, "auth_challenges", "id = ?", id)
		return nil, err
	}
	return &PendingLogin{ID: id, UserID: *row.UserID, Attempts: row.Attempts, Challenge: row.Challenge}, nil
}

func DeletePendingLogin(ctx context.Context, id string) error {
	_, err := db.Delete(ctx, "auth_challenges", "id = ?", id)
	return err
}

// ClaimPendingAttempt claims one second-factor attempt before the code is
// checked. The cap is enforced by the UPDATE itself, so parallel guesses (from
// any address) can claim at most MaxPendingAttempts between them; the rest get
// nil, and an exhausted pending login is deleted.
func ClaimPendingAttempt(ctx context.Context, id string) (*int64, error) {
	n, err := db.First[int64](ctx, "UPDATE auth_challenges SET attempts = attempts + 1, updated_at = ? WHERE id = ? AND kind = ? AND attempts < ? RETURNING attempts",
		db.Now(), id, kindLogin, MaxPendingAttempts)
	if err != nil || n != nil {
		return n, err
	}
	_, err = db.Delete(ctx, "auth_challenges", "id = ? AND attempts >= ?", id, MaxPendingAttempts)
	return nil, err
}

// FailClaimedAttempt: a claimed attempt turned out wrong; the pending login is
// destroyed once the cap is reached.
func FailClaimedAttempt(ctx context.Context, id string, claimed int64) error {
	if claimed >= MaxPendingAttempts {
		return DeletePendingLogin(ctx, id)
	}
	return nil
}

// ConsumePendingLogin removes the pending login after a successful second
// factor. True for exactly one caller: of two parallel valid factors only the
// one that removes the row may go on to create a session.
func ConsumePendingLogin(ctx context.Context, id string) (bool, error) {
	n, err := db.Delete(ctx, "auth_challenges", "id = ? AND kind = ?", id, kindLogin)
	return n == 1, err
}

func SetPendingChallenge(ctx context.Context, id, challenge string) error {
	_, err := db.Update(ctx, "auth_challenges", db.Values{"challenge": challenge}, "id = ?", id)
	return err
}

// TakePendingChallenge reads and clears the WebAuthn challenge of a pending
// login, "" when there is none. The clear is a compare-and-set on the value
// that was read, so of parallel takers only one gets the challenge.
func TakePendingChallenge(ctx context.Context, id string) (string, error) {
	row, err := db.First[struct {
		Challenge *string `db:"challenge"`
	}](ctx, "SELECT challenge FROM auth_challenges WHERE id = ? LIMIT 1", id)
	if err != nil || row == nil || row.Challenge == nil || *row.Challenge == "" {
		return "", err
	}
	n, err := db.Update(ctx, "auth_challenges", db.Values{"challenge": nil}, "id = ? AND challenge = ?", id, *row.Challenge)
	if err != nil || n != 1 {
		return "", err
	}
	return *row.Challenge, nil
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// CreateWebauthnChallenge stores a ceremony's challenge; userID "" is nobody.
func CreateWebauthnChallenge(ctx context.Context, kind, userID, challenge string, now db.Instant) (string, error) {
	if err := PurgeExpiredChallenges(ctx, now); err != nil {
		return "", err
	}
	id := db.ID()
	_, err := db.Insert(ctx, "auth_challenges", db.Values{"id": id, "user_id": nullable(userID), "kind": kind,
		"challenge": challenge, "expires_at": now.Add(PasskeyChallengeTtlMs)})
	return id, err
}

// TakeWebauthnChallenge is single use: the row is deleted whether or not the
// ceremony then succeeds, and handed to exactly one caller. "" when there is
// no usable challenge.
func TakeWebauthnChallenge(ctx context.Context, id, kind, userID string, now db.Instant) (string, error) {
	row, err := db.First[model.AuthChallenge](ctx, "DELETE FROM auth_challenges WHERE id = ? AND kind = ? RETURNING "+
		db.Cols[model.AuthChallenge](""), id, kind)
	if err != nil || row == nil || row.ExpiresAt <= now || row.Challenge == nil {
		return "", err
	}
	if owner := row.UserID; userID == "" && owner != nil || userID != "" && (owner == nil || *owner != userID) {
		return "", nil
	}
	return *row.Challenge, nil
}

type AppSignIn struct {
	// Request is public: it travels through the browser and names the request on the approval page.
	Request string `json:"request"`
	// Secret stays in the app: needed, with the code of the approval, to turn the request into a session.
	Secret    string     `json:"secret"`
	ExpiresAt db.Instant `json:"expiresAt"`
}

// CreateAppSignIn starts an app's sign-in through the browser. The row is keyed
// by the hash of the request and holds the hash of the secret; it belongs to
// nobody until a signed-in user approves it.
func CreateAppSignIn(ctx context.Context, now db.Instant) (AppSignIn, error) {
	out := AppSignIn{crypto.Token(32), crypto.Token(32), now.Add(AppSignInTtlMs)}
	if err := PurgeExpiredChallenges(ctx, now); err != nil {
		return AppSignIn{}, err
	}
	_, err := db.Insert(ctx, "auth_challenges", db.Values{"id": HashToken(out.Request), "user_id": nil, "kind": kindAppSignIn,
		"challenge": HashToken(out.Secret), "expires_at": out.ExpiresAt})
	return out, err
}

const openAppSignIn = "id = ? AND kind = ? AND user_id IS NULL AND expires_at > ?"

// IsOpenAppSignIn is true while request names a sign-in nobody has approved yet.
func IsOpenAppSignIn(ctx context.Context, request string) (bool, error) {
	if request == "" {
		return false, nil
	}
	row, err := db.First[string](ctx, "SELECT id FROM auth_challenges WHERE "+openAppSignIn+" LIMIT 1", HashToken(request), kindAppSignIn, db.Now())
	return row != nil, err
}

// approvedChallenge is what the row of an approved request holds: only secret
// and code together make it.
func approvedChallenge(secretHash, code string) string { return HashToken(secretHash + "." + code) }

// ApproveAppSignIn hands the request to a user and returns the one-time code
// that goes back to the app in the return address, or "" when the request is
// not open (for all but one of several approvers, too). The code is what ties
// the session to the device the approval happened on: whoever started the
// request elsewhere holds the secret but never sees the code.
func ApproveAppSignIn(ctx context.Context, request, userID string) (string, error) {
	id, now := HashToken(request), db.Now()
	row, err := db.First[struct {
		Challenge *string `db:"challenge"`
	}](ctx, "SELECT challenge FROM auth_challenges WHERE "+openAppSignIn+" LIMIT 1", id, kindAppSignIn, now)
	if err != nil || row == nil || row.Challenge == nil || *row.Challenge == "" {
		return "", err
	}
	code := crypto.Token(32)
	n, err := db.Update(ctx, "auth_challenges", db.Values{"user_id": userID, "challenge": approvedChallenge(*row.Challenge, code)},
		openAppSignIn+" AND challenge = ?", id, kindAppSignIn, now, *row.Challenge)
	if err != nil || n != 1 {
		return "", err
	}
	return code, nil
}

// TakenSignIn is an app sign-in that is waiting for approval, or approved.
type TakenSignIn struct {
	UserID  string
	Pending bool
}

// TakeAppSignIn consumes an approved request for the holder of its secret and
// of the code the approval made. Pending while nobody has approved it (the row
// stays); nil when it is unknown, expired, already used, or secret or code are
// not its own.
func TakeAppSignIn(ctx context.Context, request, secret, code string, now db.Instant) (*TakenSignIn, error) {
	id, secretHash := HashToken(request), HashToken(secret)
	taken, err := db.First[model.AuthChallenge](ctx, "DELETE FROM auth_challenges WHERE id = ? AND kind = ? AND user_id IS NOT NULL AND challenge = ? RETURNING "+
		db.Cols[model.AuthChallenge](""), id, kindAppSignIn, approvedChallenge(secretHash, code))
	if err != nil {
		return nil, err
	}
	if taken != nil {
		if taken.UserID == nil || *taken.UserID == "" || taken.ExpiresAt <= now {
			return nil, nil
		}
		return &TakenSignIn{UserID: *taken.UserID}, nil
	}
	expires, err := db.First[db.Instant](ctx, "SELECT expires_at FROM auth_challenges WHERE id = ? AND kind = ? AND user_id IS NULL AND challenge = ? LIMIT 1",
		id, kindAppSignIn, secretHash)
	if err != nil || expires == nil || *expires <= now {
		return nil, err
	}
	return &TakenSignIn{Pending: true}, nil
}
