package plex

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// ErrBlockedAddress means the guard refused to dial an address: a link-local
// or cloud metadata address for any host, or a private, loopback or otherwise
// internal address for a host that is not a *.plex.direct name reached over
// TLS.
var ErrBlockedAddress = errors.New("plex: address not allowed")

// ErrRedirect means a Plex server answered with a redirect. The guarded client
// never follows one, so a server cannot point Mithrandir, with its token, at
// another host.
var ErrRedirect = errors.New("plex: server answered with a redirect")

// metadataAddrs are cloud instance metadata endpoints outside the link-local
// ranges, which are blocked anyway. See docs/adr/0013-plex-direct-trust.md.
var metadataAddrs = []netip.Addr{
	netip.MustParseAddr("fd00:ec2::254"),   // AWS IMDS over IPv6
	netip.MustParseAddr("100.100.100.200"), // Alibaba Cloud
}

// internalPrefixes are non-public ranges that netip's Is* methods miss: they
// are refused for names that are not *.plex.direct. NAT64 and 6to4 can embed
// a private IPv4 address.
var internalPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),     // "this network"
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT, Tailscale
	netip.MustParsePrefix("192.0.0.0/24"),  // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
	netip.MustParsePrefix("64:ff9b::/96"),  // NAT64
	netip.MustParsePrefix("2002::/16"),     // 6to4
}

// Resolver looks up a host's addresses. *net.Resolver satisfies it.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Guard is the SSRF guard for Plex-advertised server URIs. It dials only
// public addresses, except for *.plex.direct names reached over TLS, which is
// how Plex issues certificates for LAN servers: those may also reach private
// and loopback addresses, and the connection is used only once the server has
// shown a certificate for that name. Link-local and cloud metadata addresses
// are blocked for every name. It dials the address it checked, so a second DNS
// answer cannot swap in an internal one.
type Guard struct {
	// AllowLoopback lets loopback addresses through. Only tests set it, to
	// reach fakeplex on 127.0.0.1.
	AllowLoopback bool
	// Resolver defaults to net.DefaultResolver.
	Resolver Resolver
	// Dial dials a checked IP address. It defaults to a net.Dialer with a
	// 10-second timeout.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// TLSConfig is the base TLS configuration for DialTLSContext. Only tests
	// set it, to trust a test certificate.
	TLSConfig *tls.Config
}

// DialContext resolves addr, checks every address, and dials the first one,
// for plain HTTP. A *.plex.direct name gets no exception here: without TLS
// nothing proves a Plex server is at the address written in the name.
func (g *Guard) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("plex dial: %w", err)
	}
	return g.dial(ctx, network, host, port, false)
}

// DialTLSContext is DialContext for HTTPS. A *.plex.direct name may reach
// private and loopback addresses, and the connection is returned only after a
// TLS handshake that verifies the server's certificate for that name.
func (g *Guard) DialTLSContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("plex dial: %w", err)
	}
	conn, err := g.dial(ctx, network, host, port, isPlexDirect(host))
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{}
	if g.TLSConfig != nil {
		cfg = g.TLSConfig.Clone()
	}
	cfg.ServerName = host
	tc := tls.Client(conn, cfg)
	hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("plex dial %s: %w", host, err)
	}
	return tc, nil
}

func isPlexDirect(host string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".plex.direct")
}

func (g *Guard) dial(ctx context.Context, network, host, port string, plexDirect bool) (net.Conn, error) {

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
	for _, ip := range addrs {
		if neverAllowed(ip) || (!plexDirect && !g.allowed(ip)) {
			return nil, fmt.Errorf("plex dial %s: %w", host, ErrBlockedAddress)
		}
	}
	dial := g.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	}
	return dial(ctx, network, net.JoinHostPort(addrs[0].Unmap().String(), port))
}

// neverAllowed reports addresses blocked even for *.plex.direct names:
// link-local ranges, where cloud metadata services usually live, and the
// metadata addresses outside them.
func neverAllowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		slices.Contains(metadataAddrs, ip)
}

func (g *Guard) allowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() {
		return g.AllowLoopback
	}
	if !ip.IsValid() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	return !slices.ContainsFunc(internalPrefixes, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// NewGuardedHTTPClient returns an HTTP client for Plex Media Servers that
// dials through g: DialContext for http and DialTLSContext for https. It
// ignores proxy settings, so the guard sees the real destination, and it never
// follows a redirect: a 3xx answer is an error wrapping ErrRedirect.
func NewGuardedHTTPClient(g *Guard) *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext:         g.DialContext,
			DialTLSContext:      g.DialTLSContext,
			MaxIdleConnsPerHost: 4,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return ErrRedirect },
	}
}
