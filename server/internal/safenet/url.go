package safenet

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// URL is an http(s) address as browsers read it (the WHATWG URL standard): the
// host that is checked is the host that is meant, whatever its spelling.
type URL struct {
	Scheme   string
	Username string
	Password string
	// Hostname has no brackets; numeric spellings of IPv4 are dotted.
	Hostname string
	// Port is "" for the scheme's own.
	Port string
	Path string
	// Query starts with "?" or is "".
	Query string
}

// Host is the host with its port.
func (u *URL) Host() string {
	h := u.Hostname
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	if u.Port != "" {
		h += ":" + u.Port
	}
	return h
}

func (u *URL) Origin() string { return u.Scheme + "://" + u.Host() }

// String is the address without user information and fragment.
func (u *URL) String() string { return u.Origin() + u.Path + u.Query }

var errURL = errors.New("Invalid URL")

// ErrScheme: the address is not an http or https one.
var ErrScheme = errors.New("Only http and https URLs are supported.")

// ParseURL reads an http or https address.
func ParseURL(raw string) (*URL, error) {
	s := strings.TrimFunc(raw, func(r rune) bool { return r <= 0x20 })
	s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
	scheme, rest, ok := strings.Cut(s, ":")
	if !ok || scheme == "" || !isScheme(scheme) {
		return nil, errURL
	}
	u := &URL{Scheme: strings.ToLower(scheme)}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, ErrScheme
	}
	rest, _, _ = strings.Cut(rest, "#")
	rest, query, hasQuery := strings.Cut(rest, "?")
	rest = strings.TrimLeft(strings.ReplaceAll(rest, `\`, "/"), "/")
	authority, path, _ := strings.Cut(rest, "/")
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		user, password, _ := strings.Cut(authority[:at], ":")
		u.Username, u.Password, authority = user, password, authority[at+1:]
	}
	host, port := authority, ""
	if strings.HasPrefix(authority, "[") {
		end := strings.IndexByte(authority, ']')
		if end < 0 {
			return nil, errURL
		}
		host, port = authority[:end+1], authority[end+1:]
		if port != "" {
			if port[0] != ':' {
				return nil, errURL
			}
			port = port[1:]
		}
	} else {
		host, port, _ = strings.Cut(authority, ":")
	}
	if port != "" {
		for _, r := range port {
			if r < '0' || r > '9' {
				return nil, errURL
			}
		}
		n, err := strconv.Atoi(port)
		if err != nil || n > 65535 {
			return nil, errURL
		}
		if !(u.Scheme == "http" && n == 80 || u.Scheme == "https" && n == 443) {
			u.Port = strconv.Itoa(n)
		}
	}
	var err error
	if u.Hostname, err = parseHost(host); err != nil {
		return nil, err
	}
	u.Path = parsePath(path)
	if hasQuery && query != "" {
		u.Query = "?" + encode(query, ` "#<>'`)
	}
	return u, nil
}

func isScheme(s string) bool {
	for i, r := range s {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || !strings.ContainsRune("0123456789+-.", r)) {
			return false
		}
	}
	return true
}

func parseHost(host string) (string, error) {
	if strings.HasPrefix(host, "[") {
		ip, err := netip.ParseAddr(strings.TrimSuffix(host[1:], "]"))
		if err != nil || !ip.Is6() || ip.Zone() != "" {
			return "", errURL
		}
		if ip.Is4In6() {
			b := ip.As16()
			return "::ffff:" + strconv.FormatUint(uint64(b[12])<<8|uint64(b[13]), 16) + ":" + strconv.FormatUint(uint64(b[14])<<8|uint64(b[15]), 16), nil
		}
		return ip.String(), nil
	}
	decoded := percentDecode(host)
	if !utf8.ValidString(decoded) {
		return "", errURL
	}
	h := strings.ToLower(norm.NFKC.String(decoded))
	h = strings.Map(func(r rune) rune {
		switch r {
		case '。':
			return '.'
		case '\u00ad', '\u200b', '\u200c', '\u200d', '\u2060', '\ufeff':
			return -1
		}
		return r
	}, h)
	if h == "" || strings.IndexFunc(h, func(r rune) bool { return r <= 0x20 || r == 0x7f || strings.ContainsRune(`#/:<>?@[\]^|%`, r) }) >= 0 {
		return "", errURL
	}
	labels := strings.Split(h, ".")
	for i, l := range labels {
		if strings.IndexFunc(l, func(r rune) bool { return r >= utf8.RuneSelf }) >= 0 {
			labels[i] = "xn--" + punycode(l)
		}
	}
	h = strings.Join(labels, ".")
	if n := len(labels); n > 1 && labels[n-1] == "" {
		labels = labels[:n-1]
	}
	last := labels[len(labels)-1]
	digits := last != "" && strings.Trim(last, "0123456789") == ""
	if _, ok := ipv4Number(last); ok || digits {
		return parseIPv4(labels)
	}
	return h, nil
}

func ipv4Number(s string) (uint64, bool) {
	base := 10
	switch {
	case s == "":
		return 0, false
	case strings.HasPrefix(s, "0x"):
		s, base = s[2:], 16
	case len(s) > 1 && s[0] == '0':
		s, base = s[1:], 8
	}
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseUint(s, base, 64)
	if errors.Is(err, strconv.ErrRange) {
		return 1 << 62, true
	}
	return n, err == nil
}

func parseIPv4(parts []string) (string, error) {
	if len(parts) > 4 {
		return "", errURL
	}
	var total uint64
	for i, p := range parts {
		n, ok := ipv4Number(p)
		if !ok {
			return "", errURL
		}
		if i < len(parts)-1 {
			if n > 255 {
				return "", errURL
			}
			total |= n << (8 * (3 - i))
		} else {
			if n >= 1<<(8*(4-i)) {
				return "", errURL
			}
			total |= n
		}
	}
	return netip.AddrFrom4([4]byte{byte(total >> 24), byte(total >> 16), byte(total >> 8), byte(total)}).String(), nil
}

func parsePath(path string) string {
	out := []string{}
	segments := strings.Split(path, "/")
	for i, s := range segments {
		last := i == len(segments)-1
		switch strings.ReplaceAll(strings.ToLower(s), "%2e", ".") {
		case "..":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		case ".":
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, encode(s, " \"#<>?`{}^"))
		}
	}
	return "/" + strings.Join(out, "/")
}

func encode(s, set string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c <= 0x20 || c >= 0x7f || strings.IndexByte(set, c) >= 0 {
			b.WriteByte('%')
			b.WriteByte("0123456789ABCDEF"[c>>4])
			b.WriteByte("0123456789ABCDEF"[c&15])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func percentDecode(s string) string {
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

// punycode encodes one label of an internationalized host name (RFC 3492).
func punycode(label string) string {
	runes := []rune(label)
	var out []byte
	for _, r := range runes {
		if r < 128 {
			out = append(out, byte(r))
		}
	}
	basic := len(out)
	if basic > 0 {
		out = append(out, '-')
	}
	digit := func(d int) byte { return "abcdefghijklmnopqrstuvwxyz0123456789"[d] }
	n, delta, bias := 128, 0, 72
	for h := basic; h < len(runes); {
		m := int(utf8.MaxRune) + 1
		for _, r := range runes {
			if int(r) >= n && int(r) < m {
				m = int(r)
			}
		}
		delta += (m - n) * (h + 1)
		n = m
		for _, r := range runes {
			if int(r) < n {
				delta++
			}
			if int(r) != n {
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
			if h == basic {
				delta /= 700
			} else {
				delta /= 2
			}
			delta += delta / (h + 1)
			k := 0
			for delta > 35*26/2 {
				delta /= 35
				k += 36
			}
			bias = k + 36*delta/(delta+38)
			delta = 0
			h++
		}
		delta++
		n++
	}
	return string(out)
}
