// Package safenet decides which destinations are on a private network and
// makes requests to user-supplied addresses that cannot be led there.
package safenet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/weburl"
)

var (
	v4Tail    = regexp.MustCompile(`([0-9]+)\.([0-9]+)\.([0-9]+)\.([0-9]+)$`)
	ipv6Group = regexp.MustCompile(`^[0-9a-f]{1,4}$`)
)

// IPv6Bytes returns the 16 bytes of an IPv6 address in any valid spelling, or nil.
func IPv6Bytes(address string) []int {
	text := strings.ToLower(address)
	if m := v4Tail.FindStringSubmatchIndex(text); m != nil {
		var v [4]int
		for i := range v {
			n, err := strconv.Atoi(text[m[2+2*i]:m[3+2*i]])
			if err != nil || n > 255 {
				return nil
			}
			v[i] = n
		}
		text = text[:m[0]] + strconv.FormatInt(int64(v[0]*256+v[1]), 16) + ":" + strconv.FormatInt(int64(v[2]*256+v[3]), 16)
	}
	halves := strings.Split(text, "::")
	if len(halves) > 2 {
		return nil
	}
	parse := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, ":")
	}
	head := parse(halves[0])
	var rest []string
	if len(halves) == 2 {
		rest = parse(halves[1])
	}
	missing := 8 - len(head) - len(rest)
	if len(halves) == 1 && missing != 0 || len(halves) == 2 && missing < 1 {
		return nil
	}
	for range missing {
		head = append(head, "0")
	}
	out := make([]int, 0, 16)
	for _, g := range append(head, rest...) {
		if !ipv6Group.MatchString(g) {
			return nil
		}
		n, _ := strconv.ParseUint(g, 16, 16)
		out = append(out, int(n>>8), int(n&255))
	}
	if len(out) != 16 {
		return nil
	}
	return out
}

func privateV4(a, b, c int) bool {
	return a == 0 ||
		a == 192 && b == 0 && c == 0 ||
		a == 10 ||
		a == 100 && b >= 64 && b <= 127 ||
		a == 127 ||
		a == 169 && b == 254 ||
		a == 172 && b >= 16 && b <= 31 ||
		a == 192 && b == 168 ||
		a == 198 && (b == 18 || b == 19) ||
		a >= 224
}

// IsPrivateAddress: loopback, private, shared (CGNAT), link-local (incl. the
// cloud metadata address), unique-local, multicast, reserved and unspecified
// addresses. IPv6 is classified from its bytes, so spelling does not matter;
// IPv4-mapped and NAT64 (64:ff9b::/96) forms are judged by the embedded IPv4
// address, IPv4-compatible (::/96) is always private. Unparseable input counts
// as private.
func IsPrivateAddress(address string) bool {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return true
	}
	if ip.Is4() {
		v := ip.As4()
		return privateV4(int(v[0]), int(v[1]), int(v[2]))
	}
	b := IPv6Bytes(address)
	if b == nil {
		return true
	}
	zeros := func(from, to int) bool {
		for _, x := range b[from:to] {
			if x != 0 {
				return false
			}
		}
		return true
	}
	if zeros(0, 12) {
		return true
	}
	if zeros(0, 10) && b[10] == 255 && b[11] == 255 {
		return privateV4(b[12], b[13], b[14])
	}
	// SIIT (::ffff:0:0:0/96, IPv4-translated) is a translation mechanism, never a public host.
	if zeros(0, 8) && b[8] == 255 && b[9] == 255 && b[10] == 0 && b[11] == 0 {
		return true
	}
	nat64 := b[0] == 0 && b[1] == 0x64 && b[2] == 0xff && b[3] == 0x9b
	// Local-use NAT64 (64:ff9b:1::/48).
	if nat64 && b[4] == 0 && b[5] == 1 {
		return true
	}
	if nat64 && zeros(4, 12) {
		return privateV4(b[12], b[13], b[14])
	}
	// 6to4 (2002::/16) embeds an IPv4 address in bytes 2..5.
	if b[0] == 0x20 && b[1] == 0x02 {
		return privateV4(b[2], b[3], b[4])
	}
	// The last term is fe80::/10 link-local and fec0::/10 (deprecated site-local).
	return b[0] == 0xff || b[0]&0xfe == 0xfc || b[0] == 0xfe && b[1] >= 0x80
}

// PrivateNetworkAllowed says whether requests to user-supplied URLs (webhooks,
// ntfy, integrations) may reach private, loopback, link-local and metadata
// addresses.
//
//   - KEPT_NOTIFY_BLOCK_PRIVATE=true: never, not even for administrators.
//   - KEPT_ALLOW_PRIVATE_NETWORK=true: always, for everyone.
//   - otherwise: administrators only, because a typical self-host has its
//     document server or ntfy on the internal network, but any member could
//     otherwise point Kept at internal services.
func PrivateNetworkAllowed(role string) bool {
	if os.Getenv("KEPT_NOTIFY_BLOCK_PRIVATE") == "true" {
		return false
	}
	if os.Getenv("KEPT_ALLOW_PRIVATE_NETWORK") == "true" {
		return true
	}
	return role == "admin"
}

// PrivateNetworkAllowedForUser is PrivateNetworkAllowed by user id; an unknown
// user counts as a member.
func PrivateNetworkAllowedForUser(ctx context.Context, userID string) (bool, error) {
	role, err := db.First[string](ctx, "SELECT role FROM users WHERE id = ? LIMIT 1", userID)
	if err != nil {
		return false, err
	}
	if role == nil {
		return PrivateNetworkAllowed("member"), nil
	}
	return PrivateNetworkAllowed(*role), nil
}

// Error codes of a refused destination.
const (
	BlockedAddress = "blocked_address"
	DNSFailure     = "dns"
)

type PrivateNetworkError struct {
	Code  string
	cause error
}

func (e *PrivateNetworkError) Error() string {
	if e.Code == DNSFailure {
		return "The host name could not be resolved."
	}
	return "This address is on a private network, which this server does not allow for your account."
}

func (e *PrivateNetworkError) Unwrap() error { return e.cause }

var errURL = errors.New("Invalid URL")

// ErrScheme: the address is not an http or https one.
var ErrScheme = errors.New("Only http and https URLs are supported.")

// ParseURL reads an http or https address.
func ParseURL(raw string) (*weburl.URL, error) {
	u, ok := weburl.Parse(raw)
	switch {
	case !ok:
		return nil, errURL
	case !u.IsHTTP():
		return nil, ErrScheme
	}
	return u, nil
}

// IsPrivateLiteralHost needs no DNS: true for private IP literals and localhost
// names. A cheap early check at save time.
func IsPrivateLiteralHost(raw string) (bool, error) {
	u, err := ParseURL(raw)
	if err != nil {
		return false, err
	}
	return privateLiteral(u.Hostname), nil
}

func privateLiteral(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	_, err := netip.ParseAddr(host)
	return err == nil && IsPrivateAddress(host)
}

type Address struct {
	Address string `json:"address"`
	Family  int    `json:"family"`
}

// Lookup resolves a host name.
type Lookup func(ctx context.Context, host string) ([]Address, error)

func family(ip netip.Addr) int {
	if ip.Is4() {
		return 4
	}
	return 6
}

func systemLookup(ctx context.Context, host string) ([]Address, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	out := make([]Address, len(ips))
	for i, ip := range ips {
		// An IPv4 answer may arrive in its mapped form.
		ip = ip.Unmap()
		out[i] = Address{ip.String(), family(ip)}
	}
	return out, nil
}

// ResolvePublicAddresses resolves the host once and returns its addresses,
// refusing the URL when any of them is private. Connect to exactly these
// (RequestPinned): resolving again lets a DNS answer change between the check
// and the connection. A nil lookup asks the system.
func ResolvePublicAddresses(ctx context.Context, raw string, lookup Lookup) ([]Address, error) {
	u, err := ParseURL(raw)
	if err != nil {
		return nil, err
	}
	if privateLiteral(u.Hostname) {
		return nil, &PrivateNetworkError{Code: BlockedAddress}
	}
	if ip, err := netip.ParseAddr(u.Hostname); err == nil {
		return []Address{{u.Hostname, family(ip)}}, nil
	}
	if lookup == nil {
		lookup = systemLookup
	}
	addresses, err := lookup(ctx, u.Hostname)
	if err != nil {
		return nil, &PrivateNetworkError{Code: DNSFailure, cause: err}
	}
	if len(addresses) == 0 {
		return nil, &PrivateNetworkError{Code: BlockedAddress}
	}
	for _, a := range addresses {
		if IsPrivateAddress(a.Address) {
			return nil, &PrivateNetworkError{Code: BlockedAddress}
		}
	}
	return addresses, nil
}

// AssertHostAllowed refuses private destinations unless allowPrivate. It is a
// check before the fact only; a request that must be safe against DNS
// rebinding goes through PinnedFetch.
func AssertHostAllowed(ctx context.Context, raw string, allowPrivate bool, lookup Lookup) error {
	if allowPrivate {
		return nil
	}
	_, err := ResolvePublicAddresses(ctx, raw, lookup)
	return err
}
