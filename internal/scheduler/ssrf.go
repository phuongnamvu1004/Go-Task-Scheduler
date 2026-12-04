package scheduler

import (
	"fmt"
	"net/netip"
	"syscall"
)

// SSRF guard: webhook requests may not connect to loopback, private,
// link-local or other internal addresses, so a job can't reach services
// inside the server's network (cloud metadata, admin panels, ...).
//
// The check runs at connect time on the resolved IP, not on the URL, so it
// also covers DNS names that point inside, DNS rebinding and redirects.

// reservedPrefixes are internal or special ranges that netip's Is* methods
// don't flag.
var reservedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),     // "this network"; 0.x can reach localhost on Linux
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT, incl. Alibaba Cloud metadata 100.100.100.200
	netip.MustParsePrefix("192.0.0.0/24"),  // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved, incl. broadcast 255.255.255.255
}

// blockedAddressError is returned for a connection the guard refuses.
type blockedAddressError struct {
	addr   netip.Addr
	reason string
}

func (e *blockedAddressError) Error() string {
	return fmt.Sprintf("blocked: %s is a %s address (set WEBHOOK_ALLOW_PRIVATE=true to allow)", e.addr, e.reason)
}

// blockedReason says why addr is refused, or returns "" if it is allowed.
func blockedReason(addr netip.Addr) string {
	addr = addr.Unmap() // ::ffff:127.0.0.1 is 127.0.0.1
	switch {
	case addr.IsLoopback():
		return "loopback"
	case addr.IsPrivate():
		return "private"
	case addr.IsLinkLocalUnicast(), addr.IsLinkLocalMulticast():
		return "link-local"
	case addr.IsUnspecified():
		return "unspecified"
	case addr.IsMulticast():
		return "multicast"
	}
	for _, p := range reservedPrefixes {
		if p.Contains(addr) {
			return "reserved"
		}
	}
	return ""
}

// guardControl is a net.Dialer Control function. Go calls it after DNS
// resolution and before connecting, once per connection attempt (each
// redirect, each IP of a name), with address as a literal "ip:port".
func guardControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("blocked: unexpected address %q", address)
	}
	if reason := blockedReason(ap.Addr()); reason != "" {
		return &blockedAddressError{addr: ap.Addr().Unmap(), reason: reason}
	}
	return nil
}
