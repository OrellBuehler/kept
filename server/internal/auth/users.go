package auth

import (
	"context"
	"errors"
	"log"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/storage"
)

type NewUser struct {
	Username    string  `json:"username"`
	Password    string  `json:"password"`
	Role        string  `json:"role"`
	DisplayName *string `json:"displayName"`
}

type UserListEntry struct {
	SessionUser
	CreatedAt db.Instant `db:"created_at" json:"createdAt"`
}

// InTransaction runs inside the transaction of a change, so what it writes (an
// audit row) commits or rolls back with the change.
type InTransaction[T any] func(ctx context.Context, subject T) error

// NormalizeUsername is the stored spelling of a username.
func NormalizeUsername(username string) (string, error) {
	p := form.Parse(&form.Form{})
	out := usernameRules(p.Text("username", username))
	if !p.OK() {
		return "", errs.ForField(errs.Invalid, p.Issues()[0].Message, "username")
	}
	return out, nil
}

var userColumns = db.Cols[SessionUser]("")

func usernameTaken() error { return Err(UsernameTaken, "Username is already taken.") }

// insertUser runs inside the transaction of CreateUser and CreateFirstAdmin.
func insertUser(ctx context.Context, in NewUser, passwordHash string) (SessionUser, error) {
	var none SessionUser
	username, err := NormalizeUsername(in.Username)
	if err != nil {
		return none, err
	}
	existing, err := db.First[string](ctx, "SELECT id FROM users WHERE username = ? LIMIT 1", username)
	if err != nil {
		return none, err
	}
	if existing != nil {
		return none, usernameTaken()
	}
	row, err := db.InsertRow[SessionUser](ctx, "users", db.Values{
		"username": username, "password_hash": passwordHash, "role": in.Role, "display_name": in.DisplayName,
	})
	if err != nil {
		return none, err
	}
	return *row, nil
}

func CreateUser(ctx context.Context, in NewUser, record InTransaction[SessionUser]) (SessionUser, error) {
	hash, err := HashPassword(in.Password)
	if err != nil {
		return SessionUser{}, err
	}
	return db.TxValue(ctx, "", func(ctx context.Context) (SessionUser, error) {
		created, err := insertUser(ctx, in, hash)
		if err == nil && record != nil {
			err = record(ctx, created)
		}
		return created, err
	})
}

func setupClosed() error { return Err(SetupClosed, "Setup has already been completed.") }

func requireNoUsers(ctx context.Context) error {
	n, err := CountUsers(ctx)
	if err == nil && n > 0 {
		err = setupClosed()
	}
	return err
}

// CreateFirstAdmin is the first-run setup: it creates an administrator only
// when no user exists. The check and the insert share one locked transaction,
// so concurrent attempts cannot both win.
func CreateFirstAdmin(ctx context.Context, in NewUser) (SessionUser, error) {
	if err := requireNoUsers(ctx); err != nil {
		return SessionUser{}, err
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return SessionUser{}, err
	}
	in.Role = RoleAdmin
	return db.TxValue(ctx, "users:first-admin", func(ctx context.Context) (SessionUser, error) {
		if err := requireNoUsers(ctx); err != nil {
			return SessionUser{}, err
		}
		return insertUser(ctx, in, hash)
	})
}

func userNotFound() error { return Err(UserNotFound, "User not found.") }

func passwordHashOf(ctx context.Context, userID string) (string, error) {
	hash, err := db.First[string](ctx, "SELECT password_hash FROM users WHERE id = ? LIMIT 1", userID)
	if err != nil {
		return "", err
	}
	if hash == nil {
		return "", userNotFound()
	}
	return *hash, nil
}

// ChangePassword replaces the password of a user who knows it and ends their
// other sessions; keepSessionID "" ends all.
func ChangePassword(ctx context.Context, userID, current, next, keepSessionID string) error {
	attempt := PasswordChangeLimiter.Acquire(userID, "-")
	if err := attempt.Err(); err != nil {
		return err
	}
	hash, err := passwordHashOf(ctx, userID)
	if err != nil {
		return err
	}
	if !VerifyPassword(current, hash) {
		return Err(InvalidCredentials, "Current password is incorrect.")
	}
	attempt.Release()
	nextHash, err := HashPassword(next)
	if err != nil {
		return err
	}
	return db.Tx(ctx, func(ctx context.Context) error {
		if _, err := db.Update(ctx, "users", db.Values{"password_hash": nextHash}, "id = ?", userID); err != nil {
			return err
		}
		if err := InvalidateUserSessions(ctx, userID, keepSessionID); err != nil {
			return err
		}
		return record(ctx, "password.update", userID, Subject{})
	})
}

func ListUsers(ctx context.Context) ([]UserListEntry, error) {
	return db.All[UserListEntry](ctx, "SELECT "+db.Cols[UserListEntry]("")+" FROM users ORDER BY username")
}

// UserRef names a user.
type UserRef struct {
	ID       string `db:"id" json:"id"`
	Username string `db:"username" json:"username"`
}

type DeletableUser struct {
	ID       string `db:"id" json:"id"`
	Username string `db:"username" json:"username"`
	Role     string `db:"role" json:"role"`
}

// AssertCanDeleteUser returns the error DeleteUser would; a cheap check before
// any credential is spent.
func AssertCanDeleteUser(ctx context.Context, actorID, targetID string) (*DeletableUser, error) {
	if actorID == targetID {
		return nil, Err(CannotDeleteSelf, "You cannot delete yourself.")
	}
	target, err := db.First[DeletableUser](ctx, "SELECT id, username, role FROM users WHERE id = ? LIMIT 1", targetID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, userNotFound()
	}
	if target.Role == RoleAdmin {
		admins, err := db.Value[int64](ctx, "SELECT count(*) FROM users WHERE role = ?", RoleAdmin)
		if err != nil {
			return nil, err
		}
		if admins <= 1 {
			return nil, Err(CannotDeleteLastAdmin, "The last administrator cannot be deleted.")
		}
	}
	return target, nil
}

func DeleteUser(ctx context.Context, actorID, targetID string, record InTransaction[DeletableUser]) error {
	err := db.TxLock(ctx, "users:admin-set", func(ctx context.Context) error {
		target, err := AssertCanDeleteUser(ctx, actorID, targetID)
		if err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "users", "id = ?", targetID); err != nil {
			return err
		}
		if record == nil {
			return nil
		}
		return record(ctx, *target)
	})
	if err != nil {
		return err
	}
	if err := deleteDocumentsOfUser(ctx, targetID); err != nil {
		// The user is already gone; the document orphan sweep reclaims the blobs.
		log.Printf("could not delete document blobs: %s", errs.Describe(err))
	}
	return nil
}

func deleteDocumentsOfUser(ctx context.Context, userID string) error {
	store, err := storage.Get()
	if err != nil {
		return err
	}
	blobs, err := store.List(ctx, "documents/"+userID+"/")
	if err != nil {
		return err
	}
	var failed error
	for _, b := range blobs {
		failed = errors.Join(failed, store.Delete(ctx, b.Key))
	}
	return failed
}

func findUser(ctx context.Context, where string, arg any) (*model.User, error) {
	return db.First[model.User](ctx, "SELECT "+db.Cols[model.User]("")+" FROM users WHERE "+where+" LIMIT 1", arg)
}

// FindUserByUsername returns nil when there is no such user.
func FindUserByUsername(ctx context.Context, username string) (*model.User, error) {
	return findUser(ctx, "username = ?", username)
}

func FindUserByID(ctx context.Context, id string) (*model.User, error) {
	return findUser(ctx, "id = ?", id)
}
