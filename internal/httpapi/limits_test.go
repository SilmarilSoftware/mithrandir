package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

// newLimitedEnv is newAuthEnv with the public route limits on, trusting
// the given proxies.
func newLimitedEnv(t *testing.T, limits Limits, trusted ...netip.Prefix) *authEnv {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	return newAuthEnvDeps(t, testOrigin, fx, func(d *Deps) {
		d.Limits = &limits
		d.TrustedProxies = trusted
	})
}

// posted is a public POST's status and Retry-After header.
type posted struct {
	StatusCode int
	retryAfter string
}

// post sends a public POST from the public origin, with forwardedFor as
// X-Forwarded-For when it is set.
func (e *authEnv) post(t *testing.T, path, body, forwardedFor string) posted {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, e.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", testOrigin)
	if forwardedFor != "" {
		r.Header.Set("X-Forwarded-For", forwardedFor)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return posted{StatusCode: resp.StatusCode, retryAfter: resp.Header.Get("Retry-After")}
}

const startLogin = `{"kind":"login"}`

func TestSignInStartIsRateLimitedPerAddress(t *testing.T) {
	t.Parallel()
	e := newLimitedEnv(t, Limits{})
	for i := range signInStartRate.burst {
		if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, ""); resp.StatusCode != http.StatusCreated {
			t.Fatalf("start %d = %d, want 201", i+1, resp.StatusCode)
		}
	}
	resp := e.post(t, "/api/v1/auth/plex/start", startLogin, "")
	if resp.StatusCode != http.StatusTooManyRequests || resp.retryAfter != "6" {
		t.Fatalf("start past the burst = %d Retry-After %q, want 429 after 6 seconds", resp.StatusCode, resp.retryAfter)
	}
	// Polling has its own budget, so a person waiting on Plex is not cut off.
	if resp := e.post(t, "/api/v1/auth/plex/poll", `{}`, ""); resp.StatusCode == http.StatusTooManyRequests {
		t.Errorf("poll after the start budget is spent = 429")
	}
	e.advance(signInStartRate.every)
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, ""); resp.StatusCode != http.StatusCreated {
		t.Errorf("start once the budget refills = %d, want 201", resp.StatusCode)
	}
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, ""); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("start right after = %d, want 429", resp.StatusCode)
	}
}

func TestPollAndSetupCheckShareARateLimit(t *testing.T) {
	t.Parallel()
	e := newLimitedEnv(t, Limits{})
	for i := range signInPollRate.burst {
		path, body := "/api/v1/auth/plex/poll", `{}`
		if i%2 == 1 {
			path, body = "/api/v1/setup/check", `{"capability":"nope"}`
		}
		if resp := e.post(t, path, body, ""); resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s %d = %d, want 404", path, i+1, resp.StatusCode)
		}
	}
	for _, path := range []string{"/api/v1/auth/plex/poll", "/api/v1/setup/check"} {
		if resp := e.post(t, path, `{"capability":"nope"}`, ""); resp.StatusCode != http.StatusTooManyRequests || resp.retryAfter != "1" {
			t.Errorf("%s past the burst = %d Retry-After %q, want 429 after 1 second", path, resp.StatusCode, resp.retryAfter)
		}
	}
}

func TestForwardedForCountsOnlyThroughTrustedProxies(t *testing.T) {
	t.Parallel()
	spend := func(e *authEnv, client string) {
		t.Helper()
		for range signInStartRate.burst {
			if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, client); resp.StatusCode != http.StatusCreated {
				t.Fatalf("start as %q = %d, want 201", client, resp.StatusCode)
			}
		}
	}

	// Behind a trusted proxy, each forwarded client has its own budget,
	// whatever it wrote in the header itself.
	e := newLimitedEnv(t, Limits{}, netip.MustParsePrefix("127.0.0.0/8"))
	spend(e, "198.51.100.9, 203.0.113.1")
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, "192.0.2.77, 203.0.113.1"); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("same client with a different spoofed hop = %d, want 429", resp.StatusCode)
	}
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, "203.0.113.2"); resp.StatusCode != http.StatusCreated {
		t.Errorf("another client behind the proxy = %d, want 201", resp.StatusCode)
	}

	// From a peer that is not a trusted proxy, the header is ignored.
	e = newLimitedEnv(t, Limits{})
	spend(e, "203.0.113.1")
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, "203.0.113.2"); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("untrusted peer claiming another client = %d, want 429", resp.StatusCode)
	}
}

func TestSignInsWaitingForApprovalAreCapped(t *testing.T) {
	t.Parallel()
	var live int64
	e := newLimitedEnv(t, Limits{LiveSignIns: func(context.Context) (int64, error) { return live, nil }})
	live = maxLiveSignIns - 1
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, ""); resp.StatusCode != http.StatusCreated {
		t.Fatalf("start below the cap = %d, want 201", resp.StatusCode)
	}
	live = maxLiveSignIns
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, ""); resp.StatusCode != http.StatusTooManyRequests || resp.retryAfter == "" {
		t.Errorf("start at the cap = %d Retry-After %q, want 429 with Retry-After", resp.StatusCode, resp.retryAfter)
	}
	if n, err := e.st.LiveAuthFlowCount(context.Background()); err != nil || n != 1 {
		t.Errorf("live auth flows = %d, %v, want only the one started below the cap", n, err)
	}
}

func TestForwardedFor(t *testing.T) {
	t.Parallel()
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	isTrusted := func(a netip.Addr) bool { return trusted[0].Contains(a) }
	peer := netip.MustParseAddr("10.0.0.1")
	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{"no header", nil, "10.0.0.1"},
		{"one client", []string{"203.0.113.1"}, "203.0.113.1"},
		{"spoofed entries before the proxy's", []string{"1.2.3.4, 203.0.113.1"}, "203.0.113.1"},
		{"chain of trusted proxies", []string{"203.0.113.1, 10.0.0.2", "10.0.0.3"}, "203.0.113.1"},
		{"garbage stops at the last good hop", []string{"203.0.113.1, nonsense, 10.0.0.2"}, "10.0.0.2"},
		{"mapped IPv4", []string{"::ffff:203.0.113.1"}, "203.0.113.1"},
		{"every hop trusted", []string{"10.0.0.5"}, "10.0.0.5"},
	}
	for _, tt := range tests {
		if got := forwardedFor(tt.values, peer, isTrusted); got.String() != tt.want {
			t.Errorf("%s: forwardedFor(%q) = %s, want %s", tt.name, tt.values, got, tt.want)
		}
	}
}

func TestParseTrustedProxies(t *testing.T) {
	t.Parallel()
	got, err := ParseTrustedProxies([]string{"10.0.0.1", "192.168.1.7/16", "fd00::1"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.0.0.1/32", "192.168.0.0/16", "fd00::1/128"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("ParseTrustedProxies = %v, want %v", got, want)
	}
	if _, err := ParseTrustedProxies([]string{"proxy.local"}); err == nil {
		t.Error("ParseTrustedProxies accepted a host name")
	}
}

func TestLimiterGroupsIPv6ByPrefixAndForgetsRefilledAddresses(t *testing.T) {
	t.Parallel()
	now := t0
	l := newLimiter(rate{burst: 1, every: time.Minute}, func() time.Time { return now })
	a := limitKey(netip.MustParseAddr("2001:db8:1:2::1"))
	b := limitKey(netip.MustParseAddr("2001:db8:1:2:ffff::9"))
	if ok, _ := l.allow(a); !ok {
		t.Fatal("first request refused")
	}
	if ok, wait := l.allow(b); ok || wait != time.Minute {
		t.Errorf("same /64 = %v, %v, want refused for a minute", ok, wait)
	}
	for i := range maxLimitKeys - 1 {
		l.allow(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}))
	}
	if ok, _ := l.allow(netip.MustParseAddr("192.0.2.1")); ok {
		t.Error("a new address past maxLimitKeys was allowed while every budget is spent")
	}
	now = now.Add(time.Minute)
	if ok, _ := l.allow(netip.MustParseAddr("192.0.2.1")); !ok {
		t.Error("a new address was refused after the old budgets refilled")
	}
	if len(l.tat) != 1 {
		t.Errorf("limiter remembers %d addresses, want 1 after forgetting the refilled ones", len(l.tat))
	}
}

func TestSlowBodiesHitTheReadDeadline(t *testing.T) {
	t.Parallel()
	readErr := make(chan error, 1)
	srv := httptest.NewServer(bodyDeadline(50 * time.Millisecond)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		readErr <- err
	})))
	t.Cleanup(srv.Close)
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// Promise 100 bytes, send 2, then stall.
	if _, err := fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\n{}"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-readErr:
		var ne net.Error
		if !errors.As(err, &ne) || !ne.Timeout() {
			t.Errorf("reading a stalled body = %v, want a timeout", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("reading a stalled body never timed out")
	}
}

// deadlineRecorder records the read deadlines a handler sets.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (d *deadlineRecorder) SetReadDeadline(t time.Time) error {
	d.deadlines = append(d.deadlines, t)
	return nil
}

func TestReadDeadlineCoversOnlyTheBody(t *testing.T) {
	t.Parallel()
	var during []time.Time
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	h := bodyDeadline(time.Hour)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			t.Error(err)
		}
		during = append(during, w.deadlines...)
	}))
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":1}`)))
	if len(during) != 2 || during[0].IsZero() || !during[1].IsZero() {
		t.Errorf("read deadlines = %v, want one set, then lifted once the body was read", during)
	}

	// A request without a body, such as the event stream, gets none.
	w = &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/events", nil))
	if len(w.deadlines) != 0 {
		t.Errorf("read deadlines on a GET = %v, want none", w.deadlines)
	}
}
