package auth

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
)

// AdminRefusal is the answer to an administrator's form whose confirmation
// failed: the status and the message under its field.
type AdminRefusal struct {
	Status int
	Errors form.Errors
}

// AdminConfirmationFailure confirms the administrator for an action: nil when
// confirmed. Failed confirmations and rate-limit hits are written to the admin
// audit log.
func AdminConfirmationFailure(ctx context.Context, admin UserRef, sessionID, password, code string) (*AdminRefusal, error) {
	err := ConfirmAdmin(ctx, admin.ID, sessionID, password, code, AdminActionLimiter)
	if err == nil {
		return nil, nil
	}
	if _, limited := RetryAfterMinutes(err); limited {
		return &AdminRefusal{429, form.Error("form", err.Error())}, RecordConfirmationRateLimited(ctx, admin)
	}
	if !isAuthError(err) {
		return nil, err
	}
	failed := func(reason, field, message string) (*AdminRefusal, error) {
		return &AdminRefusal{400, form.Error(field, message)},
			RecordAdminAction(ctx, admin, "admin_confirm_failed", AdminActionDetails{Details: "reason=" + reason})
	}
	switch errs.As(err).Code {
	case InvalidCredentials:
		return failed("password", "adminPassword", "Your password is incorrect.")
	case InvalidCode:
		return failed("code", "adminCode", "That code is not valid.")
	case PasskeyRequired:
		return &AdminRefusal{400, form.Error("form", err.Error())}, nil
	}
	return nil, err
}
