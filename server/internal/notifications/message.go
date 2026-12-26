package notifications

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/js"
)

// The message is a single text/plain part, encoded and folded the way mail
// libraries commonly do it, so receivers see the same headers and text.

type mailbox struct{ name, address string }

var (
	angle    = regexp.MustCompile(`^(.*)<([^<>]*)>\s*$`)
	quoted   = regexp.MustCompile(`^"(.*)"$`)
	escaped  = regexp.MustCompile(`\\(.)`)
	wordName = regexp.MustCompile(`^[\w ]*$`)
)

func parseMailbox(s string) mailbox {
	s = js.Trim(s)
	m := angle.FindStringSubmatch(s)
	if m == nil {
		return mailbox{address: s}
	}
	name := js.Trim(m[1])
	if q := quoted.FindStringSubmatch(name); q != nil {
		name = escaped.ReplaceAllString(q[1], "$1")
	}
	return mailbox{name, js.Trim(m[2])}
}

func (m mailbox) header() string {
	if m.name == "" {
		return m.address
	}
	name := m.name
	if !wordName.MatchString(name) {
		if strings.IndexFunc(name, func(r rune) bool { return r < 0x20 || r > 0x7e }) < 0 {
			name = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
		} else {
			name = encodeWord(name, wordEncoding(name))
		}
	}
	return name + " <" + m.address + ">"
}

func control(r rune) bool { return r <= 8 || r == 11 || r == 12 || r >= 14 && r <= 31 }

// wordEncoding prefers Q for mostly Latin text, else B.
func wordEncoding(s string) byte {
	latin, other := 0, 0
	for _, u := range utf16.Encode([]rune(s)) {
		switch {
		case control(rune(u)) || u >= 0x80:
			other++
		case u >= 'A' && u <= 'Z' || u >= 'a' && u <= 'z':
			latin++
		}
	}
	if other < latin {
		return 'Q'
	}
	return 'B'
}

// 52 characters less the frame of an encoded word.
const wordLength = 52 - 12

func encodeWord(s string, encoding byte) string {
	var parts []string
	if encoding == 'Q' {
		var b strings.Builder
		for _, c := range []byte(qpEncode(s)) {
			switch {
			case c == ' ':
				b.WriteByte('_')
			case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!*+-/=", c) >= 0:
				b.WriteByte(c)
			default:
				fmt.Fprintf(&b, "=%02X", c)
			}
		}
		parts = splitEncoded(b.String())
	} else {
		const chunk = wordLength / 4 * 3
		if base64.StdEncoding.EncodedLen(len(s)) <= chunk {
			parts = []string{base64.StdEncoding.EncodeToString([]byte(s))}
		} else {
			part := ""
			for _, r := range s {
				if part != "" && len(part)+len(string(r)) > chunk {
					parts = append(parts, base64.StdEncoding.EncodeToString([]byte(part)))
					part = ""
				}
				part += string(r)
			}
			parts = append(parts, base64.StdEncoding.EncodeToString([]byte(part)))
		}
	}
	prefix := "=?UTF-8?" + string(encoding) + "?"
	return prefix + strings.Join(parts, "?= "+prefix) + "?="
}

var (
	cutEscape    = regexp.MustCompile(`=[0-9A-Fa-f]?$`)
	continuation = regexp.MustCompile(`^=[89AB][0-9A-F]`)
)

// splitEncoded cuts a Q word into pieces without cutting a character in two.
func splitEncoded(s string) []string {
	if len(s) <= wordLength {
		return []string{s}
	}
	var out []string
	for s != "" {
		line := s[:min(wordLength, len(s))]
		if m := cutEscape.FindStringIndex(line); m != nil {
			line = line[:m[0]]
		}
		whole := line
		for line != "" {
			rest := s[len(line):]
			// 0x80 to 0xC1 never start a character.
			if !continuation.MatchString(rest) && !strings.HasPrefix(rest, "=C0") && !strings.HasPrefix(rest, "=C1") {
				break
			}
			line = line[:max(0, len(line)-3)]
		}
		if line == "" {
			line = whole
		}
		out = append(out, line)
		s = s[len(line):]
	}
	return out
}

func headerText(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ").Replace(s)
	if strings.IndexFunc(s, func(r rune) bool { return control(r) || r == 127 || r >= 0x80 || r == '"' }) >= 0 {
		return encodeWord(s, wordEncoding(s))
	}
	return s
}

var (
	lineBreak   = regexp.MustCompile(`^[^\n\r]*(\r?\n|\r)`)
	lastSpace   = regexp.MustCompile(`([ \t]+)[^ \t\r\n]*$`)
	nextWord    = regexp.MustCompile(`^[^ \t\r\n]+([ \t\r\n]*)`)
	softNewline = regexp.MustCompile(`\n[^\r\n]*$`)
	softPoint   = regexp.MustCompile(`[ \t.,!?][^ \t.,!?]*$`)
	partEscape  = regexp.MustCompile(`=[0-9A-Fa-f]{0,2}$`)
	shortEscape = regexp.MustCompile(`=[0-9A-Fa-f]?$`)
	onlyEscapes = regexp.MustCompile(`^(=[0-9A-Fa-f]{2}){1,4}$`)
	finalEscape = regexp.MustCompile(`=[0-9A-Fa-f]{2}$`)
)

// foldHeader breaks a header line at spaces to 76 characters where it can.
func foldHeader(s string) string {
	const width = 76
	var b strings.Builder
	for pos := 0; pos < len(s); {
		line := s[pos:min(pos+width, len(s))]
		if len(line) < width {
			b.WriteString(line)
			break
		}
		if m := lineBreak.FindString(line); m != "" {
			b.WriteString(m)
			pos += len(m)
			continue
		}
		if m := lastSpace.FindString(line); m != "" && len(m) < len(line) {
			line = line[:len(line)-len(m)]
		} else if m := nextWord.FindStringSubmatch(s[pos+len(line):]); m != nil {
			line += m[0][:len(m[0])-len(m[1])]
		}
		b.WriteString(line)
		pos += len(line)
		if pos < len(s) {
			b.WriteString("\r\n")
		}
	}
	return b.String()
}

// qpEncode is quoted-printable before wrapping: line breaks stay, white space
// that ends a line or the text is encoded.
func qpEncode(s string) string {
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		literal := c == '\t' || c == '\n' || c == '\r' || c >= 0x20 && c <= 0x7e && c != '='
		if (c == ' ' || c == '\t') && (i+1 == len(s) || s[i+1] == '\n' || s[i+1] == '\r') {
			literal = false
		}
		if literal {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "=%02X", c)
		}
	}
	return b.String()
}

// qpWrap adds the soft line breaks, preferring spaces and punctuation and never
// cutting the bytes of a character apart.
func qpWrap(s string) string {
	const width, margin = 76, 76 / 3
	if len(s) <= width {
		return s
	}
	var b strings.Builder
	for pos := 0; pos < len(s); {
		line := s[pos:min(pos+width, len(s))]
		if i := strings.Index(line, "\r\n"); i >= 0 {
			line = line[:i+2]
			b.WriteString(line)
			pos += len(line)
			continue
		}
		if strings.HasSuffix(line, "\n") {
			b.WriteString(line)
			pos += len(line)
			continue
		}
		tail := line[max(0, len(line)-margin):]
		if m := softNewline.FindString(tail); m != "" {
			line = line[:len(line)-(len(m)-1)]
			b.WriteString(line)
			pos += len(line)
			continue
		}
		if m := softPoint.FindString(tail); len(line) > width-margin && m != "" {
			line = line[:len(line)-(len(m)-1)]
		} else if partEscape.MatchString(line) {
			if m := shortEscape.FindString(line); m != "" {
				line = line[:len(line)-len(m)]
			}
			for len(line) > 3 && len(line) < len(s)-pos && !onlyEscapes.MatchString(line) {
				m := finalEscape.FindString(line)
				if m == "" {
					break
				}
				code, err := hex.DecodeString(m[1:])
				if err != nil || code[0] < 128 {
					break
				}
				line = line[:len(line)-3]
				if code[0] >= 0xc0 {
					break
				}
			}
		}
		if line == "" {
			line = s[pos:min(pos+width, len(s))]
		}
		if pos+len(line) < len(s) && !strings.HasSuffix(line, "\n") {
			if len(line) == width && finalEscape.MatchString(line) {
				line = line[:len(line)-3]
			} else if len(line) == width {
				line = line[:len(line)-1]
			}
			pos += len(line)
			line += "=\r\n"
		} else {
			pos += len(line)
		}
		b.WriteString(line)
	}
	return b.String()
}

// quotedPrintable wraps the text, and then once more its last line together
// with the white space that ended the text.
func quotedPrintable(text string) string {
	head := strings.TrimRight(text, " \t")
	out := qpWrap(qpEncode(head))
	if head == text {
		return out
	}
	last := strings.LastIndexByte(out, '\n') + 1
	return out[:last] + qpWrap(out[last:]+qpEncode(text[len(head):]))
}

// transfer picks the encoding of the body and applies it.
func transfer(text string) (string, string) {
	plain := strings.IndexFunc(text, func(r rune) bool { return control(r) || r >= 0x80 }) < 0
	long := false
	for _, l := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		long = long || len(l) > 76
	}
	switch {
	case plain && !long:
		return "7bit", text
	case wordEncoding(text) == 'Q':
		return "quoted-printable", quotedPrintable(text)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	var lines []string
	for len(encoded) > 76 {
		lines, encoded = append(lines, encoded[:76]), encoded[76:]
	}
	return "base64", strings.Join(append(lines, encoded), "\r\n")
}

// messageToken is the random left part of a Message-ID.
func messageToken() string {
	h := hex.EncodeToString(crypto.RandomBytes(16))
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func compose(from, to string, m Message, at time.Time, token string) string {
	sender, recipient := parseMailbox(from), parseMailbox(to)
	domain := sender.address[strings.LastIndexByte(sender.address, '@')+1:]
	if domain == "" {
		domain = "localhost"
	}
	encoding, body := transfer(m.Body)
	headers := []string{"From: " + sender.header(), "To: " + recipient.header()}
	if m.Title != "" {
		headers = append(headers, "Subject: "+headerText(m.Title))
	}
	headers = append(headers, "Message-ID: <"+token+"@"+domain+">")
	if body != "" {
		headers = append(headers, "Content-Transfer-Encoding: "+encoding)
	}
	headers = append(headers, "Date: "+at.UTC().Format("Mon, 02 Jan 2006 15:04:05 +0000"), "MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8")
	for i := range headers {
		headers[i] = foldHeader(headers[i])
	}
	out := strings.Join(headers, "\r\n") + "\r\n\r\n" + body
	if !strings.HasSuffix(out, "\n") {
		out += "\r\n"
	}
	return out
}
