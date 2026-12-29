package oauth

import (
	"context"
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/scopes"
)

// The token endpoint (RFC 6749 section 3.2, OAuth 2.1): the authorization code
// and refresh token grants of public clients. Every outcome that must persist
// (a burned code, a revoked connection) is written inside the transaction and
// returned as a value; the error is raised after the commit.

type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// CodeExchange is a request of the authorization_code grant.
type CodeExchange struct {
	Code         string  `json:"code"`
	RedirectURI  string  `json:"redirect_uri"`
	CodeVerifier string  `json:"code_verifier"`
	ClientID     string  `json:"client_id"`
	Resource     *string `json:"resource"`
}

// Refresh is a request of the refresh_token grant.
type Refresh struct {
	RefreshToken string  `json:"refresh_token"`
	ClientID     string  `json:"client_id"`
	Scope        *string `json:"scope"`
	Resource     *string `json:"resource"`
}

type outcome struct {
	value   *TokenResponse
	refusal *Error
}

func refuse(code, description string) (outcome, error) {
	return outcome{refusal: oauthError(code, description)}, nil
}

func invalidGrant(what string) (outcome, error) { return refuse("invalid_grant", what) }

func wrongResource() (outcome, error) {
	return refuse("invalid_target", "The resource is not this server's MCP endpoint.")
}

const txLock = "oauth-grants"

func grantTransaction(ctx context.Context, fn func(ctx context.Context) (outcome, error)) (*TokenResponse, error) {
	result, err := db.TxValue(ctx, txLock, fn)
	if err != nil {
		return nil, err
	}
	if result.refusal != nil {
		return nil, result.refusal
	}
	return result.value, nil
}

// issueTokens issues the access and refresh token of a connection; neither
// outlives the connection.
func issueTokens(ctx context.Context, connectionID string, held []string, expiresAt *db.Instant) (outcome, error) {
	now := clock.Now()
	limit := db.Instant(math.MaxInt64)
	if expiresAt != nil {
		limit = *expiresAt
	}
	accessExpires := min(now.Add(AccessTokenTTLMs), limit)
	refreshExpires := min(now.Add(RefreshTokenTTLMs), limit)
	access, refresh := NewAccessToken(), NewRefreshToken()
	err := db.InsertAll(ctx, "oauth_tokens", []db.Values{
		{"connection_id": connectionID, "kind": "access", "token_hash": HashSecret(access), "expires_at": accessExpires},
		{"connection_id": connectionID, "kind": "refresh", "token_hash": HashSecret(refresh), "expires_at": refreshExpires},
	}, "")
	return outcome{value: &TokenResponse{
		AccessToken: access, TokenType: "Bearer", ExpiresIn: max(1, int64(accessExpires-now)/1000),
		RefreshToken: refresh, Scope: strings.Join(held, " "),
	}}, err
}

func knownClient(ctx context.Context, id string) (*Client, error) {
	client, err := GetClient(ctx, id)
	if err == nil && client == nil {
		err = &Error{Code: "invalid_client", Description: "Unknown client.", Status: 401}
	}
	return client, err
}

// ExchangeAuthorizationCode redeems an authorization code for the tokens of a
// new connection.
func ExchangeAuthorizationCode(ctx context.Context, in CodeExchange, requestURL *url.URL) (*TokenResponse, error) {
	if !codeVerifier.MatchString(in.CodeVerifier) {
		return nil, oauthError("invalid_request", "The code_verifier must be 43 to 128 characters of A-Z a-z 0-9 - . _ ~.")
	}
	client, err := knownClient(ctx, in.ClientID)
	if err != nil {
		return nil, err
	}
	const gone = "The authorization code is invalid or expired."
	if !strings.HasPrefix(in.Code, AuthorizationCodePrefix) {
		return nil, oauthError("invalid_grant", gone)
	}
	codeHash := HashSecret(in.Code)
	return grantTransaction(ctx, func(ctx context.Context) (outcome, error) {
		now := clock.Now()
		row, err := db.First[model.OauthAuthorization](ctx, "SELECT "+authorizationColumns+" FROM oauth_authorizations WHERE code_hash = ?", codeHash)
		if err != nil {
			return outcome{}, err
		}
		if row == nil {
			return invalidGrant(gone)
		}
		if row.UsedAt != nil {
			// A code is redeemed once. A second use means it leaked: what the
			// first use issued is revoked.
			if row.ConnectionID != nil {
				if _, err := revokeConnection(ctx, *row.ConnectionID, "reused"); err != nil {
					return outcome{}, err
				}
			}
			return invalidGrant(gone)
		}
		claim := func() (bool, error) {
			claimed, err := db.UpdateRows[string](ctx, "oauth_authorizations", db.Values{"used_at": now}, "id = ? AND used_at IS NULL", row.ID)
			return len(claimed) > 0, err
		}
		burn := func(refusal outcome) (outcome, error) {
			_, err := claim()
			return refusal, err
		}
		// Any mismatch burns the code: whoever holds it is not the client it was
		// issued to, or is guessing.
		if row.ExpiresAt <= now || row.ClientID != client.ID || row.RedirectUri != in.RedirectURI ||
			!VerifyPKCE(in.CodeVerifier, row.CodeChallenge) || row.Scopes == nil {
			refusal, _ := invalidGrant(gone)
			return burn(refusal)
		}
		if row.Resource != MCPResourceOf(requestURL) || in.Resource != nil && !IsMCPResource(*in.Resource, requestURL) {
			refusal, _ := wrongResource()
			return burn(refusal)
		}
		if row.ConnectionExpiresAt != nil && *row.ConnectionExpiresAt <= now {
			refusal, _ := invalidGrant("The connection's expiry has passed.")
			return burn(refusal)
		}
		claimed, err := claim()
		if err != nil {
			return outcome{}, err
		}
		if !claimed {
			// Redeemed concurrently: the winner's connection is revoked.
			winner, err := db.First[*string](ctx, "SELECT connection_id FROM oauth_authorizations WHERE id = ?", row.ID)
			if err != nil {
				return outcome{}, err
			}
			if winner != nil && *winner != nil {
				if _, err := revokeConnection(ctx, **winner, "reused"); err != nil {
					return outcome{}, err
				}
			}
			return invalidGrant(gone)
		}
		active, err := CountActiveConnections(ctx, row.UserID)
		if err != nil {
			return outcome{}, err
		}
		if active >= MaxActiveConnections {
			return invalidGrant("The owner has too many connected apps. Revoke one first.")
		}
		var held []string
		if err := row.Scopes.Into(&held); err != nil {
			return outcome{}, err
		}
		connectionID, err := db.Insert(ctx, "mcp_connections", db.Values{
			"user_id": row.UserID, "client_id": client.ID, "name": client.Name, "scopes": row.Scopes, "category_ids": row.CategoryIds,
			"account_ids": row.AccountIds, "hidden_fields": row.HiddenFields, "resource": row.Resource, "expires_at": row.ConnectionExpiresAt,
		})
		if err != nil {
			return outcome{}, err
		}
		if _, err := db.Update(ctx, "oauth_authorizations", db.Values{"connection_id": connectionID}, "id = ?", row.ID); err != nil {
			return outcome{}, err
		}
		granted, err := credentialOf(model.McpConnection{Scopes: row.Scopes, CategoryIds: row.CategoryIds, AccountIds: row.AccountIds, HiddenFields: row.HiddenFields})
		if err != nil {
			return outcome{}, err
		}
		about := auth.Subject{ID: connectionID, Name: client.Name, After: audit.Pick(granted, "scopes", "categoryIds", "accountIds", "hiddenFields")}
		about.After["expiresAt"] = auth.Millis(row.ConnectionExpiresAt)
		if err := auth.LogEvent(asConnection(ctx, row.UserID, connectionID, client.Name), "mcp_connection_granted", row.UserID, "", about); err != nil {
			return outcome{}, err
		}
		return issueTokens(ctx, connectionID, held, row.ConnectionExpiresAt)
	})
}

// RefreshTokens rotates a refresh token.
func RefreshTokens(ctx context.Context, in Refresh, requestURL *url.URL) (*TokenResponse, error) {
	client, err := knownClient(ctx, in.ClientID)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(in.RefreshToken, RefreshTokenPrefix) {
		return nil, oauthError("invalid_grant", "The refresh token is invalid.")
	}
	tokenHash := HashSecret(in.RefreshToken)
	return grantTransaction(ctx, func(ctx context.Context) (outcome, error) {
		now := clock.Now()
		row, err := db.First[struct {
			model.McpConnection
			TokenID        string      `db:"token_id"`
			UsedAt         *db.Instant `db:"used_at"`
			TokenExpiresAt db.Instant  `db:"token_expires_at"`
		}](ctx, "SELECT "+connectionColumns+`, t.id AS token_id, t.used_at, t.expires_at AS token_expires_at FROM oauth_tokens t
			JOIN mcp_connections m ON m.id = t.connection_id WHERE t.token_hash = ? AND t.kind = 'refresh'`, tokenHash)
		if err != nil {
			return outcome{}, err
		}
		const bad = "The refresh token is invalid or expired."
		if row == nil || row.RevokedAt != nil {
			return invalidGrant(bad)
		}
		end := func() (outcome, error) {
			if _, err := revokeConnection(ctx, row.ID, "reused"); err != nil {
				return outcome{}, err
			}
			return invalidGrant(bad)
		}
		if row.UsedAt != nil {
			// A rotated token comes back: either the client or a thief holds a
			// copy, and which one cannot be told. The connection ends.
			return end()
		}
		if row.TokenExpiresAt <= now || row.ExpiresAt != nil && *row.ExpiresAt <= now {
			return invalidGrant(bad)
		}
		if row.ClientID != client.ID {
			return invalidGrant(bad)
		}
		if row.Resource != MCPResourceOf(requestURL) || in.Resource != nil && !IsMCPResource(*in.Resource, requestURL) {
			return wrongResource()
		}
		var held []string
		if err := row.Scopes.Into(&held); err != nil {
			return outcome{}, err
		}
		if in.Scope != nil {
			// A refresh never widens the grant; the token's power is the
			// connection's, so a narrower request is not honoured either.
			if slices.ContainsFunc(strings.FieldsFunc(*in.Scope, js.IsSpace), func(s string) bool {
				return slices.Contains(scopes.All, s) && !slices.Contains(held, s)
			}) {
				return refuse("invalid_scope", "The scope is wider than what the owner granted.")
			}
		}
		claimed, err := db.UpdateRows[string](ctx, "oauth_tokens", db.Values{"used_at": now}, "id = ? AND used_at IS NULL", row.TokenID)
		if err != nil {
			return outcome{}, err
		}
		if len(claimed) == 0 {
			return end()
		}
		return issueTokens(ctx, row.ID, held, row.ExpiresAt)
	})
}

// Revocation is a request to the revocation endpoint.
type Revocation struct {
	Token    string `json:"token"`
	ClientID string `json:"client_id"`
}

// RevokeToken (RFC 7009): the token (access or refresh) ends its connection, so
// nothing the connection issued keeps working. An unknown or foreign token is
// not an error and not an oracle: the answer is the same.
func RevokeToken(ctx context.Context, in Revocation) error {
	if !strings.HasPrefix(in.Token, AccessTokenPrefix) && !strings.HasPrefix(in.Token, RefreshTokenPrefix) {
		return nil
	}
	tokenHash := HashSecret(in.Token)
	return db.TxLock(ctx, txLock, func(ctx context.Context) error {
		row, err := db.First[struct {
			ConnectionID string `db:"id"`
			ClientID     string `db:"client_id"`
		}](ctx, "SELECT m.id, m.client_id FROM oauth_tokens t JOIN mcp_connections m ON m.id = t.connection_id WHERE t.token_hash = ?", tokenHash)
		if row == nil || err != nil || row.ClientID != in.ClientID {
			return err
		}
		_, err = revokeConnection(ctx, row.ConnectionID, "client")
		return err
	})
}
