package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"math/big"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/crypto/argon2"

	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

// Without 0/o and 1/i/l: a temporary password is read out or typed by hand.
const readableAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func randomReadable(n int) string {
	b := make([]byte, n)
	limit := big.NewInt(int64(len(readableAlphabet)))
	for i := range b {
		// crypto/rand does not fail.
		x, _ := rand.Int(rand.Reader, limit)
		b[i] = readableAlphabet[x.Int64()]
	}
	return string(b)
}

// groups splits a code into blocks of four joined by hyphens.
func groups(s string) string {
	var out []string
	for ; len(s) > 4; s = s[4:] {
		out = append(out, s[:4])
	}
	return strings.Join(append(out, s), "-")
}

func GenerateTemporaryPassword() string { return groups(randomReadable(16)) }

// The parameters of the hashes in existing databases.
const (
	argonMemory  = 64 * 1024
	argonTime    = 2
	argonThreads = 1
	argonLength  = 32
)

// Every hash takes 64 MiB, so only a few run at a time, and the memory is
// handed back once none does.
var (
	hashSlots   = make(chan struct{}, 2)
	hashRunning atomic.Int32
)

func withHashSlot(fn func()) {
	hashRunning.Add(1)
	hashSlots <- struct{}{}
	defer func() {
		<-hashSlots
		if hashRunning.Add(-1) == 0 {
			go debug.FreeOSMemory()
		}
	}()
	fn()
}

// HashPassword makes an argon2id hash in PHC string form.
func HashPassword(password string) (string, error) {
	salt := crypto.RandomBytes(32)
	var key []byte
	withHashSlot(func() {
		key = argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonLength)
	})
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

var errMalformedHash = errors.New("malformed password hash")

func verifyHash(password, hash string) (bool, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[0] != "" {
		return false, errMalformedHash
	}
	var derive func(password, salt []byte, time, memory uint32, threads uint8, length uint32) []byte
	switch parts[1] {
	case "argon2id":
		derive = argon2.IDKey
	case "argon2i":
		derive = argon2.Key
	default:
		return false, errMalformedHash
	}
	var version int
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errMalformedHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil ||
		time < 1 || time > 64 || threads < 1 || memory > 1<<20 {
		return false, errMalformedHash
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(salt) == 0 || len(want) < 4 || len(want) > 128 {
		return false, errMalformedHash
	}
	var got []byte
	withHashSlot(func() { got = derive([]byte(password), salt, time, memory, threads, uint32(len(want))) })
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// VerifyPassword compares a password with a stored hash.
func VerifyPassword(password, hash string) bool {
	ok, err := verifyHash(password, hash)
	if err != nil {
		// A corrupt stored hash must not authenticate; treat it as a mismatch.
		log.Printf("Password verification failed on a malformed hash: %s", errs.Describe(err))
		return false
	}
	return ok
}

var dummyHash = sync.OnceValue(func() string {
	// HashPassword does not fail.
	h, _ := HashPassword(crypto.Token(32))
	return h
})

// WarmDummyHash computes the dummy hash up front, so the first unknown-user
// login is not faster or slower than the others.
func WarmDummyHash() { dummyHash() }

// VerifyAgainstDummy verifies against a throwaway hash, so unknown usernames
// cost the same as known ones.
func VerifyAgainstDummy(password string) { VerifyPassword(password, dummyHash()) }
