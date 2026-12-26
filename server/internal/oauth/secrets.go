package oauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"regexp"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/crypto"
)

// Prefixes tell the gate which kind of credential a bearer string is without a
// lookup. None of them starts with `kept_`, the prefix of an API token, so the
// two can never be mistaken for each other.
const (
	AccessTokenPrefix       = "keptat_"
	RefreshTokenPrefix      = "keptrt_"
	AuthorizationCodePrefix = "keptac_"
)

// MaxSecretLength: a secret is its prefix plus 43 base64url characters;
// anything much longer is not worth hashing.
const MaxSecretLength = 128

func NewAccessToken() string       { return AccessTokenPrefix + crypto.Token(32) }
func NewRefreshToken() string      { return RefreshTokenPrefix + crypto.Token(32) }
func NewAuthorizationCode() string { return AuthorizationCodePrefix + crypto.Token(32) }

// HashSecret is all that is stored: secrets are looked up by their SHA-256.
func HashSecret(secret string) string { return auth.HashToken(secret) }

func IsAccessToken(value string) bool { return strings.HasPrefix(value, AccessTokenPrefix) }

var (
	// The shape of a PKCE code verifier (RFC 7636 section 4.1).
	codeVerifier = regexp.MustCompile(`^[A-Za-z0-9\-._~]{43,128}$`)
	// An S256 challenge is the base64url of a SHA-256: 43 characters.
	codeChallenge = regexp.MustCompile(`^[A-Za-z0-9\-_]{43}$`)
)

// VerifyPKCE: whether verifier hashes to the stored S256 challenge, compared in
// constant time.
func VerifyPKCE(verifier, challenge string) bool {
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}
