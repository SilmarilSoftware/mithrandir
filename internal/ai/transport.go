package ai

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/netguard"
)

// ErrBlockedAddress means a model host resolved to a link-local or cloud
// metadata address, which is never a model server. Private and loopback
// addresses stay allowed: Ollama usually runs on the LAN.
var ErrBlockedAddress = errors.New("ai: a model host cannot be a link-local or cloud metadata address")

// ErrRedirect means a model host redirected a request to another host. A
// key goes only to the host it was entered for, so the redirect is refused.
var ErrRedirect = errors.New("ai: the model host redirected to another host")

// resolver looks up a host's addresses. *net.Resolver satisfies it.
type resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// guardedDialer resolves a host, refuses it if any address is blocked, and
// dials the address it checked, so a second DNS answer cannot swap one in.
type guardedDialer struct {
	resolver resolver
	dial     func(ctx context.Context, network, addr string) (net.Conn, error)
}

func (g guardedDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("model host dial: %w", err)
	}
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else if addrs, err = g.resolver.LookupNetIP(ctx, "ip", host); err != nil {
		return nil, fmt.Errorf("model host dial: %w", err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("model host dial %s: no addresses", host)
	}
	for _, ip := range addrs {
		if netguard.Blocked(ip) {
			return nil, fmt.Errorf("model host dial %s: %w", host, ErrBlockedAddress)
		}
	}
	return g.dial(ctx, network, net.JoinHostPort(addrs[0].Unmap().String(), port))
}

// newGuardedClient returns the client for model hosts. It dials through the
// guard, ignores proxy settings so the guard sees the real destination, and
// follows a redirect only to the same scheme and host. It sets no overall
// timeout: a local model can take minutes, and callers bound each request.
func newGuardedClient(r resolver, dial func(ctx context.Context, network, addr string) (net.Conn, error)) *http.Client {
	if r == nil {
		r = net.DefaultResolver
	}
	if dial == nil {
		dial = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}
	return &http.Client{
		Transport: &http.Transport{
			DialContext:         guardedDialer{resolver: r, dial: dial}.DialContext,
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        100,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 10 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			first := via[0].URL
			if req.URL.Scheme != first.Scheme || req.URL.Host != first.Host {
				return ErrRedirect
			}
			if len(via) >= 10 {
				return errors.New("ai: stopped after 10 redirects")
			}
			return nil
		},
	}
}
