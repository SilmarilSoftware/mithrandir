package httpapi

import (
	"context"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// Limits guard the public routes, which need no session, against a caller
// that floods them. Nil turns every limit off.
type Limits struct {
	// LiveSignIns counts the sign-ins waiting for approval, for the cap on
	// them. Nil means no cap.
	LiveSignIns func(context.Context) (int64, error)
}

// Per-address rates on the public routes. Starting a sign-in creates a PIN
// at plex.tv and a row here, so it is the tightest: ten a minute, with room
// for a household behind one address to sign in at once. The sign-in page polls
// every two seconds while the person approves the PIN, which the poll rate
// leaves room for, twice over.
// Plex posts every event of the server to its webhook, and a scan that
// adds many films posts a library.new for each, so it gets the poll rate on
// a budget of its own.
var (
	signInStartRate = rate{burst: 20, every: 6 * time.Second}
	signInPollRate  = rate{burst: 60, every: time.Second}
	webhookRate     = rate{burst: 60, every: time.Second}
	// A public demo visitor signs in once per visit, and the demo may sit
	// behind a proxy that makes many visitors one address.
	demoSessionRate = rate{burst: 60, every: time.Second}
)

// maxLiveSignIns caps the sign-ins waiting for approval across every
// address, so a caller with many addresses still cannot fill the database
// or spend the instance's plex.tv quota.
const maxLiveSignIns = 100

// bodyReadTimeout bounds reading a request body, so a slow body cannot hold
// a connection. The event stream sends no body and is not affected.
const bodyReadTimeout = 30 * time.Second

// ParseTrustedProxies turns trusted proxies, IP addresses or CIDRs, into
// prefixes. The error names the first entry that is neither.
func ParseTrustedProxies(list []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(list))
	for _, s := range list {
		if a, err := netip.ParseAddr(s); err == nil {
			a = a.Unmap()
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy %q is not an IP address or CIDR", s)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

const (
	clientAddrKey ctxKey = iota + 1
	forwarderKey
)

// clientAddr returns the client address the realIP middleware found, or the
// zero address.
func clientAddr(ctx context.Context) netip.Addr {
	a, _ := ctx.Value(clientAddrKey).(netip.Addr)
	return a
}

// forwarder returns the peer of a request that carried X-Forwarded-For,
// trusted or not, or the zero address when the request had none.
func forwarder(ctx context.Context) netip.Addr {
	a, _ := ctx.Value(forwarderKey).(netip.Addr)
	return a
}

// realIP puts the client's address in the request context: the peer, or,
// when the peer is a trusted proxy, the nearest address in X-Forwarded-For
// that is not a trusted proxy. A client can write anything in the header,
// so only the entries trusted proxies appended count. The trusted proxies
// are read from gate on each request, so a save applies to the next one.
// A peer that sent the header is kept too, for Settings > Network to
// suggest trusting it.
func realIP(gate *proxyGate) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer := peerAddr(r.RemoteAddr)
			addr := peer
			forwarded := r.Header.Values("X-Forwarded-For")
			if peer.IsValid() && gate.contains(peer) {
				addr = forwardedFor(forwarded, peer, gate.contains)
			}
			ctx := context.WithValue(r.Context(), clientAddrKey, addr)
			if peer.IsValid() && len(forwarded) > 0 {
				ctx = context.WithValue(ctx, forwarderKey, peer)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func peerAddr(remote string) netip.Addr {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

// forwardedFor walks the X-Forwarded-For entries from the nearest hop and
// returns the first that is not a trusted proxy. An entry that does not
// parse ends the walk at the last good hop.
func forwardedFor(values []string, peer netip.Addr, isTrusted func(netip.Addr) bool) netip.Addr {
	var hops []string
	for _, v := range values {
		hops = append(hops, strings.Split(v, ",")...)
	}
	addr := peer
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return addr
		}
		addr = a.Unmap()
		if !isTrusted(addr) {
			return addr
		}
	}
	return addr
}

// rate allows burst requests at once, then one every every.
type rate struct {
	burst int
	every time.Duration
}

// maxLimitKeys bounds the addresses a limiter remembers. Past it, once the
// addresses whose budget is full again are forgotten, a new address waits.
const maxLimitKeys = 10000

// limiter is a per-address rate limit (the generic cell rate algorithm):
// each address has a theoretical arrival time that moves forward by every
// with each request, and a request is allowed while that time is at most
// burst requests ahead of now.
type limiter struct {
	rate  rate
	clock func() time.Time
	mu    sync.Mutex
	tat   map[netip.Addr]time.Time
}

func newLimiter(r rate, clock func() time.Time) *limiter {
	return &limiter{rate: r, clock: clock, tat: map[netip.Addr]time.Time{}}
}

// allow takes one request from key's budget. When the budget is spent it
// returns false and how long until the next request is allowed.
func (l *limiter) allow(key netip.Addr) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	tat, known := l.tat[key]
	if !known && len(l.tat) >= maxLimitKeys {
		for k, t := range l.tat {
			if !t.After(now) {
				delete(l.tat, k)
			}
		}
		if len(l.tat) >= maxLimitKeys {
			return false, l.rate.every
		}
	}
	if tat.Before(now) {
		tat = now
	}
	next := tat.Add(l.rate.every)
	if wait := next.Add(-time.Duration(l.rate.burst) * l.rate.every).Sub(now); wait > 0 {
		return false, wait
	}
	l.tat[key] = next
	return true, 0
}

// limitKey is the address a budget belongs to. An IPv6 client usually holds
// a whole /64, so it shares one budget.
func limitKey(a netip.Addr) netip.Addr {
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.Addr()
	}
	return a
}

// rateLimited is Huma middleware that answers 429 with Retry-After once the
// client's address has spent l's budget.
func rateLimited(api huma.API, l *limiter) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		ok, wait := l.allow(limitKey(clientAddr(ctx.Context())))
		if !ok {
			ctx.SetHeader("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			_ = huma.WriteErr(api, ctx, http.StatusTooManyRequests, "too many requests; try again later")
			return
		}
		next(ctx)
	}
}

// publicLimits are the public routes' limiters, shared by the operations
// that use them. Nil Limits gives no middleware.
type publicLimits struct {
	start, poll, webhook, demo *limiter
}

func newPublicLimits(d Deps) *publicLimits {
	if d.Limits == nil {
		return nil
	}
	return &publicLimits{
		start: newLimiter(signInStartRate, d.Clock), poll: newLimiter(signInPollRate, d.Clock),
		webhook: newLimiter(webhookRate, d.Clock), demo: newLimiter(demoSessionRate, d.Clock),
	}
}

func (p *publicLimits) middlewares(api huma.API, l func(*publicLimits) *limiter) huma.Middlewares {
	if p == nil {
		return nil
	}
	return huma.Middlewares{rateLimited(api, l(p))}
}

// bodyDeadline bounds reading the request body. The deadline is on the
// connection, so it uses the wall clock; it is lifted once the body has
// been read, since a read deadline that passes while the handler runs would
// cancel the request. A request without a body gets none.
func bodyDeadline(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil && r.Body != http.NoBody {
				rc := http.NewResponseController(w)
				if rc.SetReadDeadline(time.Now().Add(timeout)) == nil {
					r.Body = &deadlineBody{ReadCloser: r.Body, lift: func() { _ = rc.SetReadDeadline(time.Time{}) }}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

type deadlineBody struct {
	io.ReadCloser
	once sync.Once
	lift func()
}

func (b *deadlineBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.once.Do(b.lift)
	}
	return n, err
}

func (b *deadlineBody) Close() error {
	b.once.Do(b.lift)
	return b.ReadCloser.Close()
}
