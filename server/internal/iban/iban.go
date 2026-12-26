// Package iban validates and formats IBANs.
package iban

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
)

var lengths = map[string]int{
	"AD": 24, "AT": 20, "BE": 16, "BG": 22, "CH": 21, "CY": 28, "CZ": 24, "DE": 22, "DK": 18,
	"EE": 20, "ES": 24, "FI": 18, "FR": 27, "GB": 22, "GR": 27, "HR": 21, "HU": 28, "IE": 22,
	"IS": 26, "IT": 27, "LI": 21, "LT": 20, "LU": 20, "LV": 21, "MC": 27, "MT": 31, "NL": 18,
	"NO": 15, "PL": 28, "PT": 25, "RO": 24, "SE": 24, "SI": 19, "SK": 24, "SM": 27, "VA": 22,
}

var shape = regexp.MustCompile(`^[A-Z]{2}\d{2}[A-Z0-9]{11,30}$`)
var swiss = regexp.MustCompile(`^(CH|LI)\d{19}$`)

func Normalize(input string) string { return js.Upper(js.StripSpace(input)) }

// Mod97 is the remainder of an ISO 7064 check over A-Z and 0-9.
func Mod97(s string) int {
	r := 0
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' {
			r = (r*100 + int(c-'A') + 10) % 97
		} else {
			r = (r*10 + int(c-'0')) % 97
		}
	}
	return r
}

// Valid is the ISO 13616 mod-97 check; known countries also get a length check.
func Valid(input string) bool {
	v := Normalize(input)
	if !shape.MatchString(v) {
		return false
	}
	if n, ok := lengths[v[:2]]; ok && n != len(v) {
		return false
	}
	return Mod97(v[4:]+v[:4]) == 1
}

// Fours groups text in blocks of four.
func Fours(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n > 0 && n%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func Format(input string) string { return Fours(Normalize(input)) }

// Mask keeps country, check digits and the last four characters visible.
func Mask(input string) string {
	r := []rune(Normalize(input))
	if len(r) < 12 {
		return Fours(strings.Repeat("•", len(r)))
	}
	return Fours(string(r[:4]) + strings.Repeat("•", len(r)-8) + string(r[len(r)-4:]))
}

// IsQR: QR-IBANs are CH/LI IBANs whose institution id is 30000-31999.
func IsQR(input string) bool {
	v := Normalize(input)
	if !swiss.MatchString(v) {
		return false
	}
	iid, _ := strconv.Atoi(v[4:9])
	return iid >= 30000 && iid <= 31999
}
