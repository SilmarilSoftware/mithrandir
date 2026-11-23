package plex

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// ErrBlockedAddress means the guard refused to dial a private, loopback or
// otherwise internal address for a host that is not a *.plex.direct name.
var ErrBlockedAddress = errors.New("plex: address not allowed")

// Resolver looks up a host's addresses. *net.Resolver satisfies it.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Guard is the SSRF guard for Plex-advertised server URIs. It dials only
// public addresses, except for *.plex.direct names, which is how Plex issues
// certificates for LAN servers. It dials the address it checked, so a second
// DNS answer cannot swap in an internal one.
type Guard struct {
	// AllowLoopback lets loopback addresses through. Only tests set it, to
	// reach fakeplex on 127.0.0.1.
	AllowLoopback bool
	// Resolver defaults to net.DefaultResolver.
	Resolver Resolver
	// Dial dials a checked IP address. It defaults to a net.Dialer with a
	// 10-second timeout.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// DialContext resolves addr, checks every address, and dials the first one.
func (g *Guard) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("plex dial: %w", err)
	}
	plexDirect := strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".plex.direct")

	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		r := g.Resolver
		if r == nil {
			r = net.DefaultResolver
		}
		if addrs, err = r.LookupNetIP(ctx, "ip", host); err != nil {
			return nil, fmt.Errorf("plex dial: %w", err)
		}
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("plex dial %s: no addresses", host)
	}
	if !plexDirect {
		for _, ip := range addrs {
			if !g.allowed(ip) {
				return nil, fmt.Errorf("plex dial %s: %w", host, ErrBlockedAddress)
			}
		}
	}
	dial := g.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	}
	return dial(ctx, network, net.JoinHostPort(addrs[0].Unmap().String(), port))
}

func (g *Guard) allowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() {
		return g.AllowLoopback
	}
	return ip.IsValid() && !ip.IsPrivate() && !ip.IsUnspecified() &&
		!ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast()
}

// NewGuardedHTTPClient returns an HTTP client for Plex Media Servers that
// dials through g. It ignores proxy settings, so the guard sees the real
// destination, and redirects are dialled through the guard too.
func NewGuardedHTTPClient(g *Guard) *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext:         g.DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
			MaxIdleConnsPerHost: 4,
		},
	}
}
