// Package js has the few string and number operations whose JavaScript results
// differ from Go's, for data that both servers have written or will compare.
package js

import (
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// Len is a string's length in UTF-16 units, as JavaScript counts it.
func Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}

// Slice is s.slice(from, to) in UTF-16 units; negative positions count from the end.
func Slice(s string, from, to int) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	clamp := func(i, n int) int {
		if i < 0 {
			i += n
		}
		return min(max(i, 0), n)
	}
	if ascii {
		a, b := clamp(from, len(s)), clamp(to, len(s))
		if a >= b {
			return ""
		}
		return s[a:b]
	}
	u := utf16.Encode([]rune(s))
	a, b := clamp(from, len(u)), clamp(to, len(u))
	if a >= b {
		return ""
	}
	return string(utf16.Decode(u[a:b]))
}

// Head is s.slice(0, n).
func Head(s string, n int) string { return Slice(s, 0, n) }

// IsSpace is JavaScript's \s and what trim() removes.
func IsSpace(r rune) bool {
	return r == '\ufeff' || (r != '\u0085' && unicode.IsSpace(r))
}

func Trim(s string) string { return strings.TrimFunc(s, IsSpace) }

// StripSpace is s.replace(/\s+/g, "").
func StripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// CollapseSpace is s.replace(/\s+/g, " ").
func CollapseSpace(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		if IsSpace(r) {
			if !in {
				b.WriteByte(' ')
			}
			in = true
			continue
		}
		in = false
		b.WriteRune(r)
	}
	return b.String()
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func Upper(s string) string {
	if isASCII(s) {
		return strings.ToUpper(s)
	}
	return cases.Upper(language.Und).String(s)
}

func Lower(s string) string {
	if isASCII(s) {
		return strings.ToLower(s)
	}
	return cases.Lower(language.Und).String(s)
}

var collators = sync.Pool{New: func() any { return collate.New(language.English) }}

// plain strings order by code point under collation as well.
func plain(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && c != '-' {
			return false
		}
	}
	return true
}

// Compare is a.localeCompare(b).
func Compare(a, b string) int {
	if a == b {
		return 0
	}
	if plain(a) && plain(b) {
		return strings.Compare(a, b)
	}
	c := collators.Get().(*collate.Collator)
	defer collators.Put(c)
	return c.CompareString(a, b)
}

// CompareNumeric is a.localeCompare(b, "en", { numeric: true }).
func CompareNumeric(a, b string) int {
	return collate.New(language.English, collate.Numeric).CompareString(a, b)
}

// Round is Math.round: halves go up.
func Round(v float64) float64 { return math.Floor(v + 0.5) }

// Num is String(v) of a number.
func Num(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "Infinity"
	case math.IsInf(v, -1):
		return "-Infinity"
	}
	return jsonx.Number(v)
}

// EncodeURIComponent escapes as JavaScript does.
func EncodeURIComponent(s string) string { return escape(s, "-_.!~*'()") }

// EncodeURI escapes as JavaScript's encodeURI does.
func EncodeURI(s string) string { return escape(s, "-_.!~*'();/?:@&=+$,#") }

func escape(s, keep string) string {
	const digits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(keep, c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(digits[c>>4])
			b.WriteByte(digits[c&15])
		}
	}
	return b.String()
}
