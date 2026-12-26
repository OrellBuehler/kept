// Package crypto encrypts the secrets kept in the database (integration
// tokens, channel settings) with KEPT_SECRET_KEY.
package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
)

const (
	version  = "v1"
	ivBytes  = 12
	tagBytes = 16
	keyBytes = 32
)

const help = "KEPT_SECRET_KEY must be 32 random bytes encoded as base64. Generate one with: openssl rand -base64 32"

// A publicly known key, only with KEPT_ALLOW_INSECURE_KEY=true. Never valid for real data.
var insecureKey = bytes.Repeat([]byte("kept-insecure-dev-key"), 2)[:keyBytes]

var warn sync.Once
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)

func key() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("KEPT_SECRET_KEY"))
	if raw == "" {
		if os.Getenv("KEPT_ALLOW_INSECURE_KEY") != "true" {
			return nil, errors.New("KEPT_SECRET_KEY is not set. " + help + ". For throwaway local use only, KEPT_ALLOW_INSECURE_KEY=true opts into a publicly known key.")
		}
		warn.Do(func() {
			log.Print("KEPT_SECRET_KEY is not set: using an INSECURE development key. Never do this with real data.")
		})
		return insecureKey, nil
	}
	k, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(raw, "="))
	if !keyPattern.MatchString(raw) || err != nil || len(k) != keyBytes {
		return nil, errors.New("KEPT_SECRET_KEY is invalid. " + help)
	}
	return k, nil
}

// CheckKey reports a missing or malformed KEPT_SECRET_KEY at startup.
func CheckKey() error { _, err := key(); return err }

// Unreadable: a stored secret was encrypted with another KEPT_SECRET_KEY, is
// damaged or has an unknown format. Callers show "needs re-entry" instead of failing.
type Unreadable struct{ message string }

func (e *Unreadable) Error() string { return e.message }

// IsUnreadable reports an Unreadable in err's chain.
func IsUnreadable(err error) bool { var u *Unreadable; return errors.As(err, &u) }

func aead() (cipher.AEAD, error) {
	k, err := key()
	if err != nil {
		return nil, err
	}
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func Encrypt(plaintext string) (string, error) {
	c, err := aead()
	if err != nil {
		return "", err
	}
	iv := RandomBytes(ivBytes)
	body := c.Seal(nil, iv, []byte(plaintext), []byte(version))
	return version + "." + base64.RawURLEncoding.EncodeToString(iv) + "." + base64.RawURLEncoding.EncodeToString(body), nil
}

func Decrypt(payload string) (string, error) {
	malformed := &Unreadable{"Cannot decrypt secret: unsupported or malformed format"}
	parts := strings.Split(payload, ".")
	if len(parts) != 3 || parts[0] != version {
		return "", malformed
	}
	iv, err1 := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	body, err2 := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[2], "="))
	if err1 != nil || err2 != nil || len(iv) != ivBytes || len(body) < tagBytes {
		return "", malformed
	}
	c, err := aead()
	if err != nil {
		return "", err
	}
	plain, err := c.Open(nil, iv, body, []byte(version))
	if err != nil {
		return "", &Unreadable{"Cannot decrypt secret: data was tampered with or KEPT_SECRET_KEY is wrong"}
	}
	return string(plain), nil
}

func RandomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

// Token is n random bytes as base64url without padding.
func Token(n int) string { return base64.RawURLEncoding.EncodeToString(RandomBytes(n)) }

// SHA256 is the hex digest of a text.
func SHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
