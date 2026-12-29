package auth

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
)

// replacePassword sets a password without the old one: everything signed in or
// half signed in is ended, web and app sessions alike. API tokens, connected
// applications and two-step verification stay, as after a password change.
func replacePassword(ctx context.Context, userID, hash, actorID string) error {
	if _, err := db.Update(ctx, "users", db.Values{"password_hash": hash}, "id = ?", userID); err != nil {
		return err
	}
	if _, err := db.Delete(ctx, "auth_challenges", "user_id = ?", userID); err != nil {
		return err
	}
	if err := InvalidateUserSessions(ctx, userID, ""); err != nil {
		return err
	}
	return LogEvent(ctx, "password_reset", userID, actorID, Subject{})
}

// AssertCanResetPassword returns the error ResetPassword would; a cheap check
// before any credential is spent.
func AssertCanResetPassword(ctx context.Context, actorID, targetID string) error {
	if actorID == targetID {
		return Err(CannotResetSelf, "Change your own password under Settings > Account.")
	}
	_, err := userRef(ctx, "id = ?", targetID)
	return err
}

func userRef(ctx context.Context, where string, arg any) (UserRef, error) {
	u, err := db.First[UserRef](ctx, "SELECT id, username FROM users WHERE "+where+" LIMIT 1", arg)
	switch {
	case err != nil:
		return UserRef{}, err
	case u == nil:
		return UserRef{}, userNotFound()
	}
	return *u, nil
}

type PasswordReset struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// ResetPassword is an administrator giving another user a temporary password,
// returned this once.
func ResetPassword(ctx context.Context, actor SessionUser, targetID string, record InTransaction[UserRef]) (*PasswordReset, error) {
	if actor.Role != RoleAdmin {
		return nil, Err(Forbidden, "Administrator access required.")
	}
	if err := AssertCanResetPassword(ctx, actor.ID, targetID); err != nil {
		return nil, err
	}
	password := GenerateTemporaryPassword()
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	out := &PasswordReset{Password: password}
	err = db.Tx(ctx, func(ctx context.Context) error {
		target, err := userRef(ctx, "id = ?", targetID)
		if err != nil {
			return err
		}
		out.Username = target.Username
		if err := replacePassword(ctx, target.ID, hash, actor.ID); err != nil {
			return err
		}
		if record == nil {
			return nil
		}
		return record(ctx, target)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// serverActor is who the audit log names for the command on the server.
var serverActor = UserRef{ID: "server", Username: "Server command"}

func foldUsername(v string) string { return js.Lower(js.Trim(v)) }

// FindUserToReset returns nil when there is no such user.
func FindUserToReset(ctx context.Context, username string) (*UserRef, error) {
	return db.First[UserRef](ctx, "SELECT id, username FROM users WHERE username = ? LIMIT 1", foldUsername(username))
}

func passwordProblem(password string) string {
	p := form.Parse(&form.Form{})
	passwordRules(p.Text("password", password))
	if p.OK() {
		return ""
	}
	return p.Issues()[0].Message
}

// ResetPasswordFromServer is for the command on the server, when no
// administrator can sign in.
func ResetPasswordFromServer(ctx context.Context, username, password string) (UserRef, error) {
	if problem := passwordProblem(password); problem != "" {
		return UserRef{}, errs.ForField(errs.Invalid, problem, "password")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return UserRef{}, err
	}
	return db.TxValue(ctx, "", func(ctx context.Context) (UserRef, error) {
		target, err := userRef(ctx, "username = ?", foldUsername(username))
		if err != nil {
			return target, err
		}
		if err := replacePassword(ctx, target.ID, hash, serverActor.ID); err != nil {
			return target, err
		}
		return target, RecordAdminAction(ctx, serverActor, "user_reset_password", AdminActionDetails{Target: &target})
	})
}
