package oauth

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/OrellBuehler/kept/server/internal/js"
)

// Browsers, and the clients that register addresses here, read URLs by the URL
// standard, which net/url does not follow: it keeps `http://127.1` and
// `HTTP://Host:80` as written and accepts other hosts. What is matched, stored
// and redirected to is the standard's reading.

type webURL struct {
	scheme, username, password, host, port, path, query, fragment string
	hasQuery, hasFragment, hierarchical                           bool
}

var defaultPorts = map[string]int{"http": 80, "https": 443, "ws": 80, "wss": 443, "ftp": 21}

func (u *webURL) Host() string {
	if u.port != "" {
		return u.host + ":" + u.port
	}
	return u.host
}

func (u *webURL) Origin() string { return u.scheme + "://" + u.Host() }

func (u *webURL) String() string {
	var b strings.Builder
	b.WriteString(u.scheme + ":")
	if u.hierarchical {
		b.WriteString("//")
		if u.username != "" || u.password != "" {
			b.WriteString(u.username)
			if u.password != "" {
				b.WriteString(":" + u.password)
			}
			b.WriteString("@")
		}
		b.WriteString(u.Host())
	}
	b.WriteString(u.path)
	if u.hasQuery {
		b.WriteString("?" + u.query)
	}
	if u.hasFragment {
		b.WriteString("#" + u.fragment)
	}
	return b.String()
}

// encodeSet percent-encodes controls, non-ASCII and the listed characters.
func encodeSet(s, set string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if c := s[i]; c <= 0x1f || c >= 0x7f || strings.IndexByte(set, c) >= 0 {
			const hex = "0123456789ABCDEF"
			b.Write([]byte{'%', hex[c>>4], hex[c&15]})
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isScheme(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i] | 0x20
		letter := c >= 'a' && c <= 'z'
		if !letter && (i == 0 || !strings.ContainsRune("0123456789+-.", rune(s[i]))) {
			return false
		}
	}
	return s != ""
}

// parseURL reads an absolute URL; false when it is not one.
func parseURL(raw string) (*webURL, bool) {
	raw = strings.TrimFunc(raw, func(r rune) bool { return r <= 0x20 })
	raw = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(raw)
	scheme, rest, ok := strings.Cut(raw, ":")
	if !ok || !isScheme(scheme) {
		return nil, false
	}
	u := &webURL{scheme: strings.ToLower(scheme)}
	_, special := defaultPorts[u.scheme]
	rest, fragment, hasFragment := strings.Cut(rest, "#")
	rest, query, hasQuery := strings.Cut(rest, "?")
	if hasFragment {
		u.fragment, u.hasFragment = encodeSet(fragment, " \"<>`"), true
	}
	if hasQuery {
		set := " \"#<>"
		if special {
			set += "'"
		}
		u.query, u.hasQuery = encodeSet(query, set), true
	}
	switch {
	case special:
		rest = strings.TrimLeft(strings.ReplaceAll(rest, `\`, "/"), "/")
	case strings.HasPrefix(rest, "//"):
		rest = rest[2:]
	default:
		u.path = encodeSet(rest, "")
		return u, true
	}
	u.hierarchical = true
	authority, path, hasPath := strings.Cut(rest, "/")
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		name, password, _ := strings.Cut(authority[:at], ":")
		const userinfo = " \"#<>?`{}/:;=@[\\]^|"
		u.username, u.password = encodeSet(name, userinfo), encodeSet(password, userinfo)
		authority = authority[at+1:]
		if authority == "" {
			return nil, false
		}
	}
	host, port := authority, ""
	if i := strings.LastIndexByte(authority, ':'); i >= 0 && i > strings.LastIndexByte(authority, ']') {
		host, port = authority[:i], authority[i+1:]
		if port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n > 65535 || strings.ContainsAny(port, "+-") {
				return nil, false
			}
			port = strconv.Itoa(n)
			if def, ok := defaultPorts[u.scheme]; ok && def == n {
				port = ""
			}
		}
	}
	u.port = port
	if special {
		if u.host, ok = parseHost(host); !ok {
			return nil, false
		}
	} else {
		if strings.ContainsAny(host, " <>\\^|") {
			return nil, false
		}
		u.host = encodeSet(host, "")
	}
	if hasPath || special {
		u.path = normalPath(path)
	}
	return u, true
}

func normalPath(path string) string {
	segments := strings.Split(path, "/")
	out := []string{}
	for i, s := range segments {
		switch strings.ReplaceAll(strings.ToLower(s), "%2e", ".") {
		case "..":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		case ".":
		default:
			out = append(out, encodeSet(s, " \"#<>?^`{}"))
			continue
		}
		if i == len(segments)-1 {
			out = append(out, "")
		}
	}
	return "/" + strings.Join(out, "/")
}

func parseHost(host string) (string, bool) {
	if strings.HasPrefix(host, "[") {
		if !strings.HasSuffix(host, "]") {
			return "", false
		}
		addr, err := netip.ParseAddr(host[1 : len(host)-1])
		if err != nil || !addr.Is6() || addr.Zone() != "" {
			return "", false
		}
		return "[" + ipv6(addr) + "]", true
	}
	if decoded := percentDecode(host); utf8.ValidString(decoded) {
		host = decoded
	} else {
		return "", false
	}
	host = strings.Map(func(r rune) rune {
		switch {
		case r == '。' || r == '．' || r == '｡':
			return '.'
		case r == '\u00ad' || r == '\u200b' || r == '\u2060' || r == '\ufeff':
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKC.String(host))
	if host == "" || strings.ContainsAny(host, " #%/:<>?@[\\]^|") || strings.ContainsFunc(host, func(r rune) bool { return r < 0x20 || r == 0x7f || r == utf8.RuneError }) {
		return "", false
	}
	labels := strings.Split(host, ".")
	for i, l := range labels {
		if strings.IndexFunc(l, func(r rune) bool { return r >= 0x80 }) >= 0 {
			labels[i] = "xn--" + punycode(l)
		}
	}
	host = strings.Join(labels, ".")
	last := labels[len(labels)-1]
	if last == "" && len(labels) > 1 {
		last, labels = labels[len(labels)-2], labels[:len(labels)-1]
	}
	if _, numeric := ipv4Number(last); !numeric && (last == "" || strings.Trim(last, "0123456789") != "") {
		return host, true
	}
	if len(labels) > 4 {
		return "", false
	}
	var address uint64
	for i, l := range labels {
		n, ok := ipv4Number(l)
		if !ok {
			return "", false
		}
		if i < len(labels)-1 {
			if n > 255 {
				return "", false
			}
			address |= n << (8 * (3 - i))
		} else if n >= 1<<(8*(4-i)) {
			return "", false
		} else {
			address |= n
		}
	}
	return netip.AddrFrom4([4]byte{byte(address >> 24), byte(address >> 16), byte(address >> 8), byte(address)}).String(), true
}

func ipv4Number(s string) (uint64, bool) {
	base := 10
	switch {
	case len(s) >= 2 && (s[:2] == "0x"):
		s, base = s[2:], 16
		if s == "" {
			return 0, true
		}
	case len(s) >= 2 && s[0] == '0':
		s, base = s[1:], 8
	}
	n, err := strconv.ParseUint(s, base, 64)
	return n, err == nil
}

// ipv6 writes an address as the standard does: the longest run of zero groups
// compressed, never a dotted IPv4 tail.
func ipv6(addr netip.Addr) string {
	b := addr.As16()
	var g [8]uint16
	for i := range g {
		g[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	best, length := -1, 1
	for i := 0; i < 8; {
		j := i
		for j < 8 && g[j] == 0 {
			j++
		}
		if j-i > length {
			best, length = i, j-i
		}
		i = max(j, i+1)
	}
	var out strings.Builder
	for i := 0; i < 8; i++ {
		if i == best {
			out.WriteString("::")
			i += length - 1
			continue
		}
		if i > 0 && i != best+length {
			out.WriteString(":")
		}
		out.WriteString(strconv.FormatUint(uint64(g[i]), 16))
	}
	return out.String()
}

// punycode encodes one host label (RFC 3492).
func punycode(label string) string {
	runes := []rune(label)
	out := []byte{}
	for _, r := range runes {
		if r < 0x80 {
			out = append(out, byte(r))
		}
	}
	basic := len(out)
	if basic > 0 {
		out = append(out, '-')
	}
	digit := func(d int) byte {
		if d < 26 {
			return byte('a' + d)
		}
		return byte('0' + d - 26)
	}
	n, delta, bias := rune(128), 0, 72
	for done := basic; done < len(runes); n, delta = n+1, delta+1 {
		next := rune(unicode.MaxRune)
		for _, r := range runes {
			if r >= n && r < next {
				next = r
			}
		}
		delta += int(next-n) * (done + 1)
		n = next
		for _, r := range runes {
			if r < n {
				delta++
			}
			if r != n {
				continue
			}
			q := delta
			for k := 36; ; k += 36 {
				t := min(max(k-bias, 1), 26)
				if q < t {
					break
				}
				out = append(out, digit(t+(q-t)%(36-t)))
				q = (q - t) / (36 - t)
			}
			out = append(out, digit(q))
			if done == basic {
				delta /= 700
			} else {
				delta /= 2
			}
			delta += delta / (done + 1)
			k := 0
			for ; delta > 455; k += 36 {
				delta /= 35
			}
			bias, delta = k+36*delta/(delta+38), 0
			done++
		}
	}
	return string(out)
}

func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

type queryPair struct{ name, value string }

// parseQuery reads a query or form body as URLSearchParams does: nothing is
// refused, and the order is kept.
func parseQuery(s string) []queryPair {
	var out []queryPair
	for _, part := range strings.Split(strings.TrimPrefix(s, "?"), "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		decode := func(v string) string {
			return strings.ToValidUTF8(percentDecode(strings.ReplaceAll(v, "+", " ")), "\uFFFD")
		}
		out = append(out, queryPair{decode(name), decode(value)})
	}
	return out
}

// Query is parseQuery as url.Values.
func Query(s string) url.Values {
	out := url.Values{}
	for _, p := range parseQuery(s) {
		out.Add(p.name, p.value)
	}
	return out
}

func formEncode(s string) string {
	return strings.ReplaceAll(js.EncodeURIComponent(s), "%20", "+")
}

// setQuery sets parameters as `url.searchParams.set` does: the first of a name
// is replaced, others dropped, and the whole query is written anew.
func (u *webURL) setQuery(params []queryPair) {
	list := parseQuery(u.query)
	for _, p := range params {
		kept, found := list[:0:0], false
		for _, have := range list {
			if have.name != p.name {
				kept = append(kept, have)
			} else if !found {
				kept, found = append(kept, p), true
			}
		}
		if !found {
			kept = append(kept, p)
		}
		list = kept
	}
	parts := make([]string, len(list))
	for i, p := range list {
		// URLSearchParams leaves only letters, digits and *-._ as they are.
		escape := func(v string) string {
			return strings.NewReplacer("!", "%21", "'", "%27", "(", "%28", ")", "%29", "~", "%7E").Replace(formEncode(v))
		}
		parts[i] = escape(p.name) + "=" + escape(p.value)
	}
	u.query, u.hasQuery = strings.Join(parts, "&"), len(parts) > 0
}
