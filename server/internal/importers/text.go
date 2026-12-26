package importers

import (
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// DecodeUTF8 reads bytes as UTF-8 the way a browser does: invalid sequences
// become U+FFFD and a leading byte order mark is dropped.
func DecodeUTF8(b []byte) string {
	return strings.TrimPrefix(replaceUTF8(b), "\ufeff")
}

func replaceUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var out strings.Builder
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || n > 1 {
			out.Write(b[i : i+n])
			i += n
			continue
		}
		// One replacement for the longest start of a sequence that could still have been valid.
		need, lo, hi := 0, byte(0x80), byte(0xbf)
		switch c := b[i]; {
		case c >= 0xc2 && c <= 0xdf:
			need = 1
		case c >= 0xe0 && c <= 0xef:
			need = 2
			if c == 0xe0 {
				lo = 0xa0
			} else if c == 0xed {
				hi = 0x9f
			}
		case c >= 0xf0 && c <= 0xf4:
			need = 3
			if c == 0xf0 {
				lo = 0x90
			} else if c == 0xf4 {
				hi = 0x8f
			}
		}
		n = 1
		for n <= need && i+n < len(b) && b[i+n] >= lo && b[i+n] <= hi {
			n++
			lo, hi = 0x80, 0xbf
		}
		out.WriteRune(utf8.RuneError)
		i += n
	}
	return out.String()
}

func decodeUTF16(b []byte, bigEndian bool) string {
	units := make([]uint16, len(b)/2)
	for i := range units {
		if bigEndian {
			units[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
		} else {
			units[i] = uint16(b[2*i+1])<<8 | uint16(b[2*i])
		}
	}
	s := string(utf16.Decode(units))
	// A stray last byte is an error of the little-endian decoder; swapping the bytes drops it.
	if !bigEndian && len(b)%2 == 1 {
		s += "\ufffd"
	}
	return s
}

// The bytes windows-1252 leaves open decode to the control characters of the
// same number, not to U+FFFD.
func decodeWindows1252(b []byte) string {
	var out strings.Builder
	out.Grow(len(b))
	for _, c := range b {
		switch c {
		case 0x81, 0x8d, 0x8f, 0x90, 0x9d:
			out.WriteRune(rune(c))
		default:
			out.WriteRune(charmap.Windows1252.DecodeByte(c))
		}
	}
	return out.String()
}

// guessUTF16 finds UTF-16 without BOM: mostly-ASCII text has a NUL in every
// second byte, which never occurs in UTF-8 or single-byte text.
func guessUTF16(b []byte) string {
	n := min(len(b), 4000) &^ 1
	if n < 4 {
		return ""
	}
	even, odd := 0, 0
	for i := 0; i < n; i += 2 {
		if b[i] == 0 {
			even++
		}
		if b[i+1] == 0 {
			odd++
		}
	}
	limit := float64(n/2) * 0.3
	if float64(odd) > limit && even == 0 {
		return "le"
	}
	if float64(even) > limit && odd == 0 {
		return "be"
	}
	return ""
}

// DecodeText decodes file bytes and strips a leading byte order mark. "auto"
// (the default) honours a BOM (UTF-8, UTF-16 LE/BE), otherwise takes valid
// UTF-8 as is and reads anything else as windows-1252. "iso-8859-1" is true
// Latin-1: bytes 0x80-0x9F stay control characters.
func DecodeText(b []byte, encoding ...string) (string, error) {
	enc := ""
	if len(encoding) > 0 {
		enc = encoding[0]
	}
	var text string
	switch enc {
	case "", "auto":
		switch {
		case len(b) >= 2 && b[0] == 0xff && b[1] == 0xfe:
			text = decodeUTF16(b, false)
		case len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff:
			text = decodeUTF16(b, true)
		default:
			switch guessUTF16(b) {
			case "le":
				text = decodeUTF16(b, false)
			case "be":
				text = decodeUTF16(b, true)
			default:
				if utf8.Valid(b) {
					text = string(b)
				} else {
					text = decodeWindows1252(b)
				}
			}
		}
	case "utf-8":
		if !utf8.Valid(b) {
			return "", &FormatError{Message: "File is not valid UTF-8; set the encoding to windows-1252 or iso-8859-1"}
		}
		text = string(b)
	case "utf-16le":
		text = decodeUTF16(b, false)
	case "windows-1252":
		text = decodeWindows1252(b)
	default:
		var out strings.Builder
		out.Grow(len(b))
		for _, c := range b {
			out.WriteRune(rune(c))
		}
		text = out.String()
	}
	return strings.TrimPrefix(text, "\ufeff"), nil
}

// ParseCsvText is an RFC 4180 parser. Quotes are special only at the start of a
// field, `""` inside a quoted field is a literal quote, quoted fields may
// contain delimiters and line breaks. Records end at CRLF, LF or CR. A trailing
// line break does not produce an extra record; blank lines yield [""].
func ParseCsvText(text, delimiter string, maxRecords ...int) (rows [][]string, err error) {
	limit := -1
	if len(maxRecords) > 0 {
		limit = maxRecords[0]
	}
	rows = [][]string{}
	row := []string{}
	var field strings.Builder
	inQuotes, fieldStart := false, true
	quoteStart := 0
	endField := func() {
		row = append(row, field.String())
		field.Reset()
		fieldStart = true
	}
	endRow := func() {
		endField()
		rows = append(rows, row)
		row = make([]string, 0, len(row))
	}
	for i := 0; i < len(text); {
		if limit >= 0 && len(rows) >= limit {
			return rows, nil
		}
		ch := text[i]
		if inQuotes {
			switch {
			case ch != '"':
				field.WriteByte(ch)
				i++
			case i+1 < len(text) && text[i+1] == '"':
				field.WriteByte('"')
				i += 2
			default:
				inQuotes = false
				i++
			}
			continue
		}
		switch {
		case ch == '"' && fieldStart:
			inQuotes, fieldStart = true, false
			quoteStart = len(rows) + 1
			i++
		case len(delimiter) > 0 && strings.HasPrefix(text[i:], delimiter):
			endField()
			i += len(delimiter)
		case ch == '\r' || ch == '\n':
			endRow()
			i++
			if ch == '\r' && i < len(text) && text[i] == '\n' {
				i++
			}
		default:
			field.WriteByte(ch)
			fieldStart = false
			i++
		}
	}
	if inQuotes {
		return nil, &FormatError{Message: "Unterminated quoted field starting in record " + strconv.Itoa(quoteStart)}
	}
	if field.Len() > 0 || len(row) > 0 || !fieldStart {
		endRow()
	}
	return rows, nil
}

// DetectDelimiter picks the delimiter that splits the first records into the
// most consistent number of fields (more columns win ties), else a comma.
func DetectDelimiter(text string) string {
	best, bestScore := ",", 0
	for _, candidate := range []string{";", ",", "\t", "|"} {
		// An unbalanced quote for this candidate only disqualifies it; real
		// structural errors are reported when the file is parsed for real.
		records, err := ParseCsvText(text, candidate, 30)
		if err != nil {
			continue
		}
		counts := map[int]int{}
		var widths []int
		for _, r := range records {
			if len(r) > 1 {
				if counts[len(r)] == 0 {
					widths = append(widths, len(r))
				}
				counts[len(r)]++
			}
		}
		for _, width := range widths {
			if score := counts[width]*1000 + width; score > bestScore {
				best, bestScore = candidate, score
			}
		}
	}
	return best
}

// CsvOptions are how to read a CSV file; "" means "auto".
type CsvOptions struct {
	Delimiter string `json:"delimiter"`
	Encoding  string `json:"encoding"`
}

func ReadCsv(b []byte, options CsvOptions) ([][]string, error) {
	text, err := DecodeText(b, options.Encoding)
	if err != nil {
		return nil, err
	}
	delimiter := options.Delimiter
	if delimiter == "" || delimiter == "auto" {
		delimiter = DetectDelimiter(text)
	}
	return ParseCsvText(text, delimiter)
}
