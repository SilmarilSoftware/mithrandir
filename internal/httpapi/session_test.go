package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

const testOrigin = "https://mithrandir.example"

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

// counter is a deterministic random source: every byte read is the next
// value of a counter, so tokens and nonces differ but repeat across runs.
type counter struct {
	mu sync.Mutex
	n  byte
}

func (c *counter) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range p {
		c.n++
		p[i] = c.n
	}
	return len(p), nil
}

// distinct is a deterministic random source that never repeats a 32-byte
// block, for a test that makes more tokens than counter's cycle allows.
type distinct struct {
	mu sync.Mutex
	n  uint64
}

func (d *distinct) Read(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := 0; i < len(p); i += sha256.Size {
		d.n++
		h := sha256.Sum256(binary.BigEndian.AppendUint64(nil, d.n))
		copy(p[i:], h[:])
	}
	return len(p), nil
}

type authEnv struct {
	srv        *httptest.Server
	st         *store.Store
	sessions   *auth.Sessions
	tokens     *auth.AgentTokens
	events     *events.Broker
	plex       *fakeplex.Fake
	plexURL    string
	sealer     *seal.Sealer
	catalog    *catalog.Service
	webhook    *catalog.Webhook
	posters    *catalog.Posters
	outputs    *outputs.Service
	categorize *categorize.Service
	index      *index.Service
	// aiSettings are the model settings; a demo test fixes them.
	aiSettings *ai.Settings
	// plexTransport carries the outputs service's requests to the fake
	// Plex; a test may wrap it to fail a request.
	plexTransport http.RoundTripper
	// origin is the server's public origin; cookies are its cookie names.
	origin  string
	cookies auth.Cookies
	mu      sync.Mutex
	now     time.Time
	// queries counts the store's statements outside transactions.
	queries atomic.Int64
}

func (e *authEnv) clock() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }

func (e *authEnv) advance(d time.Duration) { e.mu.Lock(); e.now = e.now.Add(d); e.mu.Unlock() }

// newAuthEnv serves the API with a real store, a fixed clock and a test-only
// admin route at GET /api/v1/test/admin.
func newAuthEnv(t *testing.T, publicOrigin string) *authEnv {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	return newAuthEnvWith(t, publicOrigin, fx)
}

// newAuthEnvWith is newAuthEnv with the fake Plex serving fx.
func newAuthEnvWith(t *testing.T, publicOrigin string, fx fakeplex.Fixture) *authEnv {
	t.Helper()
	return newAuthEnvDeps(t, publicOrigin, fx, nil)
}

// newAuthEnvDeps is newAuthEnvWith with deps, when set, adjusting the HTTP
// layer's dependencies before the server starts.
func newAuthEnvDeps(t *testing.T, publicOrigin string, fx fakeplex.Fixture, deps func(*Deps)) *authEnv {
	t.Helper()
	e := &authEnv{now: t0, origin: publicOrigin, cookies: auth.NewCookies(publicOrigin)}
	n := 0
	var idMu sync.Mutex
	newID := func() string { idMu.Lock(); defer idMu.Unlock(); n++; return fmt.Sprintf("id-%03d", n) }

	st := storetest.Open(t, filepath.Join(t.TempDir(), "m.db"), store.Options{
		Clock: e.clock, NewID: newID, OnQuery: func() { e.queries.Add(1) },
	})
	rnd := &counter{}
	sealer, err := seal.New(make([]byte, seal.KeySize), rnd)
	if err != nil {
		t.Fatal(err)
	}
	e.st, e.sealer = st, sealer
	e.sessions = &auth.Sessions{Store: st, Sealer: sealer, Clock: e.clock, NewID: newID, Random: rnd}
	e.tokens = &auth.AgentTokens{Store: st, Clock: e.clock, Random: &distinct{}}
	e.events = events.NewBroker()
	e.plex = fakeplex.New(fx, fakeplex.Options{})
	plexSrv := httptest.NewServer(e.plex)
	t.Cleanup(plexSrv.Close)
	e.plexURL = plexSrv.URL
	identity := plex.Identity{ClientIdentifier: "test-client", Product: "Mithrandir"}
	tv, err := plex.NewTVClient(plexSrv.URL, identity, plexSrv.Client())
	if err != nil {
		t.Fatal(err)
	}

	newPMS := func(baseURL, token string) (*plex.PMSClient, error) {
		return plex.NewPMSClient(baseURL, token, identity, plexSrv.Client())
	}
	// Categorization is only queued here; its job runs in its own package's tests.
	e.categorize = &categorize.Service{Store: st, Model: func(context.Context) (ai.Model, error) {
		return nil, errors.New("no model in API tests")
	}}
	e.index = &index.Service{Store: st, Clock: e.clock}
	e.catalog = &catalog.Service{Store: st, Sealer: sealer, NewPMS: catalog.Client(newPMS), AfterSync: e.categorize.AfterSync}
	e.webhook = &catalog.Webhook{
		Store: st, Sealer: sealer, Catalog: e.catalog, Random: rnd,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	e.plexTransport = plexSrv.Client().Transport
	e.posters = &catalog.Posters{Sealer: sealer, NewPMS: newPMS}
	conns := &connections.Service{TV: tv, Sealer: sealer, Clock: e.clock, NewID: newID, NewPMS: newPMS}
	e.outputs = &outputs.Service{
		Store: st, Sealer: sealer, Connections: conns,
		NewPMS: func(baseURL, token string) (*plex.PMSClient, error) {
			rt := roundTripFunc(func(r *http.Request) (*http.Response, error) { return e.plexTransport.RoundTrip(r) })
			return plex.NewPMSClient(baseURL, token, identity, &http.Client{Transport: rt})
		},
	}
	signIn := &auth.PlexSignIn{
		Store: st, Sealer: sealer, Sessions: e.sessions, TV: tv, Identity: identity,
		Clock: e.clock, NewID: newID, Random: rnd,
		// As in the app: a public URL already pins the origin.
		ClaimFromAnyHost: publicOrigin != "",
	}
	e.aiSettings = &ai.Settings{Sealer: sealer, NewID: newID, Usage: st, Clock: e.clock}
	d := Deps{
		Ready:        func(context.Context) error { return nil },
		NewID:        newID,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sessions:     e.sessions,
		AgentTokens:  e.tokens,
		Events:       e.events,
		PublicOrigin: publicOrigin,
		Clock:        e.clock,
		Random:       rnd,
		PlexSignIn:   signIn,
		Connections:  conns,
		Catalog:      e.catalog,
		PlexWebhook:  e.webhook,
		Posters:      e.posters,
		Outputs:      e.outputs,
		Categorize:   e.categorize,
		Index:        e.index,
		AISettings:   e.aiSettings,
		// Chat turns are only queued here; the job runs in its own package's tests.
		Chat: &chat.Service{Store: st, Model: func(context.Context) (ai.Model, error) {
			return nil, errors.New("no model in API tests")
		}},
	}
	if deps != nil {
		deps(&d)
	}
	r, g := build(d)
	huma.Register(g.admin, huma.Operation{Method: http.MethodGet, Path: "/api/v1/test/admin"},
		func(context.Context, *struct{}) (*struct{}, error) { return &struct{}{}, nil })
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

// signIn creates a user and starts a session for them.
func (e *authEnv) signIn(t *testing.T, plexUUID string, role store.Role) auth.Started {
	t.Helper()
	ctx := context.Background()
	u, err := e.st.CreateUser(ctx, store.NewUser{PlexUUID: plexUUID, Username: plexUUID, Role: role})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := e.st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	s, err := e.sessions.Start(ctx, tn)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return s
}

type req struct {
	method, path, token, origin, csrf string
	// body, when set, is sent as JSON.
	body string
	// forwardedFor, when set, is sent as X-Forwarded-For.
	forwardedFor string
}

type result struct {
	StatusCode int
	cookies    []*http.Cookie
}

func (r result) Cookies() []*http.Cookie { return r.cookies }

func (e *authEnv) do(t *testing.T, rq req) (result, map[string]any) {
	t.Helper()
	r, err := http.NewRequest(rq.method, e.srv.URL+rq.path, strings.NewReader(rq.body))
	if err != nil {
		t.Fatal(err)
	}
	if rq.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if rq.token != "" {
		r.AddCookie(&http.Cookie{Name: e.cookies.SessionName(), Value: rq.token})
	}
	if rq.origin != "" {
		r.Header.Set("Origin", rq.origin)
	}
	if rq.csrf != "" {
		r.Header.Set(auth.CSRFHeader, rq.csrf)
	}
	if rq.forwardedFor != "" {
		r.Header.Set("X-Forwarded-For", rq.forwardedFor)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return result{StatusCode: resp.StatusCode, cookies: resp.Cookies()}, body
}

func (e *authEnv) status(t *testing.T, rq req) int {
	t.Helper()
	resp, _ := e.do(t, rq)
	return resp.StatusCode
}

func TestSessionEndpoint(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	s := e.signIn(t, "plex-a", store.RoleMember)

	for _, tok := range []string{"", "not-a-session"} {
		if got := e.status(t, req{method: "GET", path: "/api/v1/auth/session", token: tok}); got != http.StatusUnauthorized {
			t.Errorf("GET session with token %q = %d, want 401", tok, got)
		}
	}
	resp, body := e.do(t, req{method: "GET", path: "/api/v1/auth/session", token: s.Token})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET session = %d %v", resp.StatusCode, body)
	}
	user, _ := body["user"].(map[string]any)
	if body["csrfToken"] != s.CSRFToken || user["role"] != "member" || user["username"] != "plex-a" {
		t.Errorf("GET session body = %v", body)
	}
}

func TestSessionExpiry(t *testing.T) {
	t.Parallel()
	get := func(token string) req { return req{method: "GET", path: "/api/v1/auth/session", token: token} }

	t.Run("idle", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		s := e.signIn(t, "plex-a", store.RoleMember)
		e.advance(auth.IdleTimeout - time.Millisecond)
		if got := e.status(t, get(s.Token)); got != http.StatusOK {
			t.Fatalf("just before idle expiry = %d, want 200", got)
		}
		// That request moved the idle expiry forward.
		e.advance(auth.IdleTimeout - time.Millisecond)
		if got := e.status(t, get(s.Token)); got != http.StatusOK {
			t.Fatalf("after activity extended the session = %d, want 200", got)
		}
		e.advance(auth.IdleTimeout)
		if got := e.status(t, get(s.Token)); got != http.StatusUnauthorized {
			t.Errorf("after %v idle = %d, want 401", auth.IdleTimeout, got)
		}
	})

	t.Run("absolute", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		s := e.signIn(t, "plex-a", store.RoleMember)
		step := 7 * 24 * time.Hour
		for elapsed := step; elapsed < auth.AbsoluteTimeout; elapsed += step {
			e.advance(step)
			if got := e.status(t, get(s.Token)); got != http.StatusOK {
				t.Fatalf("active session at %v = %d, want 200", elapsed, got)
			}
		}
		e.advance(step)
		if got := e.status(t, get(s.Token)); got != http.StatusUnauthorized {
			t.Errorf("active session past %v = %d, want 401", auth.AbsoluteTimeout, got)
		}
	})

	t.Run("disabled user", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		s := e.signIn(t, "plex-a", store.RoleMember)
		if err := e.st.DisableUser(context.Background(), s.Session.UserID); err != nil {
			t.Fatal(err)
		}
		if got := e.status(t, get(s.Token)); got != http.StatusUnauthorized {
			t.Errorf("disabled user's session = %d, want 401", got)
		}
	})
}

func TestUnsafeRequestsNeedCSRFAndOrigin(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	s := e.signIn(t, "plex-a", store.RoleMember)

	tests := []struct {
		name         string
		origin, csrf string
	}{
		{"no CSRF token", testOrigin, ""},
		{"wrong CSRF token", testOrigin, s.CSRFToken + "x"},
		{"another session's CSRF token", testOrigin, e.signIn(t, "plex-b", store.RoleMember).CSRFToken},
		{"no Origin", "", s.CSRFToken},
		{"foreign Origin", "https://evil.example", s.CSRFToken},
		{"other scheme", "http://mithrandir.example", s.CSRFToken},
		{"other port", "https://mithrandir.example:8443", s.CSRFToken},
		{"subdomain", "https://a.mithrandir.example", s.CSRFToken},
		{"opaque Origin", "null", s.CSRFToken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := e.do(t, req{method: "POST", path: "/api/v1/auth/logout", token: s.Token, origin: tt.origin, csrf: tt.csrf})
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("POST logout = %d %v, want 403", resp.StatusCode, body)
			}
		})
	}
	if got := e.status(t, req{method: "GET", path: "/api/v1/auth/session", token: s.Token}); got != http.StatusOK {
		t.Errorf("session after refused logouts = %d, want 200 (still live)", got)
	}
}

func TestLogout(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	s := e.signIn(t, "plex-a", store.RoleMember)
	other := e.signIn(t, "plex-b", store.RoleMember)

	if got := e.status(t, req{method: "POST", path: "/api/v1/auth/logout", origin: testOrigin}); got != http.StatusUnauthorized {
		t.Errorf("logout without a session = %d, want 401", got)
	}
	resp, _ := e.do(t, req{method: "POST", path: "/api/v1/auth/logout", token: s.Token, origin: testOrigin, csrf: s.CSRFToken})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout = %d, want 204", resp.StatusCode)
	}
	var cleared *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == e.cookies.SessionName() {
			cleared = c
		}
	}
	if cleared == nil || cleared.MaxAge >= 0 || cleared.Value != "" || !cleared.HttpOnly || !cleared.Secure {
		t.Errorf("logout cookie = %+v, want an expired HttpOnly Secure %s", cleared, e.cookies.SessionName())
	}
	if got := e.status(t, req{method: "GET", path: "/api/v1/auth/session", token: s.Token}); got != http.StatusUnauthorized {
		t.Errorf("session after logout = %d, want 401", got)
	}
	if got := e.status(t, req{method: "GET", path: "/api/v1/auth/session", token: other.Token}); got != http.StatusOK {
		t.Errorf("another user's session after logout = %d, want 200", got)
	}
}

func TestAdminGroup(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	member := e.signIn(t, "plex-m", store.RoleMember)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)

	tests := []struct {
		name, token string
		want        int
	}{
		{"signed out", "", http.StatusUnauthorized},
		{"member", member.Token, http.StatusNotFound},
		{"admin", admin.Token, http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := e.status(t, req{method: "GET", path: "/api/v1/test/admin", token: tt.token}); got != tt.want {
				t.Errorf("GET admin route = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestDemoOriginIsTheRequestHost(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, "")
	s := e.signIn(t, "plex-a", store.RoleMember)
	if got := e.status(t, req{method: "POST", path: "/api/v1/auth/logout", token: s.Token, origin: "https://elsewhere.example", csrf: s.CSRFToken}); got != http.StatusForbidden {
		t.Errorf("logout from another host = %d, want 403", got)
	}
	own := e.srv.URL
	if got := e.status(t, req{method: "POST", path: "/api/v1/auth/logout", token: s.Token, origin: own, csrf: s.CSRFToken}); got != http.StatusNoContent {
		t.Errorf("logout from the server's own origin = %d, want 204", got)
	}
}
