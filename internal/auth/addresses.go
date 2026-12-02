package auth

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// Addresses are the origins Mithrandir is reached at (ADR 0022). Before
// anyone claims the instance there are none, and an unsafe request passes
// the origin check when its Origin matches its Host. Claiming stores the
// claimant's origin; after that an unsafe request's Origin must be one of
// the addresses. The address a request's Host matches picks the cookie
// names and HSTS by its scheme, never by the connection or
// X-Forwarded-Proto. A configured public URL is the only address, and the
// stored list is then ignored.
//
// The list is held in memory and reloaded by Refresh, so requests never
// query it. A nil *Addresses has no addresses.
type Addresses struct {
	fixed  string
	load   func(context.Context) ([]string, error)
	logger *slog.Logger

	mu   sync.RWMutex
	list []string

	hostRewritten sync.Once
}

// NewAddresses returns the addresses for a public origin such as
// "https://mithrandir.example.com", or, when it is empty, the stored ones
// that load reads. Call Refresh to read them.
func NewAddresses(publicOrigin string, load func(context.Context) ([]string, error), logger *slog.Logger) *Addresses {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Addresses{fixed: publicOrigin, load: load, logger: logger}
}

// Refresh reloads the stored addresses. It does nothing when a public URL
// is configured.
func (a *Addresses) Refresh(ctx context.Context) error {
	if a == nil || a.fixed != "" || a.load == nil {
		return nil
	}
	list, err := a.load(ctx)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.list = list
	a.mu.Unlock()
	return nil
}

// All returns the addresses: the public URL alone when one is configured.
func (a *Addresses) All() []string {
	if a == nil {
		return nil
	}
	if a.fixed != "" {
		return []string{a.fixed}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return slices.Clone(a.list)
}

// For returns the address whose host and port are host, a request's Host,
// or "" if none is.
func (a *Addresses) For(host string) string {
	for _, o := range a.All() {
		scheme, _, _ := strings.Cut(o, "://")
		if Origin(scheme+"://"+host) == o {
			return o
		}
	}
	return ""
}

// Known reports whether a request with this Host can sign in: always
// before there is any address, otherwise only when its host is one.
func (a *Addresses) Known(host string) bool {
	return len(a.All()) == 0 || a.For(host) != ""
}

// Cookies returns the cookies for a request with this Host: __Host- names
// when its address is HTTPS, and no Secure flag when it is plain HTTP on a
// home network host. Before the claim there is no address, so the Host
// alone decides: a home network host may be reached over plain HTTP. A
// configured public URL picks them for every host, as before addresses were
// stored.
func (a *Addresses) Cookies(host string) Cookies {
	if a != nil && a.fixed != "" {
		return NewCookies(a.fixed)
	}
	if len(a.All()) == 0 {
		return NewCookies("http://" + host)
	}
	return NewCookies(a.For(host))
}

// HSTS reports whether a response to a request with this Host should carry
// Strict-Transport-Security.
func (a *Addresses) HSTS(host string) bool {
	return a.Cookies(host).HostPrefixed()
}

// CheckOrigin answers 403 to an unsafe request whose Origin header is not
// one of the addresses (scheme, host and port), or, before there is any,
// whose Origin's host and port are not its Host.
func (a *Addresses) CheckOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !safeMethod(r.Method) && !a.originAllowed(r) {
			problem(w, http.StatusForbidden, "cross-origin request refused")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *Addresses) originAllowed(r *http.Request) bool {
	got := r.Header.Get("Origin")
	if got == "" || got == "null" {
		return false
	}
	all := a.All()
	if len(all) == 0 {
		u, err := url.Parse(got)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" {
			return false
		}
		return strings.EqualFold(u.Host, r.Host)
	}
	if !slices.Contains(all, got) {
		return false
	}
	if a.For(r.Host) == "" {
		// A proxy that rewrites Host (cloudflared httpHostHeader, nginx
		// proxy_set_header Host) loses the scheme the address gives.
		a.hostRewritten.Do(func() {
			a.logger.InfoContext(r.Context(), "a request came from a known address with another Host header; a proxy that rewrites Host gets plain cookies and no HSTS, so pass the original Host through",
				"origin", got, "host", r.Host)
		})
	}
	return true
}
