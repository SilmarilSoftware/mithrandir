package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// proxyGate holds the trusted proxies the client-address walk reads on every
// request. An admin's save writes the database and swaps the list here, so a
// change needs no restart; mu orders the saves so the list matches the last
// one written.
type proxyGate struct {
	mu  sync.Mutex
	cur atomic.Pointer[[]netip.Prefix]
}

func newProxyGate(list []netip.Prefix) *proxyGate {
	g := &proxyGate{}
	g.cur.Store(&list)
	return g
}

func (g *proxyGate) load() []netip.Prefix { return *g.cur.Load() }

func (g *proxyGate) contains(a netip.Addr) bool {
	for _, p := range g.load() {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// save runs write while no other save runs, then swaps in list.
func (g *proxyGate) save(list []netip.Prefix, write func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := write(); err != nil {
		return err
	}
	g.cur.Store(&list)
	return nil
}

// proxyString is the form a trusted proxy is shown and stored in: a bare
// address for a single host, else the masked CIDR.
func proxyString(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

// TrustedProxies are the reverse proxies whose X-Forwarded-For names the
// client, as Settings > Network shows them.
type TrustedProxies struct {
	Proxies []string `json:"proxies" example:"[\"172.18.0.0/16\"]" doc:"IP addresses and CIDRs, in the order saved"`
	// LockedByEnvironment means MITHRANDIR_SERVER_TRUSTED_PROXIES sets the
	// list, so it cannot change here.
	LockedByEnvironment bool `json:"lockedByEnvironment" doc:"Whether MITHRANDIR_SERVER_TRUSTED_PROXIES sets the list, so it cannot be changed"`
	// Suggestion is the peer this request came through when that peer sent
	// X-Forwarded-For but is not trusted, so the forwarded client address
	// was ignored.
	Suggestion string `json:"suggestion,omitempty" example:"172.18.0.2" doc:"The address this request came through: it sent X-Forwarded-For but is not a trusted proxy. Empty when there is nothing to suggest"`
}

type trustedProxiesOutput struct {
	Body TrustedProxies
}

type setTrustedProxiesInput struct {
	Body struct {
		Proxies []string `json:"proxies" maxItems:"100" doc:"IP addresses and CIDRs of the reverse proxies to trust, replacing the list. An empty list trusts none"`
	}
}

const proxiesLockedByEnvironment = "trusted proxies are set by MITHRANDIR_SERVER_TRUSTED_PROXIES; change or unset it and restart"

// registerAdminTrustedProxies adds Settings > Network's trusted proxies.
// Each save swaps d.proxyGate, so the client address of the next request follows it
// with no restart.
func registerAdminTrustedProxies(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	const path = "/api/v1/admin/trusted-proxies"

	huma.Register(api, huma.Operation{
		OperationID: "getTrustedProxies", Method: http.MethodGet, Path: path,
		Summary: "The reverse proxies trusted to name the client", Tags: tags, Errors: errs,
	}, d.getTrustedProxies)

	huma.Register(api, huma.Operation{
		OperationID: "setTrustedProxies", Method: http.MethodPut, Path: path,
		Summary:     "Replace the trusted reverse proxies",
		Description: "Each entry must be an IP address or CIDR (422 names the first that is not). The next request's client address follows the new list.",
		Tags:        tags, Errors: append(errs, http.StatusConflict, http.StatusUnprocessableEntity),
	}, d.setTrustedProxies)
}

// getTrustedProxies serves GET /api/v1/admin/trusted-proxies.
func (d Deps) getTrustedProxies(ctx context.Context, _ *struct{}) (*trustedProxiesOutput, error) {
	if _, err := adminScope(ctx); err != nil {
		return nil, scopeError(ctx, d, err)
	}
	return d.trustedProxies(ctx), nil
}

// setTrustedProxies serves PUT /api/v1/admin/trusted-proxies.
func (d Deps) setTrustedProxies(ctx context.Context, in *setTrustedProxiesInput) (*trustedProxiesOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	if d.TrustedProxiesFromEnvironment {
		return nil, huma.Error409Conflict(proxiesLockedByEnvironment)
	}
	parsed, err := ParseTrustedProxies(in.Body.Proxies)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	list, strs := []netip.Prefix{}, []string{}
	seen := map[netip.Prefix]bool{}
	for _, p := range parsed {
		if !seen[p] {
			seen[p] = true
			list, strs = append(list, p), append(strs, proxyString(p))
		}
	}
	switch err := d.proxyGate.save(list, func() error { return a.SetTrustedProxies(ctx, strs) }); {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("")
	case err != nil:
		return nil, internalError(ctx, d, "set trusted proxies", err)
	}
	return d.trustedProxies(ctx), nil
}

// trustedProxies answers with the trusted proxies and, when the request came
// through an untrusted forwarder, suggests it.
func (d Deps) trustedProxies(ctx context.Context) *trustedProxiesOutput {
	out := &trustedProxiesOutput{}
	out.Body.LockedByEnvironment = d.TrustedProxiesFromEnvironment
	out.Body.Proxies = []string{}
	for _, p := range d.proxyGate.load() {
		out.Body.Proxies = append(out.Body.Proxies, proxyString(p))
	}
	if peer := forwarder(ctx); !d.TrustedProxiesFromEnvironment && peer.IsValid() && !d.proxyGate.contains(peer) {
		out.Body.Suggestion = peer.String()
	}
	return out
}
