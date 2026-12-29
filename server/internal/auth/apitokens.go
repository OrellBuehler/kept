package auth

import (
	"context"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/scopes"
)

const (
	MaxActiveTokens    = 25
	MaxTokenCategories = 100
	MaxTokenAccounts   = 100
	TokenNameMax       = 64
	// LastUsedThrottleMs: lastUsedAt is written at most this often per token.
	LastUsedThrottleMs = 60_000
	// MaxTokenLifetimeMs is the longest an expiry may lie in the future.
	MaxTokenLifetimeMs = 5 * 365 * 24 * 60 * 60 * 1000
	tokenPrefixLength  = len(scopes.TokenPrefix) + 6
	// A token is the prefix plus 43 base64url characters; anything much longer is not worth hashing.
	maxTokenLength = 128
)

// TokenAccess is what the owner chose a token or connection to be allowed; the
// nil id lists mean everything, the nil hidden list nothing.
type TokenAccess struct {
	Scopes       []string    `json:"scopes"`
	CategoryIDs  []string    `json:"categoryIds"`
	AccountIDs   []string    `json:"accountIds"`
	HiddenFields []string    `json:"hiddenFields"`
	ExpiresAt    *db.Instant `json:"expiresAt"`
}

type NewAPIToken struct {
	Name string `json:"name"`
	TokenAccess
}

type APITokenInfo struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Prefix       string      `json:"prefix"`
	Scopes       []string    `json:"scopes"`
	CategoryIDs  scopes.List `json:"categoryIds"`
	AccountIDs   scopes.List `json:"accountIds"`
	HiddenFields []string    `json:"hiddenFields"`
	LastUsedAt   *int64      `json:"lastUsedAt"`
	ExpiresAt    *int64      `json:"expiresAt"`
	RevokedAt    *int64      `json:"revokedAt"`
	CreatedAt    int64       `json:"createdAt"`
}

type CreatedAPIToken struct {
	// Token is the plaintext, which exists nowhere else.
	Token string       `json:"token"`
	Info  APITokenInfo `json:"info"`
}

// Verification is the outcome of presenting a token: the credential, or why it
// was refused ("invalid", "revoked", "expired").
type Verification struct {
	OK     bool
	Token  CredentialAuth
	Reason string
}

func (v Verification) JSONObject() jsonx.Object {
	if v.OK {
		return jsonx.Object{{Key: "ok", Value: true}, {Key: "token", Value: v.Token}}
	}
	return jsonx.Object{{Key: "ok", Value: false}, {Key: "reason", Value: v.Reason}}
}

// Millis is an instant column as epoch milliseconds, nil for NULL.
func Millis(t *db.Instant) *int64 {
	if t == nil {
		return nil
	}
	ms := int64(*t)
	return &ms
}

type apiTokenRow struct {
	model.ApiToken
}

func (r apiTokenRow) lists() (held []string, categories, accounts scopes.List, hidden []string, err error) {
	hidden = []string{}
	for _, c := range []struct {
		column db.JSON
		into   any
	}{{r.Scopes, &held}, {r.CategoryIds, &categories}, {r.AccountIds, &accounts}, {r.HiddenFields, &hidden}} {
		if err = c.column.Into(c.into); err != nil {
			return
		}
	}
	return
}

func (r apiTokenRow) info() (APITokenInfo, error) {
	held, categories, accounts, hidden, err := r.lists()
	return APITokenInfo{
		ID: r.ID, Name: r.Name, Prefix: r.Prefix, Scopes: held, CategoryIDs: categories, AccountIDs: accounts, HiddenFields: hidden,
		LastUsedAt: Millis(r.LastUsedAt), ExpiresAt: Millis(r.ExpiresAt), RevokedAt: Millis(r.RevokedAt), CreatedAt: int64(r.CreatedAt),
	}, err
}

var apiTokenColumns = db.Cols[model.ApiToken]("")

// AssertExpiry fails unless the expiry is nil or in the future and within five years.
func AssertExpiry(expiresAt *db.Instant) error {
	if expiresAt == nil {
		return nil
	}
	now := clock.Now()
	if *expiresAt <= now {
		return errs.ForField(errs.Invalid, "The expiry must be in the future.", "expires")
	}
	if *expiresAt > now.Add(MaxTokenLifetimeMs) {
		return errs.ForField(errs.Invalid, "The expiry must be within five years.", "expires")
	}
	return nil
}

// AssertOwnRestrictions fails unless every restriction id names one of the
// user's own categories or accounts.
func AssertOwnRestrictions(ctx context.Context, userID string, categoryIDs, accountIDs []string) error {
	for _, c := range []struct {
		ids                   []string
		table, message, field string
	}{
		{categoryIDs, "categories", "Choose your own categories.", "categoryIds"},
		{accountIDs, "accounts", "Choose your own accounts.", "accountIds"},
	} {
		if c.ids == nil {
			continue
		}
		owned, err := db.Value[int64](ctx, "SELECT count(*) FROM "+c.table+" WHERE user_id = ? AND id IN (?)", userID, c.ids)
		if err != nil {
			return err
		}
		if owned != int64(len(c.ids)) {
			return errs.ForField(errs.Invalid, c.message, c.field)
		}
	}
	return nil
}

func uniqueIDs(ids []string) []string {
	if ids == nil {
		return nil
	}
	out := []string{}
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// CreateAPIToken creates a token and returns its plaintext: only its hash is
// stored. The category and account restrictions must name the user's own.
func CreateAPIToken(ctx context.Context, userID string, in NewAPIToken) (*CreatedAPIToken, error) {
	if err := AssertExpiry(in.ExpiresAt); err != nil {
		return nil, err
	}
	now := clock.Now()
	token := scopes.TokenPrefix + crypto.Token(32)
	accountIDs := uniqueIDs(in.AccountIDs)
	return db.TxValue(ctx, "api-tokens:"+userID, func(ctx context.Context) (*CreatedAPIToken, error) {
		live, err := db.Value[int64](ctx, "SELECT count(*) FROM api_tokens WHERE user_id = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)", userID, now)
		if err != nil {
			return nil, err
		}
		if live >= MaxActiveTokens {
			return nil, errs.Newf(errs.Invalid, "You can have at most %d active tokens. Revoke one first.", MaxActiveTokens)
		}
		if err := AssertOwnRestrictions(ctx, userID, in.CategoryIDs, accountIDs); err != nil {
			return nil, err
		}
		row, err := db.InsertRow[model.ApiToken](ctx, "api_tokens", db.Values{
			"created_at": now, "updated_at": now,
			"user_id": userID, "name": in.Name, "token_hash": HashToken(token), "prefix": token[:tokenPrefixLength],
			"scopes": db.ToJSON(in.Scopes), "category_ids": scopes.List(in.CategoryIDs).DB(), "account_ids": scopes.List(accountIDs).DB(),
			"hidden_fields": scopes.List(scopes.NormalizeHidden(in.HiddenFields)).DB(), "expires_at": in.ExpiresAt,
		})
		if err != nil {
			return nil, err
		}
		info, err := apiTokenRow{*row}.info()
		if err != nil {
			return nil, err
		}
		about := Subject{ID: row.ID, Name: row.Name, After: audit.Pick(info, "prefix", "scopes", "categoryIds", "accountIds", "hiddenFields", "expiresAt")}
		return &CreatedAPIToken{token, info}, LogEvent(ctx, "api_token_created", userID, "", about)
	})
}

// AssertNoHiddenConflicts names the permissions a credential holds that cannot
// be combined with the groups to hide.
func AssertNoHiddenConflicts(held, categoryIDs, accountIDs, hidden []string) error {
	var messages []string
	for _, c := range scopes.ScopeConflicts(held, scopes.Restrictions{CategoryIDs: categoryIDs, AccountIDs: accountIDs, HiddenFields: hidden}) {
		if !slices.Contains(messages, c.Message) {
			messages = append(messages, c.Message)
		}
	}
	if messages == nil {
		return nil
	}
	return errs.ForField(errs.Invalid, strings.Join(messages, " "), "hiddenFields")
}

func findAPIToken(ctx context.Context, userID, id string) (*apiTokenRow, error) {
	row, err := db.First[model.ApiToken](ctx, "SELECT "+apiTokenColumns+" FROM api_tokens WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, errs.NotFound("Token")
	}
	return &apiTokenRow{*row}, nil
}

// UpdateAPITokenHiddenFields changes what a token must not see. It is refused
// when the token holds a permission that cannot work without it (create a new
// token to change its permissions). Takes effect on the next request.
func UpdateAPITokenHiddenFields(ctx context.Context, userID, id string, hidden []string) error {
	chosen := scopes.NormalizeHidden(hidden)
	return db.Tx(ctx, func(ctx context.Context) error {
		row, err := findAPIToken(ctx, userID, id)
		if err != nil {
			return err
		}
		if row.RevokedAt != nil {
			return errs.New(errs.Invalid, "This token has been revoked.")
		}
		held, categories, accounts, hiddenBefore, err := row.lists()
		if err != nil {
			return err
		}
		if err := AssertNoHiddenConflicts(held, categories, accounts, chosen); err != nil {
			return err
		}
		if _, err := db.Update(ctx, "api_tokens", db.Values{"hidden_fields": scopes.List(chosen).DB()}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return LogEvent(ctx, "api_token_updated", userID, "", Subject{ID: id, Name: row.Name,
			Before: audit.Snapshot{"hiddenFields": hiddenBefore}, After: audit.Snapshot{"hiddenFields": chosen}})
	})
}

// ListAPITokens lists the user's tokens, newest first, revoked and expired ones included.
func ListAPITokens(ctx context.Context, userID string) ([]APITokenInfo, error) {
	rows, err := db.All[model.ApiToken](ctx, "SELECT "+apiTokenColumns+" FROM api_tokens WHERE user_id = ? ORDER BY created_at DESC, id", userID)
	if err != nil {
		return nil, err
	}
	out := make([]APITokenInfo, len(rows))
	for i, row := range rows {
		if out[i], err = (apiTokenRow{row}).info(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RevokeAPIToken is permanent and idempotent; another user's token is "not found".
func RevokeAPIToken(ctx context.Context, userID, id string) error {
	now := clock.Now()
	return db.Tx(ctx, func(ctx context.Context) error {
		row, err := findAPIToken(ctx, userID, id)
		if err != nil || row.RevokedAt != nil {
			return err
		}
		if _, err := db.Update(ctx, "api_tokens", db.Values{"revoked_at": now}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return LogEvent(ctx, "api_token_revoked", userID, "", Subject{ID: id, Name: row.Name, Before: audit.Snapshot{"prefix": row.Prefix}})
	})
}

// VerifyAPIToken looks a presented token up by its hash. Revoked and expired
// tokens are refused. lastUsedAt is refreshed at most once per throttle period.
func VerifyAPIToken(ctx context.Context, presented string) (Verification, error) {
	refuse := func(reason string) (Verification, error) { return Verification{Reason: reason}, nil }
	if !strings.HasPrefix(presented, scopes.TokenPrefix) || len(presented) > maxTokenLength {
		return refuse("invalid")
	}
	found, err := db.First[model.ApiToken](ctx, "SELECT "+apiTokenColumns+" FROM api_tokens WHERE token_hash = ? LIMIT 1", HashToken(presented))
	if err != nil {
		return Verification{}, err
	}
	now := clock.Now()
	switch {
	case found == nil:
		return refuse("invalid")
	case found.RevokedAt != nil:
		return refuse("revoked")
	case found.ExpiresAt != nil && *found.ExpiresAt <= now:
		return refuse("expired")
	}
	row := apiTokenRow{*found}
	held, categories, accounts, hidden, err := row.lists()
	if err != nil {
		return Verification{}, err
	}
	stale := now.Add(-LastUsedThrottleMs)
	if row.LastUsedAt == nil || *row.LastUsedAt <= stale {
		if _, err := db.Update(ctx, "api_tokens", db.Values{"last_used_at": now}, "id = ? AND (last_used_at IS NULL OR last_used_at < ?)", row.ID, stale); err != nil {
			return Verification{}, err
		}
	}
	return Verification{OK: true, Token: CredentialAuth{
		ID: row.ID, UserID: row.UserID, Name: row.Name, Scopes: held, CategoryIDs: categories, AccountIDs: accounts, HiddenFields: hidden,
	}}, nil
}
