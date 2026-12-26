package authpages

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type listedUser struct {
	auth.UserListEntry
	TwoFactor bool `json:"twoFactor"`
}

func usersLoad(e *web.Event) (any, error) {
	admin, err := e.RequireAdmin()
	if err != nil {
		return nil, err
	}
	with, err := auth.UsersWithTwoFactor(e.Ctx)
	if err != nil {
		return nil, err
	}
	list, err := auth.ListUsers(e.Ctx)
	if err != nil {
		return nil, err
	}
	users := make([]listedUser, len(list))
	for i, u := range list {
		users[i] = listedUser{u, with[u.ID]}
	}
	log, err := auth.ListAdminAuditLog(e.Ctx, admin.Role, auth.AuditLogPageSize)
	if err != nil {
		return nil, err
	}
	mode, err := auth.AdminConfirmMode(e.Ctx, admin.ID)
	if err != nil {
		return nil, err
	}
	return web.M{"users": users, "audit": log, "confirmMode": mode}, nil
}

type confirmation struct{ password, code string }

func parseConfirmation(p *form.Parser) confirmation {
	return confirmation{auth.AdminPasswordField(p, "adminPassword"), auth.AdminCodeField(p, "adminCode")}
}

// confirm answers the refusal of an administrator's confirmation, if any.
// values are echoed back when the form has them.
func confirm(e *web.Event, admin auth.UserRef, in confirmation, values jsonx.Object) (refusedForm bool, answer any, err error) {
	refusal, err := auth.AdminConfirmationFailure(e.Ctx, admin, sessionID(e), in.password, in.code)
	if err != nil {
		return true, nil, err
	}
	if refusal == nil {
		return false, nil, nil
	}
	if values == nil {
		answer, err = refused(refusal.Status, refusal.Errors)
	} else {
		answer, err = refusedWith(refusal.Status, refusal.Errors, values)
	}
	return true, answer, err
}

// adminForm is an action of an administrator: parse the form, then run.
func adminForm(run func(e *web.Event, admin auth.UserRef, f *form.Form) (any, error)) web.Action {
	return func(e *web.Event) (any, error) {
		user, err := e.RequireAdmin()
		if err != nil {
			return nil, err
		}
		f, err := e.Form()
		if err != nil {
			return nil, err
		}
		return run(e, auth.UserRef{ID: user.ID, Username: user.Username}, f)
	}
}

func createUser(e *web.Event, admin auth.UserRef, f *form.Form) (any, error) {
	values := f.Values("username", "role", "displayName")
	p := form.Parse(f)
	by := parseConfirmation(p)
	in := auth.NewUser{Username: auth.UsernameField(p, "username"), Password: auth.NewPasswordField(p, "password"),
		Role: auth.RoleField(p, "role"), DisplayName: auth.DisplayNameField(p, "displayName")}
	if !p.OK() {
		return refusedWith(400, p.Errors(), values)
	}
	// Cheap preconditions first: a confirmation that cannot lead to a change
	// must not spend the TOTP step or a recovery code. CreateUser re-checks
	// inside its transaction.
	existing, err := auth.FindUserByUsername(e.Ctx, in.Username)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return refusedWith(400, form.Error("username", "Username is already taken."), values)
	}
	if no, answer, err := confirm(e, admin, by, values); no {
		return answer, err
	}
	created, err := auth.CreateUser(e.Ctx, in, func(ctx context.Context, u auth.SessionUser) error {
		return auth.RecordAdminAction(ctx, admin, "user_create",
			auth.AdminActionDetails{Target: &auth.UserRef{ID: u.ID, Username: u.Username}, Details: "role=" + u.Role})
	})
	if errs.Is(err, auth.UsernameTaken) {
		return refusedWith(400, form.Error("username", err.Error()), values)
	}
	if err != nil {
		return nil, err
	}
	return web.M{"created": true, "username": created.Username}, nil
}

// refusedTarget answers an expected refusal of an operation on a user.
func refusedTarget(err error) (any, error) {
	if e := errs.As(err); e != nil && e.Name == "AuthError" {
		return refused(400, formError(e.Message))
	}
	return nil, err
}

// onUser parses the forms that act on one user.
func onUser(run func(e *web.Event, admin auth.UserRef, by confirmation, userID string) (any, error)) web.Action {
	return adminForm(func(e *web.Event, admin auth.UserRef, f *form.Form) (any, error) {
		p := form.Parse(f)
		by := parseConfirmation(p)
		id := p.Str("userId").Min(1, "Missing user.").Get()
		if !p.OK() {
			return refused(400, p.Errors())
		}
		return run(e, admin, by, id)
	})
}

func deleteUser(e *web.Event, admin auth.UserRef, by confirmation, id string) (any, error) {
	// Cheap preconditions before the confirmation spends a TOTP step or
	// recovery code; DeleteUser re-checks them inside its transaction.
	if _, err := auth.AssertCanDeleteUser(e.Ctx, admin.ID, id); err != nil {
		return refusedTarget(err)
	}
	if no, answer, err := confirm(e, admin, by, nil); no {
		return answer, err
	}
	err := auth.DeleteUser(e.Ctx, admin.ID, id, func(ctx context.Context, u auth.DeletableUser) error {
		return auth.RecordAdminAction(ctx, admin, "user_delete",
			auth.AdminActionDetails{Target: &auth.UserRef{ID: u.ID, Username: u.Username}, Details: "role=" + u.Role})
	})
	if err != nil {
		return refusedTarget(err)
	}
	return web.M{"deleted": true}, nil
}

func record(admin auth.UserRef, what string) auth.InTransaction[auth.UserRef] {
	return func(ctx context.Context, target auth.UserRef) error {
		return auth.RecordAdminAction(ctx, admin, what, auth.AdminActionDetails{Target: &target})
	}
}

func resetPassword(e *web.Event, admin auth.UserRef, by confirmation, id string) (any, error) {
	// Cheap preconditions before the confirmation spends a TOTP step or
	// recovery code; ResetPassword re-checks them.
	if err := auth.AssertCanResetPassword(e.Ctx, admin.ID, id); err != nil {
		return refusedTarget(err)
	}
	if no, answer, err := confirm(e, admin, by, nil); no {
		return answer, err
	}
	reset, err := auth.ResetPassword(e.Ctx, *e.User, id, record(admin, "user_reset_password"))
	if err != nil {
		return refusedTarget(err)
	}
	return web.M{"passwordReset": true, "username": reset.Username, "temporaryPassword": reset.Password}, nil
}

func resetTwoFactor(e *web.Event, admin auth.UserRef, by confirmation, id string) (any, error) {
	// The target must exist before a confirmation spends a TOTP step or
	// recovery code. Resetting yourself is allowed (lost device).
	target, err := auth.FindUserByID(e.Ctx, id)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return refused(400, formError("User not found."))
	}
	if no, answer, err := confirm(e, admin, by, nil); no {
		return answer, err
	}
	if err := auth.ResetTwoFactor(e.Ctx, admin.ID, id, sessionID(e), record(admin, "user_reset_two_factor")); err != nil {
		return refusedTarget(err)
	}
	return web.M{"twoFactorReset": true}, nil
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/admin/users",
		Load:  usersLoad,
		Actions: map[string]web.Action{
			"create":         adminForm(createUser),
			"delete":         onUser(deleteUser),
			"resetPassword":  onUser(resetPassword),
			"resetTwoFactor": onUser(resetTwoFactor),
		},
	})
}
