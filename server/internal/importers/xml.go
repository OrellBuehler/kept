package importers

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/OrellBuehler/kept/server/internal/js"
)

// What both servers accept is defined by a lenient reader and, for camt, a
// separate check of well-formedness with its own messages; encoding/xml agrees
// with neither.

// jsSpace is the character class of what counts as white space in these files.
const jsSpace = `\t\n\x0B\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

type xmlOptions struct {
	// trim strips white space around text and attribute values.
	trim bool
	// entities decodes the predefined entities and those of a DOCTYPE.
	entities bool
	// lists names the elements that are always a list.
	lists []string
}

type xmlAttr struct{ name, value string }

type xmlNode struct {
	name  string
	attrs []xmlAttr
	// children hold either text (string) or an element (*xmlNode).
	children []any
}

type xmlReader struct {
	o        xmlOptions
	entities map[string]string
	expanded int
	version  float64
}

const (
	maxXMLDepth       = 100
	maxExpandedLength = 100_000
	maxEntitySize     = 10_000
	maxEntityCount    = 1000
)

var reservedNames = []string{"__proto__", "constructor", "prototype"}
var renamedNames = []string{"hasOwnProperty", "toString", "valueOf", "__defineGetter__", "__defineSetter__", "__lookupGetter__", "__lookupSetter__"}

func elementName(name string) (string, error) {
	if slices.Contains(reservedNames, name) {
		return "", fmt.Errorf("[SECURITY] Invalid name: %q is a reserved JavaScript keyword that could cause prototype pollution", name)
	}
	if slices.Contains(renamedNames, name) {
		return "__" + name, nil
	}
	return name, nil
}

// indexFrom is the position of sub at or after from, or -1.
func indexFrom(s, sub string, from int) int {
	if from > len(s) {
		return -1
	}
	i := strings.Index(s[from:], sub)
	if i < 0 {
		return -1
	}
	return from + i
}

// tagData reads from i to the closing marker, skipping quoted values; tabs
// outside them become spaces.
func tagData(s string, i int, closing string) (data string, end int, ok bool) {
	var b strings.Builder
	start := i
	for k := i; k < len(s); k++ {
		switch c := s[k]; {
		case c == '"' || c == '\'':
			k = indexFrom(s, s[k:k+1], k+1)
			if k < 0 {
				return "", 0, false
			}
		case c == closing[0]:
			if len(closing) == 1 || k+1 < len(s) && s[k+1] == closing[1] {
				b.WriteString(s[start:k])
				return b.String(), k, true
			}
		case c == '\t':
			b.WriteString(s[start:k])
			b.WriteByte(' ')
			start = k + 1
		}
	}
	return "", 0, false
}

// attributes reads name="value" pairs, without namespace prefixes; a name
// without a value is ignored.
func (r *xmlReader) attributes(exp string) ([]xmlAttr, error) {
	var out []xmlAttr
	runeAt := func(i int) (rune, int) { return utf8.DecodeRuneInString(exp[i:]) }
	skipSpace := func(i int) int {
		for i < len(exp) {
			c, n := runeAt(i)
			if !js.IsSpace(c) {
				break
			}
			i += n
		}
		return i
	}
	for i := 0; i < len(exp); {
		c, n := runeAt(i)
		if js.IsSpace(c) || c == '=' {
			i += n
			continue
		}
		start := i
		for i < len(exp) {
			c, n := runeAt(i)
			if js.IsSpace(c) || c == '=' {
				break
			}
			i += n
		}
		name := exp[start:i]
		i = skipSpace(i)
		if i >= len(exp) || exp[i] != '=' {
			continue
		}
		k := skipSpace(i + 1)
		if k >= len(exp) || exp[k] != '"' && exp[k] != '\'' {
			continue
		}
		end := indexFrom(exp, exp[k:k+1], k+1)
		if end < 0 {
			continue
		}
		value := exp[k+1 : end]
		i = end + 1
		if parts := strings.Split(name, ":"); parts[0] == "xmlns" {
			continue
		} else if len(parts) == 2 {
			name = parts[1]
		}
		if name == "" {
			continue
		}
		if r.o.trim {
			value = js.Trim(value)
		}
		value, err := r.decode(value)
		if err != nil {
			return nil, err
		}
		if at := slices.IndexFunc(out, func(a xmlAttr) bool { return a.name == name }); at >= 0 {
			out[at].value = value
		} else {
			out = append(out, xmlAttr{name, value})
		}
	}
	return out, nil
}

var predefinedEntities = map[string]string{"amp": "&", "apos": "'", "gt": ">", "lt": "<", "quot": `"`}

// leadingInt is parseInt: the digits at the start, if any.
func leadingInt(s string, base int) (int64, bool) {
	s = strings.TrimLeftFunc(s, js.IsSpace)
	negative := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		negative = s[0] == '-'
		s = s[1:]
	}
	if base == 16 && (strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X")) {
		s = s[2:]
	}
	v, any := int64(0), false
	for i := 0; i < len(s); i++ {
		d, err := strconv.ParseInt(s[i:i+1], base, 64)
		if err != nil {
			break
		}
		v, any = min(v*int64(base)+d, 1<<40), true
	}
	if negative {
		v = -v
	}
	return v, any
}

// decode replaces entity references. Numeric references stay as written, except
// those of characters XML forbids, which are removed.
func (r *xmlReader) decode(s string) (string, error) {
	if !r.o.entities || !strings.Contains(s, "&") {
		return s, nil
	}
	var out strings.Builder
	last := 0
	for i := 0; i < len(s); {
		if s[i] != '&' {
			i++
			continue
		}
		j := i + 1
		for j < len(s) && s[j] != ';' && j-i <= 32 {
			j++
		}
		if j >= len(s) || s[j] != ';' || j == i+1 {
			i++
			continue
		}
		token := s[i+1 : j]
		var replacement string
		if token[0] == '#' {
			digits, base := token[1:], 10
			if digits != "" && (digits[0] == 'x' || digits[0] == 'X') {
				digits, base = digits[1:], 16
			}
			cp, ok := leadingInt(digits, base)
			forbidden := cp == 0 || cp >= 0xd800 && cp <= 0xdfff ||
				r.version != 1.1 && cp >= 1 && cp <= 0x1f && cp != 9 && cp != 10 && cp != 13
			if !ok || cp < 0 || cp > 0x10ffff || !forbidden {
				i++
				continue
			}
		} else {
			value, ok := r.entities[token]
			if !ok {
				value, ok = predefinedEntities[token]
			}
			if !ok {
				i++
				continue
			}
			replacement = value
		}
		out.WriteString(s[last:i])
		out.WriteString(replacement)
		last, i = j+1, j+1
		if delta := js.Len(replacement) - js.Len(token) - 2; delta > 0 {
			if r.expanded += delta; r.expanded > maxExpandedLength {
				return "", errors.New("Expanded content length limit exceeded")
			}
		}
	}
	out.WriteString(s[last:])
	return out.String(), nil
}

var entityDeclaration = regexp.MustCompile(`^[` + jsSpace + `]*([^` + jsSpace + `"']*)[` + jsSpace + `]*("[^"]*"|'[^']*')?`)

// doctype collects the internal entities of a DOCTYPE and returns where it ends.
func (r *xmlReader) doctype(s string, i int) (int, error) {
	if !strings.HasPrefix(s[i:], "<!DOCTYPE") {
		return 0, errors.New("Invalid Tag instead of DOCTYPE")
	}
	brackets, body, comment, count := 1, false, false, 0
	quote := byte(0)
	for i += 9; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case !body && !comment && (c == '"' || c == '\''):
			quote = c
		case c == '<' && !comment:
			rest := s[i+1:]
			switch {
			case body && strings.HasPrefix(rest, "!ENTITY"):
				m := entityDeclaration.FindStringSubmatch(rest[7:])
				if strings.ContainsAny(m[1], "!?\\/[]$%{}^&*()<>|+#") || m[1] == "" {
					return 0, errors.New("Invalid entity name")
				}
				if m[2] == "" {
					return 0, errors.New("Expected quoted string, External and parameter entities are not supported")
				}
				value := m[2][1 : len(m[2])-1]
				if js.Len(value) > maxEntitySize {
					return 0, errors.New("Entity size exceeds maximum allowed size")
				}
				if !strings.Contains(value, "&") {
					if count >= maxEntityCount {
						return 0, errors.New("Entity count exceeds maximum allowed")
					}
					r.entities[m[1]] = value
					count++
				}
				i += 7 + len(m[0])
			case body && (strings.HasPrefix(rest, "!ELEMENT") || strings.HasPrefix(rest, "!ATTLIST") || strings.HasPrefix(rest, "!NOTATION")):
				i += 8
			case strings.HasPrefix(rest, "!--"):
				comment = true
			default:
				return 0, errors.New("Invalid DOCTYPE")
			}
			brackets++
		case c == '>':
			if !comment {
				brackets--
			} else if s[i-1] == '-' && s[i-2] == '-' {
				comment = false
				brackets--
			}
			if brackets == 0 {
				return i, nil
			}
		case c == '[':
			body = true
		}
	}
	return 0, errors.New("Unclosed DOCTYPE")
}

// read parses a document into a tree without checking that it is well-formed.
func (r *xmlReader) read(s string) (*xmlNode, error) {
	if strings.Contains(s, "\r") {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	}
	root := &xmlNode{}
	current := root
	var stack []*xmlNode
	var text strings.Builder
	doctypeSeen := false
	flush := func() error {
		v := text.String()
		text.Reset()
		if r.o.trim {
			v = js.Trim(v)
		}
		if v == "" {
			return nil
		}
		v, err := r.decode(v)
		if v != "" {
			current.children = append(current.children, v)
		}
		return err
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			end := strings.IndexByte(s[i:], '<')
			if end < 0 {
				end = len(s) - i
			}
			text.WriteString(s[i : i+end])
			i += end - 1
			continue
		}
		rest := s[i+1:]
		switch {
		case strings.HasPrefix(rest, "/"):
			end := indexFrom(s, ">", i)
			if end < 0 {
				return nil, errors.New("Closing Tag is not closed.")
			}
			name := js.Trim(s[min(i+2, end):end])
			if _, local, ok := strings.Cut(name, ":"); ok {
				name = local
			}
			if _, err := elementName(name); err != nil {
				return nil, err
			}
			if err := flush(); err != nil {
				return nil, err
			}
			current = root
			if n := len(stack); n > 0 {
				current, stack = stack[n-1], stack[:n-1]
			}
			i = end
		case strings.HasPrefix(rest, "?"):
			data, end, ok := tagData(s, i+1, "?>")
			if !ok {
				return nil, errors.New("Pi Tag is not closed.")
			}
			if err := flush(); err != nil {
				return nil, err
			}
			name, exp := data, data
			if at := strings.IndexFunc(data, js.IsSpace); at >= 0 {
				_, n := utf8.DecodeRuneInString(data[at:])
				name, exp = data[:at], strings.TrimLeftFunc(data[at+n:], js.IsSpace)
			}
			attrs, err := r.attributes(exp)
			if err != nil {
				return nil, err
			}
			for _, a := range attrs {
				if a.name == "version" {
					if v, err := strconv.ParseFloat(a.value, 64); err == nil {
						r.version = v
					}
				}
			}
			current.children = append(current.children, &xmlNode{name: name, attrs: attrs})
			i = end + 1
		case strings.HasPrefix(rest, "!--"):
			end := indexFrom(s, "-->", i+4)
			if end < 0 {
				return nil, errors.New("Comment is not closed.")
			}
			i = end + 2
		case strings.HasPrefix(rest, "!D"):
			if doctypeSeen {
				return nil, errors.New("Multiple DOCTYPE declarations found.")
			}
			doctypeSeen = true
			r.entities, r.expanded = map[string]string{}, 0
			end, err := r.doctype(s, i)
			if err != nil {
				return nil, err
			}
			i = end
		case strings.HasPrefix(rest, "!["):
			end := indexFrom(s, "]]>", i)
			if end < 0 {
				return nil, errors.New("CDATA is not closed.")
			}
			if err := flush(); err != nil {
				return nil, err
			}
			from, to := min(i+9, len(s)), end
			if from > to {
				from, to = to, from
			}
			if from < to {
				current.children = append(current.children, s[from:to])
			}
			i = end + 2
		default:
			data, end, ok := tagData(s, i+1, ">")
			if !ok {
				return nil, errors.New("readTagExp returned undefined")
			}
			name, exp, hasExp := data, data, true
			if at := strings.IndexFunc(data, js.IsSpace); at >= 0 {
				_, n := utf8.DecodeRuneInString(data[at:])
				name, exp = data[:at], strings.TrimLeftFunc(data[at+n:], js.IsSpace)
			}
			if colon := strings.IndexByte(name, ':'); colon >= 0 {
				name = name[colon+1:]
				hasExp = name != data[colon+1:]
			}
			name, err := elementName(name)
			if err != nil {
				return nil, err
			}
			if name == "#text" {
				return nil, errors.New("Invalid tag name: #text")
			}
			if text.Len() > 0 && current != root {
				if err := flush(); err != nil {
					return nil, err
				}
			}
			selfClosing := strings.HasSuffix(exp, "/")
			if selfClosing {
				if strings.HasSuffix(name, "/") {
					name = name[:len(name)-1]
					exp = name
				} else {
					exp = exp[:len(exp)-1]
				}
				hasExp = name != exp
			}
			node := &xmlNode{name: name}
			if name != exp && hasExp {
				if node.attrs, err = r.attributes(exp); err != nil {
					return nil, err
				}
			}
			if selfClosing {
				if node.name, err = elementName(name); err != nil {
					return nil, err
				}
				current.children = append(current.children, node)
			} else {
				if len(stack) > maxXMLDepth {
					return nil, errors.New("Maximum nested tags exceeded")
				}
				stack = append(stack, current)
				current.children = append(current.children, node)
				current = node
			}
			text.Reset()
			i = end
		}
	}
	return root, nil
}

// value is an element as callers see it: its text when it has nothing else,
// else a map of child names, "@_" attributes and "#text".
func (o xmlOptions) value(n *xmlNode) map[string]any {
	out := map[string]any{}
	var text strings.Builder
	for _, c := range n.children {
		child, ok := c.(*xmlNode)
		if !ok {
			text.WriteString(c.(string))
			continue
		}
		m := o.value(child)
		var v any = m
		if len(child.attrs) > 0 {
			for _, a := range child.attrs {
				m["@_"+a.name] = a.value
			}
		} else if s, only := m["#text"]; only && len(m) == 1 {
			v = s
		} else if len(m) == 0 {
			v = ""
		}
		switch have := out[child.name].(type) {
		case nil:
			if slices.Contains(o.lists, child.name) {
				v = []any{v}
			}
			out[child.name] = v
		case []any:
			out[child.name] = append(have, v)
		default:
			out[child.name] = []any{have, v}
		}
	}
	if text.Len() > 0 {
		out["#text"] = text.String()
	}
	return out
}

func parseXMLTree(s string, o xmlOptions) (map[string]any, error) {
	r := &xmlReader{o: o, entities: map[string]string{}, version: 1}
	root, err := r.read(s)
	if err != nil {
		return nil, err
	}
	return o.value(root), nil
}

// ---- well-formedness -------------------------------------------------------

const nameStart = `:A-Za-z_\x{C0}-\x{D6}\x{D8}-\x{F6}\x{F8}-\x{2FF}\x{370}-\x{37D}\x{37F}-\x{1FFF}\x{200C}-\x{200D}\x{2070}-\x{218F}\x{2C00}-\x{2FEF}\x{3001}-\x{D7FF}\x{F900}-\x{FDCF}\x{FDF0}-\x{FFFD}`

var xmlName = regexp.MustCompile(`^[` + nameStart + `][` + nameStart + `\-.0-9\x{B7}\x{300}-\x{36F}\x{203F}-\x{2040}]*$`)

type xmlProblem struct {
	message string
	line    int
}

func lineAt(s string, i int) int { return strings.Count(s[:min(i, len(s))], "\n") + 1 }

func isXMLSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func at(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

func skipPI(s string, i int) (int, *xmlProblem) {
	start := i
	for ; i < len(s); i++ {
		if s[i] != '?' && s[i] != ' ' {
			continue
		}
		if i > 5 && s[start:i] == "xml" {
			return 0, &xmlProblem{"XML declaration allowed only at the start of the document.", lineAt(s, i)}
		}
		if s[i] == '?' && at(s, i+1) == '>' {
			i++
			break
		}
	}
	return i, nil
}

func skipCommentOrCDATA(s string, i int) int {
	skip := func(from int, end string) int {
		if k := indexFrom(s, end, from); k >= 0 {
			return k + len(end) - 1
		}
		return len(s)
	}
	switch rest := s[i:]; {
	case len(s) > i+5 && at(s, i+1) == '-' && at(s, i+2) == '-':
		return skip(i+3, "-->")
	case len(s) > i+8 && strings.HasPrefix(rest[1:], "DOCTYPE"):
		depth := 1
		for i += 8; i < len(s); i++ {
			if s[i] == '<' {
				depth++
			} else if s[i] == '>' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		return i
	case len(s) > i+9 && strings.HasPrefix(rest[1:], "[CDATA["):
		return skip(i+8, "]]>")
	}
	return i
}

func attributeProblem(attrs string) (string, int) {
	seen := map[string]bool{}
	for i := 0; i < len(attrs); {
		tokenStart := i
		for i < len(attrs) && isXMLSpace(attrs[i]) {
			i++
		}
		if i >= len(attrs) {
			break
		}
		if attrs[i] == '=' {
			i++
			continue
		}
		nameAt := i
		for i < len(attrs) && !isXMLSpace(attrs[i]) && attrs[i] != '=' {
			i++
		}
		name := attrs[nameAt:i]
		equals := false
		j := i
		for j < len(attrs) && isXMLSpace(attrs[j]) {
			j++
		}
		if at(attrs, j) == '=' {
			equals, i = true, j+1
		}
		quoted := false
		k := i
		for k < len(attrs) && isXMLSpace(attrs[k]) {
			k++
		}
		if q := at(attrs, k); q == '"' || q == '\'' {
			if end := indexFrom(attrs, attrs[k:k+1], k+1); end >= 0 {
				quoted, i = true, end+1
			}
		}
		switch {
		case nameAt == tokenStart:
			return "Attribute '" + name + "' has no space in starting.", nameAt
		case equals && !quoted:
			return "Attribute '" + name + "' is without value.", nameAt
		case !equals:
			return "boolean attribute '" + name + "' is not allowed.", nameAt
		case !xmlName.MatchString(name):
			return "Attribute '" + name + "' is an invalid name.", nameAt
		case seen[name]:
			return "Attribute '" + name + "' is repeated.", nameAt
		}
		seen[name] = true
	}
	return "", 0
}

// ampersandEnd is where the reference starting at i ends, or -1.
func ampersandEnd(s string, i int) int {
	i++
	if at(s, i) == ';' {
		return -1
	}
	if at(s, i) == '#' {
		i++
		digits := "0123456789"
		if at(s, i) == 'x' {
			i++
			digits += "abcdefABCDEF"
		}
		for ; i < len(s); i++ {
			if s[i] == ';' {
				return i
			}
			if strings.IndexByte(digits, s[i]) < 0 {
				break
			}
		}
		return -1
	}
	for count := 0; i < len(s); i, count = i+1, count+1 {
		c := s[i]
		if count < 20 && (c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			continue
		}
		if c == ';' {
			break
		}
		return -1
	}
	return i
}

type openTag struct {
	name  string
	start int
}

// validateXML checks a document for well-formedness.
func validateXML(s string) *xmlProblem {
	var tags []openTag
	tagFound, reachedRoot := false, false
	s = strings.TrimPrefix(s, "\ufeff")
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			if isXMLSpace(s[i]) {
				continue
			}
			r, _ := utf8.DecodeRuneInString(s[i:])
			return &xmlProblem{"char '" + string(r) + "' is not expected.", lineAt(s, i)}
		}
		if at(s, i+1) == '?' {
			end, problem := skipPI(s, i+2)
			if problem != nil {
				return problem
			}
			i = end
			continue
		}
		tagStart := i
		i++
		if at(s, i) == '!' {
			i = skipCommentOrCDATA(s, i)
			continue
		}
		closing := at(s, i) == '/'
		if closing {
			i++
		}
		from := i
		for i < len(s) && s[i] != '>' && !isXMLSpace(s[i]) {
			i++
		}
		name := js.Trim(s[from:i])
		if strings.HasSuffix(name, "/") {
			name = name[:len(name)-1]
			i--
		}
		if !xmlName.MatchString(name) {
			message := "Tag '" + name + "' is an invalid name."
			if js.Trim(name) == "" {
				message = "Invalid space after '<'."
			}
			return &xmlProblem{message, lineAt(s, i)}
		}

		attrsStart := i
		quote := byte(0)
		closed := false
		for ; i < len(s); i++ {
			if c := s[i]; c == '"' || c == '\'' {
				if quote == 0 {
					quote = c
				} else if quote == c {
					quote = 0
				}
			} else if c == '>' && quote == 0 {
				closed = true
				break
			}
		}
		if quote != 0 {
			return &xmlProblem{"Attributes for '" + name + "' have open quote.", lineAt(s, attrsStart)}
		}
		attrs := s[attrsStart:i]

		switch {
		case strings.HasSuffix(attrs, "/"):
			if message, pos := attributeProblem(attrs[:len(attrs)-1]); message != "" {
				return &xmlProblem{message, lineAt(s, attrsStart+pos)}
			}
			tagFound = true
		case closing:
			switch {
			case !closed:
				return &xmlProblem{"Closing tag '" + name + "' doesn't have proper closing.", lineAt(s, i)}
			case js.Trim(attrs) != "":
				return &xmlProblem{"Closing tag '" + name + "' can't have attributes or invalid starting.", lineAt(s, tagStart)}
			case len(tags) == 0:
				return &xmlProblem{"Closing tag '" + name + "' has not been opened.", lineAt(s, tagStart)}
			}
			open := tags[len(tags)-1]
			tags = tags[:len(tags)-1]
			if open.name != name {
				col := js.Len(s[strings.LastIndexByte(s[:open.start], '\n')+1:open.start]) + 1
				return &xmlProblem{fmt.Sprintf("Expected closing tag '%s' (opened in line %d, col %d) instead of closing tag '%s'.",
					open.name, lineAt(s, open.start), col, name), lineAt(s, tagStart)}
			}
			if len(tags) == 0 {
				reachedRoot = true
			}
		default:
			if message, pos := attributeProblem(attrs); message != "" {
				return &xmlProblem{message, lineAt(s, attrsStart+pos)}
			}
			if reachedRoot {
				return &xmlProblem{"Multiple possible root nodes found.", lineAt(s, i)}
			}
			tags = append(tags, openTag{name, tagStart})
			tagFound = true
		}

		// The text up to the next tag, which may hold comments and CDATA.
		for i++; i < len(s); i++ {
			switch {
			case s[i] == '<' && at(s, i+1) == '!':
				i = skipCommentOrCDATA(s, i+1)
				continue
			case s[i] == '<' && at(s, i+1) == '?':
				end, problem := skipPI(s, i+1)
				if problem != nil {
					return problem
				}
				i = end
				continue
			case s[i] == '&':
				end := ampersandEnd(s, i)
				if end < 0 {
					return &xmlProblem{"char '&' is not expected.", lineAt(s, i)}
				}
				i = end
				continue
			case s[i] != '<':
				if reachedRoot && !isXMLSpace(s[i]) {
					return &xmlProblem{"Extra text at the end", lineAt(s, i)}
				}
				continue
			}
			break
		}
		if at(s, i) == '<' {
			i--
		}
	}

	switch {
	case !tagFound:
		return &xmlProblem{"Start tag expected.", 1}
	case len(tags) == 1:
		return &xmlProblem{"Unclosed tag '" + tags[0].name + "'.", lineAt(s, tags[0].start)}
	case len(tags) > 0:
		names := make([]string, len(tags))
		for i, t := range tags {
			names[i] = `    "` + t.name + `"`
		}
		return &xmlProblem{"Invalid '[" + strings.Join(names, ",") + "]' found.", 1}
	}
	return nil
}
