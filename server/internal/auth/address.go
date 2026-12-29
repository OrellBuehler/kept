package auth

import (
	"fmt"
	"log"
	"net/netip"
	"regexp"
	"strings"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/js"
)

var (
	bracketed   = regexp.MustCompile(`^\[([^\]]+)\](?::\d{1,5})?$`)
	v4Port      = regexp.MustCompile(`^(\d{1,3}(?:\.\d{1,3}){3}):\d{1,5}$`)
	warnAddress sync.Once
)

// parseAddress reads an address as a proxy may write it: in brackets, with a port or a zone.
func parseAddress(address string) (netip.Addr, bool) {
	text := js.Trim(address)
	if m := bracketed.FindStringSubmatch(text); m != nil {
		text = m[1]
	} else if m := v4Port.FindStringSubmatch(text); m != nil {
		text = m[1]
	}
	host, _, _ := strings.Cut(text, "%")
	ip, err := netip.ParseAddr(host)
	return ip.Unmap(), err == nil && js.Len(address) <= 64
}

// ClientAddress is the client's IP address for the audit log, "" when it is no address.
func ClientAddress(address string) string {
	ip, ok := parseAddress(address)
	if !ok {
		return ""
	}
	return ip.String()
}

// ClientKey is the rate-limit key of a client address: IPv4 as is, IPv4-mapped
// IPv6 as the IPv4 address, any other IPv6 as its /64 (one subscriber controls
// a whole /64). Anything that is no address shares one key.
func ClientKey(address string) string {
	ip, ok := parseAddress(address)
	if !ok {
		warnAddress.Do(func() {
			log.Print("Could not determine the client address; rate limiting falls back to a single shared key. Check ADDRESS_HEADER / XFF_DEPTH.")
		})
		return "unknown"
	}
	if ip.Is4() {
		return ip.String()
	}
	b := ip.As16()
	groups := make([]string, 4)
	for i := range groups {
		groups[i] = fmt.Sprintf("%x", uint16(b[2*i])<<8|uint16(b[2*i+1]))
	}
	return strings.Join(groups, ":") + "::/64"
}
