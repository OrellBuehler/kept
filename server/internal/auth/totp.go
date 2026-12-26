package auth

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	TotpPeriodS = 30
	TotpDigits  = 6
	// TotpWindow is the accepted clock drift: one step before and after the current one.
	TotpWindow = 1
)

const base32Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

func Base32Encode(data []byte) string {
	bits, value := 0, 0
	var out strings.Builder
	for _, b := range data {
		value = value<<8 | int(b)
		for bits += 8; bits >= 5; bits -= 5 {
			out.WriteByte(base32Alphabet[(value>>(bits-5))&31])
		}
		value &= 1<<bits - 1
	}
	if bits > 0 {
		out.WriteByte(base32Alphabet[(value<<(5-bits))&31])
	}
	return out.String()
}

func Base32Decode(input string) ([]byte, error) {
	clean := js.Upper(strings.Map(func(r rune) rune {
		if js.IsSpace(r) || r == '=' || r == '-' {
			return -1
		}
		return r
	}, input))
	out := []byte{}
	bits, value := 0, 0
	for _, c := range clean {
		i := strings.IndexRune(base32Alphabet, c)
		if i < 0 {
			return nil, errors.New("Invalid base32 input")
		}
		value = value<<5 | i
		if bits += 5; bits >= 8 {
			out = append(out, byte(value>>(bits-8)))
			bits -= 8
			value &= 1<<bits - 1
		}
	}
	return out, nil
}

func GenerateTotpSecret() string { return Base32Encode(crypto.RandomBytes(20)) }

func TotpStep(nowMs int64) int64 { return nowMs / 1000 / TotpPeriodS }

// hotp is RFC 4226 with HMAC-SHA1.
func hotp(secret []byte, counter int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter))
	h := hmac.New(sha1.New, secret)
	h.Write(msg[:])
	mac := h.Sum(nil)
	at := mac[len(mac)-1] & 0x0f
	n := binary.BigEndian.Uint32(mac[at:at+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", TotpDigits, n%1_000_000)
}

func TotpCode(secretBase32 string, nowMs int64) (string, error) {
	secret, err := Base32Decode(secretBase32)
	if err != nil {
		return "", err
	}
	return hotp(secret, TotpStep(nowMs)), nil
}

var sixDigits = regexp.MustCompile(`^\d{6}$`)

// VerifyTotp returns the matched time step, or nil. Only steps after afterStep
// match, so a code that was already accepted is never accepted again.
func VerifyTotp(secretBase32, code string, nowMs, afterStep int64) (*int64, error) {
	if !sixDigits.MatchString(code) {
		return nil, nil
	}
	secret, err := Base32Decode(secretBase32)
	if err != nil {
		return nil, err
	}
	current := TotpStep(nowMs)
	var matched *int64
	for step := current - TotpWindow; step <= current+TotpWindow; step++ {
		if subtle.ConstantTimeCompare([]byte(hotp(secret, step)), []byte(code)) == 1 && step > afterStep {
			matched = &step
		}
	}
	return matched, nil
}

// OtpauthURI is the address an authenticator app enrolls with.
func OtpauthURI(secretBase32, account string) string {
	const issuer = "Kept"
	return "otpauth://totp/" + js.EncodeURIComponent(issuer) + ":" + js.EncodeURIComponent(account) +
		"?secret=" + url.QueryEscape(secretBase32) + "&issuer=" + issuer +
		fmt.Sprintf("&algorithm=SHA1&digits=%d&period=%d", TotpDigits, TotpPeriodS)
}
