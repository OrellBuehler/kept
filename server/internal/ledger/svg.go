package ledger

import (
	"regexp"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
)

var allowedElements = map[string]bool{
	"svg": true, "g": true, "path": true, "rect": true, "circle": true, "ellipse": true, "line": true, "polyline": true,
	"polygon": true, "defs": true, "lineargradient": true, "radialgradient": true, "stop": true, "clippath": true,
	"mask": true, "symbol": true, "use": true, "title": true, "desc": true, "text": true, "tspan": true,
}

var canonicalElements = map[string]string{"lineargradient": "linearGradient", "radialgradient": "radialGradient", "clippath": "clipPath"}

var textParents = []string{"text", "tspan", "title", "desc"}

const (
	svgNS   = "http://www.w3.org/2000/svg"
	xlinkNS = "http://www.w3.org/1999/xlink"
	// space is what browsers treat as white space, more than RE2's \s.
	space = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`
)

var (
	decodeEntities = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'")
	escapeText     = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	escapeAttr     = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

	// The case-insensitive patterns match against asciiLower: (?i) would also
	// fold non-ASCII letters into ASCII ones.
	dangerousValue = regexp.MustCompile(`url\(|expression|@import|javascript:|vbscript:|data:|behavior|-moz-binding`)
	urlCall        = regexp.MustCompile(`url\(`)
	localURL       = regexp.MustCompile(`^url\([` + space + `]*['"]?#[0-9a-z_.-]+['"]?[` + space + `]*\)$`)
	localRef       = regexp.MustCompile(`^#[0-9A-Za-z_.-]+$`)
	attributeName  = regexp.MustCompile(`^[a-z][a-z0-9:_.-]*$`)
	attributes     = regexp.MustCompile(`([^` + space + `=/"'<>]+)(?:[` + space + `]*=[` + space + `]*(?:"([^"]*)"|'([^']*)'|([^` + space + "\"'=<>`]+)))?")

	entityDeclaration = regexp.MustCompile(`<!entity|<!doctype[^<>]*\[`)
	comments          = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)
	instructions      = regexp.MustCompile(`(?s)<\?.*?(?:\?>|$)`)
	doctype           = regexp.MustCompile(`<!doctype[^>]*(?:>|$)`)
	cdata             = regexp.MustCompile(`(?s)<!\[cdata\[(.*?)(?:\]\]>|$)`)
	tagSplit          = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
	tagParts          = regexp.MustCompile(`(?s)^<(/?)([a-zA-Z][0-9A-Za-z_:.-]*)(.*?)(/?)>$`)
	otherEntity       = regexp.MustCompile(`&[#0-9A-Za-z_]+;`)
	rootNamespace     = regexp.MustCompile(`[` + space + `]xmlns="`)
)

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// replaceFolded is ReplaceAll for a pattern that ignores the case of ASCII letters.
func replaceFolded(re *regexp.Regexp, s string, with func(groups []string) string) string {
	var b strings.Builder
	at := 0
	for _, m := range re.FindAllStringSubmatchIndex(asciiLower(s), -1) {
		groups := make([]string, len(m)/2)
		for i := range groups {
			if m[2*i] >= 0 {
				groups[i] = s[m[2*i]:m[2*i+1]]
			}
		}
		b.WriteString(s[at:m[0]])
		b.WriteString(with(groups))
		at = m[1]
	}
	b.WriteString(s[at:])
	return b.String()
}

func unsafeSvg(message string) error {
	return &errs.Error{Code: errs.Invalid, Message: message, Name: "UnsafeSvgError"}
}

func attributeAllowed(name, value string) bool {
	n := js.Lower(name)
	lower := asciiLower(value)
	switch {
	case strings.HasPrefix(n, "on"), !attributeName.MatchString(n):
		return false
	case n == "style":
		return !dangerousValue.MatchString(lower)
	case n == "href" || n == "xlink:href":
		return localRef.MatchString(value)
	case n == "xmlns":
		return value == svgNS
	case n == "xmlns:xlink":
		return value == xlinkNS
	case strings.HasPrefix(n, "xmlns"), strings.HasPrefix(n, "xml:"):
		return false
	case urlCall.MatchString(lower):
		return localURL.MatchString(lower)
	}
	return !dangerousValue.MatchString(lower)
}

func allowedAttributes(raw string) string {
	var b strings.Builder
	for _, m := range attributes.FindAllStringSubmatch(raw, -1) {
		name, value := m[1], decodeEntities.Replace(m[2]+m[3]+m[4])
		if attributeAllowed(name, value) {
			b.WriteString(" " + name + `="` + escapeAttr.Replace(value) + `"`)
		}
	}
	return b.String()
}

// SanitizeSvg rebuilds an SVG from an allowlist of elements and attributes.
// Scripts, event handlers, external references, styles, foreignObject, entities
// and DOCTYPEs never reach the output. It fails when the input is not a usable SVG.
func SanitizeSvg(input string) (string, error) {
	src := strings.TrimPrefix(input, "\ufeff")
	if entityDeclaration.MatchString(asciiLower(src)) {
		return "", unsafeSvg("The SVG uses entity declarations.")
	}
	// An unclosed part runs to the end of the file and a tag ends before the next "<".
	src = comments.ReplaceAllString(src, "")
	src = instructions.ReplaceAllString(src, "")
	src = replaceFolded(doctype, src, func([]string) string { return "" })
	src = replaceFolded(cdata, src, func(g []string) string { return escapeText.Replace(g[1]) })
	var tokens []string
	at := 0
	for _, m := range tagSplit.FindAllStringIndex(src, -1) {
		tokens = append(tokens, src[at:m[0]], src[m[0]:m[1]])
		at = m[1]
	}
	tokens = append(tokens, src[at:])

	var out strings.Builder
	var stack []string
	skipDepth := 0
	sawRoot, closedRoot := false, false
	for _, token := range tokens {
		if token == "" {
			continue
		}
		tag := tagParts.FindStringSubmatch(token)
		if tag == nil {
			if skipDepth > 0 || len(stack) == 0 || !slices.Contains(textParents, stack[len(stack)-1]) {
				continue
			}
			out.WriteString(escapeText.Replace(otherEntity.ReplaceAllString(decodeEntities.Replace(token), "")))
			continue
		}
		name := strings.TrimPrefix(asciiLower(tag[2]), "svg:")
		selfClosing := tag[4] == "/"
		element := name
		if c, ok := canonicalElements[name]; ok {
			element = c
		}

		if tag[1] == "/" {
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return "", unsafeSvg("The SVG is malformed.")
			}
			stack = stack[:len(stack)-1]
			out.WriteString("</" + element + ">")
			if len(stack) == 0 {
				closedRoot = true
			}
			continue
		}

		if skipDepth > 0 {
			if !selfClosing {
				skipDepth++
			}
			continue
		}
		if !sawRoot && name != "svg" {
			return "", unsafeSvg("The file is not an SVG image.")
		}
		if closedRoot {
			return "", unsafeSvg("The SVG is malformed.")
		}
		if !allowedElements[name] || name == "svg" && sawRoot {
			if !selfClosing {
				skipDepth++
			}
			continue
		}
		sawRoot = true
		out.WriteString("<" + element + allowedAttributes(tag[3]))
		if selfClosing {
			out.WriteString("/>")
			if len(stack) == 0 {
				closedRoot = true
			}
		} else {
			out.WriteString(">")
			stack = append(stack, name)
		}
	}

	if !sawRoot || len(stack) > 0 || skipDepth > 0 {
		return "", unsafeSvg("The SVG is malformed.")
	}
	result := out.String()
	root, _, _ := strings.Cut(result, ">")
	if !rootNamespace.MatchString(root) {
		result = strings.Replace(result, "<svg", `<svg xmlns="`+svgNS+`"`, 1)
	}
	return result, nil
}
