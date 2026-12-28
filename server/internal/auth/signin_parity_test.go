package auth_test

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

// at is the moment a call names, or the current one.
func momentOr(now db.Instant) db.Instant {
	if now == 0 {
		return clock.Now()
	}
	return now
}

func freezeAt(now db.Instant) {
	if now != 0 {
		clock.Freeze(now)
	}
}

func TestSignInParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"auth/admin-audit.recordAdminAction": auth.RecordAdminAction,
		"auth/admin-audit.recordConfirmationRateLimited": func(ctx context.Context, actor auth.UserRef, now db.Instant) error {
			freezeAt(now)
			return auth.RecordConfirmationRateLimited(ctx, actor)
		},
		"auth/admin-audit.listAdminAuditLog": func(ctx context.Context, actor auth.SessionUser, limit int) ([]auth.AdminAuditEntry, error) {
			if limit == 0 {
				limit = auth.AuditLogPageSize
			}
			return auth.ListAdminAuditLog(ctx, actor.Role, limit)
		},
		"auth/admin-confirm.adminConfirmMode": auth.AdminConfirmMode,
		"auth/admin-confirm.consumeDownloadToken": func(token, userID string, now db.Instant) bool {
			return auth.ConsumeDownloadToken(token, userID, momentOr(now).Ms())
		},
		"auth/admin-confirm.issueDownloadToken": func(userID string, now db.Instant) string {
			return auth.IssueDownloadToken(userID, momentOr(now).Ms())
		},
		"auth/admin-confirm.resetDownloadTokens": auth.ResetDownloadTokens,

		"auth/challenges.approveAppSignIn": func(ctx context.Context, request, userID string) (*string, error) {
			code, err := auth.ApproveAppSignIn(ctx, request, userID)
			return optionalText(code), err
		},
		"auth/challenges.claimPendingAttempt": auth.ClaimPendingAttempt,
		"auth/challenges.createAppSignIn": func(ctx context.Context, now db.Instant) (auth.AppSignIn, error) {
			return auth.CreateAppSignIn(ctx, momentOr(now))
		},
		"auth/challenges.createPendingLogin": func(ctx context.Context, userID string, now db.Instant) (auth.PendingToken, error) {
			return auth.CreatePendingLogin(ctx, userID, momentOr(now))
		},
		"auth/challenges.createWebauthnChallenge": func(ctx context.Context, kind, userID, challenge string, now db.Instant) (string, error) {
			return auth.CreateWebauthnChallenge(ctx, kind, userID, challenge, momentOr(now))
		},
		"auth/challenges.failClaimedAttempt": auth.FailClaimedAttempt,
		"auth/challenges.getPendingLogin": func(ctx context.Context, token string, now db.Instant) (*auth.PendingLogin, error) {
			return auth.GetPendingLogin(ctx, token, momentOr(now))
		},
		"auth/challenges.isOpenAppSignIn":     auth.IsOpenAppSignIn,
		"auth/challenges.setPendingChallenge": auth.SetPendingChallenge,
		"auth/challenges.takeAppSignIn": func(ctx context.Context, request, secret, code string, now db.Instant) (any, error) {
			taken, err := auth.TakeAppSignIn(ctx, request, secret, code, momentOr(now))
			switch {
			case taken == nil:
				return nil, err
			case taken.Pending:
				return "pending", err
			}
			return map[string]any{"userId": taken.UserID}, err
		},
		"auth/challenges.takeWebauthnChallenge": func(ctx context.Context, id, kind, userID string, now db.Instant) (*string, error) {
			c, err := auth.TakeWebauthnChallenge(ctx, id, kind, userID, momentOr(now))
			return optionalText(c), err
		},

		"auth/password-reset.resetPassword":           auth.ResetPassword,
		"auth/password-reset.resetPasswordFromServer": auth.ResetPasswordFromServer,
		"auth/password.generateTemporaryPassword":     func(any, any) string { return auth.GenerateTemporaryPassword() },
		"auth/password.verifyPassword":                auth.VerifyPassword,

		"auth/routing.isApiPath":          auth.IsAPIPath,
		"auth/routing.isAppApiPath":       auth.IsAppAPIPath,
		"auth/routing.isCrossOriginPath":  func(p string) bool { return auth.IsCrossOriginPath(p) },
		"auth/routing.isExternalApiPath":  auth.IsExternalAPIPath,
		"auth/routing.isMcpPath":          auth.IsMCPPath,
		"auth/routing.isPublicAppApiPath": auth.IsPublicAppAPIPath,
		"auth/routing.isPublicPath":       auth.IsPublicPath,
		"auth/routing.safeRedirectTo":     auth.SafeRedirect,

		"auth/sessions.createSession": func(ctx context.Context, userID string, now db.Instant) (map[string]any, error) {
			freezeAt(now)
			token, session, err := auth.CreateSession(ctx, userID)
			return map[string]any{"token": token, "session": session}, err
		},
		"auth/sessions.validateSessionToken": func(ctx context.Context, token string, now db.Instant) (any, error) {
			v, err := auth.ValidateSessionAt(ctx, token, momentOr(now))
			if v == nil {
				return nil, err
			}
			return map[string]any{"user": v.User, "session": v.Session, "refreshed": v.Refreshed}, err
		},
		"auth/sessions.hashToken":              auth.HashToken,
		"auth/sessions.invalidateSession":      auth.InvalidateSession,
		"auth/sessions.invalidateUserSessions": auth.InvalidateUserSessions,
		"auth/sessions.purgeExpiredSessions": func(ctx context.Context, now db.Instant) error {
			freezeAt(now)
			return auth.PurgeExpiredSessions(ctx)
		},

		"auth/totp.base32Decode":       auth.Base32Decode,
		"auth/totp.base32Encode":       auth.Base32Encode,
		"auth/totp.generateTotpSecret": auth.GenerateTotpSecret,
		"auth/totp.otpauthUri":         auth.OtpauthURI,
		"auth/totp.totpCode":           auth.TotpCode,
		"auth/totp.totpStep":           auth.TotpStep,
		"auth/totp.verifyTotp":         auth.VerifyTotp,

		"auth/two-factor.confirmTotpEnrolment": func(ctx context.Context, userID, code string, now db.Instant) ([]string, error) {
			return auth.ConfirmTotpEnrolment(ctx, userID, code, momentOr(now))
		},
		"auth/two-factor.consumeRecoveryCode": auth.ConsumeRecoveryCode,
		"auth/two-factor.consumeTotpCode": func(ctx context.Context, userID, code string, now db.Instant) (bool, error) {
			return auth.ConsumeTotpCode(ctx, userID, code, momentOr(now), false)
		},
		"auth/two-factor.getPendingTotpEnrolment": auth.GetPendingTotpEnrolment,
		"auth/two-factor.getTwoFactorStatus":      auth.GetTwoFactorStatus,
		// null when no codes were issued.
		"auth/two-factor.issueMissingRecoveryCodes": func(ctx context.Context, userID string) (any, error) {
			codes, err := auth.IssueMissingRecoveryCodes(ctx, userID)
			if codes == nil {
				return nil, err
			}
			return codes, err
		},
		"auth/two-factor.renewRecoveryCodes": auth.RenewRecoveryCodes,
		"auth/two-factor.hasRecentReauth": func(ctx context.Context, sessionID string, now db.Instant) (bool, error) {
			return auth.HasRecentReauth(ctx, sessionID, momentOr(now))
		},
		"auth/two-factor.markSessionReauthenticated": func(ctx context.Context, userID, sessionID string, now db.Instant) error {
			return auth.MarkSessionReauthenticated(ctx, userID, sessionID, momentOr(now))
		},
		"auth/two-factor.resetTwoFactor":     auth.ResetTwoFactor,
		"auth/two-factor.startTotpEnrolment": auth.StartTotpEnrolment,
		"auth/two-factor.usersWithTwoFactor": auth.UsersWithTwoFactor,
		"auth/two-factor.verifySecondFactorCode": func(ctx context.Context, userID, code string, now db.Instant) (bool, error) {
			return auth.VerifySecondFactorCode(ctx, userID, code, momentOr(now))
		},

		"auth/users.changePassword":     auth.ChangePassword,
		"auth/users.countUsers":         auth.CountUsers,
		"auth/users.createFirstAdmin":   auth.CreateFirstAdmin,
		"auth/users.createUser":         auth.CreateUser,
		"auth/users.deleteUser":         auth.DeleteUser,
		"auth/users.findUserById":       auth.FindUserByID,
		"auth/users.findUserByUsername": auth.FindUserByUsername,
		"auth/users.listUsers":          auth.ListUsers,
	}, parity.Skip{
		"auth/admin-confirm.consumeDownloadToken @ download tokens > work once, for their user, within the ttl #1":       "needs what an earlier call in the recorded process issued; it has a test of its own",
		"auth/admin-confirm.consumeDownloadToken @ backup download > keeps the link when only the headers are asked for": "needs what an earlier call in the recorded process issued; download_test.go of the backup page covers it",
		"auth/users.changePassword @ users > changePassword > rate limits wrong current-password guesses per user #2":    "the limiter was filled by earlier calls in the recorded process; TestPasswordChangeLimit covers it",
	})
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
