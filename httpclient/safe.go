package httpclient

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// ErrDisallowedAddress is the error that every *[AddressError] matches with
// errors.Is.
var ErrDisallowedAddress = errors.New("httpclient: address not allowed")

// AddressError is the error for a dial that [SafeTransport] blocks.
type AddressError struct {
	Addr netip.AddrPort
}

// Error returns "httpclient: dial to ADDR not allowed".
func (e *AddressError) Error() string {
	return "httpclient: dial to " + e.Addr.String() + " not allowed"
}

// Is reports whether target is [ErrDisallowedAddress].
func (e *AddressError) Is(target error) bool { return target == ErrDisallowedAddress }

// SafeOption configures [SafeTransport].
type SafeOption func(*safeConfig)

type safeConfig struct {
	ports []uint16
	allow []netip.Prefix
}

// AllowPorts sets the ports that [SafeTransport] may dial, in place of the
// default 80 and 443.
func AllowPorts(ports ...uint16) SafeOption {
	return func(c *safeConfig) { c.ports = ports }
}

// AllowPrefixes lets [SafeTransport] dial addresses in prefixes even when
// the blocklist has them, for example loopback in tests or a known internal
// service.
func AllowPrefixes(prefixes ...netip.Prefix) SafeOption {
	return func(c *safeConfig) { c.allow = append(c.allow, prefixes...) }
}

// SafeTransport returns a transport for requests to URLs that come from
// users, to prevent server-side request forgery. It is a clone of
// [http.DefaultTransport] with two changes:
//
//   - Proxy is nil, because a proxy would make the dial to the proxy, not to
//     the target, and the check would not see the target.
//   - The dialer checks each IP address it connects to. It blocks private,
//     loopback, link-local, multicast, documentation, and other
//     special-purpose IPv4 ranges, any IPv6 address outside the global
//     unicast range 2000::/3 or in a special-purpose range inside it, any
//     address with an IPv6 zone, and any port that is not allowed (80 and
//     443 by default). It unmaps IPv4-mapped IPv6 addresses before the
//     check.
//
// The check runs on the address after DNS resolution, at each connect, so
// it also covers redirects and DNS rebinding. A blocked dial fails with a
// *[AddressError].
//
//	hc := &http.Client{Transport: httpclient.SafeTransport()}
func SafeTransport(opts ...SafeOption) *http.Transport {
	cfg := safeConfig{ports: []uint16{80, 443}}
	for _, opt := range opts {
		opt(&cfg)
	}
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			return cfg.check(address)
		},
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = dialer.DialContext
	return t
}

func (c *safeConfig) check(address string) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
	// netip.Prefix.Contains is false for any address with a zone, so a zoned
	// address would pass the blocklist. A public URL has no reason to carry a
	// zone, so a zoned address is blocked outright.
	if ap.Addr().Zone() != "" || !c.allowed(ap) {
		return &AddressError{Addr: ap}
	}
	return nil
}

func (c *safeConfig) allowed(ap netip.AddrPort) bool {
	if !slices.Contains(c.ports, ap.Port()) {
		return false
	}
	addr := ap.Addr()
	for _, p := range c.allow {
		if p.Contains(addr) {
			return true
		}
	}
	if addr.Is6() && !globalUnicast6.Contains(addr) {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

// globalUnicast6 is the only IPv6 range IANA allocates for global unicast.
// Everything outside it (IPv4-compatible, IPv4-translated, documentation,
// reserved) is blocked.
var globalUnicast6 = netip.MustParsePrefix("2000::/3")

// blockedPrefixes holds the IANA special-purpose ranges that a request to a
// public URL has no reason to reach.
var blockedPrefixes = func() []netip.Prefix {
	ranges := []string{
		"0.0.0.0/8",          // "this network"
		"10.0.0.0/8",         // private
		"100.64.0.0/10",      // carrier-grade NAT
		"127.0.0.0/8",        // loopback
		"169.254.0.0/16",     // link-local, including cloud metadata
		"172.16.0.0/12",      // private
		"192.0.0.0/24",       // IETF protocol assignments
		"192.0.2.0/24",       // TEST-NET-1
		"192.88.99.0/24",     // 6to4 relay anycast
		"192.168.0.0/16",     // private
		"198.18.0.0/15",      // benchmarking
		"198.51.100.0/24",    // TEST-NET-2
		"203.0.113.0/24",     // TEST-NET-3
		"224.0.0.0/4",        // multicast
		"240.0.0.0/4",        // reserved
		"255.255.255.255/32", // broadcast
		"::/128",             // unspecified
		"::1/128",            // loopback
		"64:ff9b::/96",       // NAT64, maps onto the IPv4 ranges above
		"64:ff9b:1::/48",     // local-use NAT64
		"100::/64",           // discard-only
		"2001::/23",          // IETF protocol assignments, including Teredo
		"2001:db8::/32",      // documentation
		"2002::/16",          // 6to4, embeds IPv4 addresses
		"3fff::/20",          // documentation (RFC 9637)
		"fc00::/7",           // unique local
		"fe80::/10",          // link-local
		"fec0::/10",          // site-local (deprecated)
		"ff00::/8",           // multicast
	}
	out := make([]netip.Prefix, len(ranges))
	for i, r := range ranges {
		out[i] = netip.MustParsePrefix(r)
	}
	return out
}()
