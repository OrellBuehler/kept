// Package reference validates and formats payment references (QRR and SCOR).
package reference

import (
	"regexp"

	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	QRR  = "QRR"
	SCOR = "SCOR"
)

var mod10 = [10]int{0, 9, 4, 6, 8, 2, 7, 1, 3, 5}
var qrr = regexp.MustCompile(`^\d{27}$`)
var scor = regexp.MustCompile(`^RF\d{2}[A-Z0-9]{1,21}$`)
var scorLike = regexp.MustCompile(`^RF[0-9A-Z]{2,}$`)

// Normalize strips whitespace and upper-cases: the form references are compared in.
func Normalize(input string) string { return js.Upper(js.StripSpace(input)) }

// CheckDigit is the recursive mod-10 digit of a run of digits.
func CheckDigit(digits string) int {
	carry := 0
	for i := 0; i < len(digits); i++ {
		carry = mod10[(carry+int(digits[i]-'0'))%10]
	}
	return (10 - carry) % 10
}

func ValidQRR(input string) bool {
	r := Normalize(input)
	return qrr.MatchString(r) && CheckDigit(r[:26]) == int(r[26]-'0')
}

func ValidSCOR(input string) bool {
	r := Normalize(input)
	return scor.MatchString(r) && iban.Mod97(r[4:]+r[:4]) == 1
}

type Detected struct {
	Reference     string  `json:"reference"`
	ReferenceType *string `json:"referenceType"`
}

// Detect classifies a reference. A valid one is returned without whitespace,
// anything else trimmed and with a nil type.
func Detect(value string) Detected {
	trimmed := js.Trim(value)
	kind := ""
	switch {
	case ValidQRR(trimmed):
		kind = QRR
	case ValidSCOR(trimmed):
		kind = SCOR
	default:
		return Detected{Reference: trimmed}
	}
	return Detected{Normalize(trimmed), &kind}
}

// Format groups a reference for reading: QRR as 2+5x5 digits, SCOR in fours.
func Format(input string) string {
	r := Normalize(input)
	if qrr.MatchString(r) {
		out := r[:2]
		for i := 2; i < 27; i += 5 {
			out += " " + r[i:i+5]
		}
		return out
	}
	if scorLike.MatchString(r) {
		return iban.Fours(r)
	}
	return js.Trim(input)
}
