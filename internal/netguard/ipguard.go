package netguard

import (
	"errors"
	"net/netip"
)

// ErrBlockedIP indicates an outbound target resolved to a non-public IP address.
var ErrBlockedIP = errors.New("target IP falls within a blocked non-public or special-purpose range")

var blockedPrefixes = []netip.Prefix{
	// IPv4 special-purpose ranges (IANA IPv4 Special-Purpose Address Registry)
	netip.MustParsePrefix("0.0.0.0/8"),       // "This network" (aliases loopback on Linux)
	netip.MustParsePrefix("10.0.0.0/8"),      // RFC 1918 Private-Use
	netip.MustParsePrefix("100.64.0.0/10"),   // RFC 6598 Shared Address Space (CGNAT)
	netip.MustParsePrefix("127.0.0.0/8"),     // RFC 1122 Loopback
	netip.MustParsePrefix("169.254.0.0/16"),  // RFC 3927 Link-Local & Cloud Metadata (169.254.169.254)
	netip.MustParsePrefix("172.16.0.0/12"),   // RFC 1918 Private-Use
	netip.MustParsePrefix("192.0.0.0/24"),    // RFC 6890 IETF Protocol Assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // RFC 5737 TEST-NET-1
	netip.MustParsePrefix("192.88.99.0/24"),  // RFC 7526 6to4 Relay Anycast
	netip.MustParsePrefix("192.168.0.0/16"),  // RFC 1918 Private-Use
	netip.MustParsePrefix("198.18.0.0/15"),   // RFC 2544 Benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // RFC 5737 TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // RFC 5737 TEST-NET-3
	netip.MustParsePrefix("224.0.0.0/4"),     // RFC 1112 Multicast
	netip.MustParsePrefix("240.0.0.0/4"),     // RFC 1112 Reserved + 255.255.255.255 Broadcast

	// IPv6 special-purpose & translation ranges (IANA IPv6 Special-Purpose Address Registry)
	netip.MustParsePrefix("::/128"),         // Unspecified
	netip.MustParsePrefix("::1/128"),        // Loopback
	netip.MustParsePrefix("::ffff:0:0/96"),  // IPv4-mapped IPv6
	netip.MustParsePrefix("64:ff9b::/96"),   // RFC 6052 NAT64 Well-Known Prefix
	netip.MustParsePrefix("64:ff9b:1::/48"), // RFC 8215 NAT64 Local-Use Prefix
	netip.MustParsePrefix("100::/64"),       // RFC 6666 Discard-Only
	netip.MustParsePrefix("2001::/32"),      // RFC 4380 Teredo Tunneling
	netip.MustParsePrefix("2001:2::/48"),    // RFC 5180 Benchmarking
	netip.MustParsePrefix("2001:db8::/32"),  // RFC 3849 Documentation
	netip.MustParsePrefix("2002::/16"),      // RFC 3056 6to4 Tunneling (embeds IPv4)
	netip.MustParsePrefix("fc00::/7"),       // RFC 4193 Unique-Local (ULA)
	netip.MustParsePrefix("fe80::/10"),      // RFC 4291 Link-Local Unicast
	netip.MustParsePrefix("ff00::/8"),       // RFC 4291 Multicast
}

// ValidatePublicUnicastIP verifies that addr is a globally routable public unicast IP.
// IPv4-mapped IPv6 addresses (e.g. ::ffff:127.0.0.1) are unmapped prior to validation.
func ValidatePublicUnicastIP(addr netip.Addr) error {
	if !addr.IsValid() || addr.Zone() != "" {
		return ErrBlockedIP
	}

	unmapped := addr.Unmap()
	if unmapped.IsLoopback() ||
		unmapped.IsPrivate() ||
		unmapped.IsUnspecified() ||
		unmapped.IsMulticast() ||
		unmapped.IsLinkLocalUnicast() ||
		unmapped.IsLinkLocalMulticast() {
		return ErrBlockedIP
	}

	for _, prefix := range blockedPrefixes {
		if prefix.Contains(unmapped) {
			return ErrBlockedIP
		}
	}

	return nil
}
