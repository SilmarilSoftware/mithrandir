// Package netguard holds the address rules shared by every outbound client
// that dials a host an admin or a Plex server chose.
package netguard

import (
	"net/netip"
	"slices"
)

// metadataAddrs are cloud instance metadata endpoints outside the link-local
// ranges, which are blocked anyway. See docs/adr/0013-plex-direct-trust.md.
var metadataAddrs = []netip.Addr{
	netip.MustParseAddr("fd00:ec2::254"),   // AWS IMDS over IPv6
	netip.MustParseAddr("100.100.100.200"), // Alibaba Cloud
}

// Blocked reports addresses no outbound request may reach, whatever the
// host's name: link-local ranges, where cloud metadata services usually
// live, and the metadata addresses outside them.
func Blocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		slices.Contains(metadataAddrs, ip)
}
