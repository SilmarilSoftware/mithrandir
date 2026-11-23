package plex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

const fixturePath = "../../testdata/fakeplex/small.json"

var testIdentity = Identity{
	ClientIdentifier: "test-client-id",
	Product:          "Mithrandir",
	Version:          "v0.0.0-test",
	Platform:         "Linux",
	Device:           "Mithrandir server",
}

// headerRecorder wraps fakeplex and keeps the headers of every request.
type headerRecorder struct {
	next http.Handler
	mu   sync.Mutex
	seen []http.Header
}

func (h *headerRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.seen = append(h.seen, r.Header.Clone())
	h.mu.Unlock()
	h.next.ServeHTTP(w, r)
}

func (h *headerRecorder) headers() []http.Header {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]http.Header(nil), h.seen...)
}

type harness struct {
	fake   *fakeplex.Fake
	fx     fakeplex.Fixture
	rec    *headerRecorder
	client *TVClient
}

func newHarness(t *testing.T, edit func(*fakeplex.Fixture)) harness {
	t.Helper()
	fx, err := fakeplex.LoadFile(fixturePath)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if edit != nil {
		edit(&fx)
	}
	fake := fakeplex.New(fx, fakeplex.Options{})
	rec := &headerRecorder{next: fake}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	client, err := NewTVClient(srv.URL, testIdentity, srv.Client())
	if err != nil {
		t.Fatalf("NewTVClient: %v", err)
	}
	return harness{fake: fake, fx: fx, rec: rec, client: client}
}

func TestNewTVClientRejectsBadBaseURL(t *testing.T) {
	for _, raw := range []string{"", "plex.tv", "ftp://plex.tv", "https://", "://bad"} {
		if _, err := NewTVClient(raw, testIdentity, nil); err == nil {
			t.Errorf("NewTVClient(%q) succeeded, want an error", raw)
		}
	}
	if _, err := NewTVClient(DefaultTVURL, testIdentity, nil); err != nil {
		t.Errorf("NewTVClient(DefaultTVURL): %v", err)
	}
}

func TestPINFlow(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()

	pin, err := h.client.CreatePIN(ctx)
	if err != nil {
		t.Fatalf("CreatePIN: %v", err)
	}
	if pin.ID == 0 || pin.Code == "" || pin.AuthToken != "" {
		t.Fatalf("CreatePIN = %+v, want an unsigned PIN with id and code", pin)
	}

	got, err := h.client.CheckPIN(ctx, pin.ID, pin.Code)
	if err != nil {
		t.Fatalf("CheckPIN before sign-in: %v", err)
	}
	if got.AuthToken != "" {
		t.Fatalf("CheckPIN before sign-in has token %q", got.AuthToken)
	}

	if err := h.fake.AuthorizePIN(pin.ID); err != nil {
		t.Fatal(err)
	}
	got, err = h.client.CheckPIN(ctx, pin.ID, pin.Code)
	if err != nil {
		t.Fatalf("CheckPIN after sign-in: %v", err)
	}
	if got.AuthToken != h.fx.User.AuthToken {
		t.Errorf("CheckPIN token = %q, want the account token", got.AuthToken)
	}

	_, err = h.client.CheckPIN(ctx, pin.ID, "WRONG")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusNotFound {
		t.Errorf("CheckPIN with wrong code: err = %v, want a 404 StatusError", err)
	}
}

func TestUser(t *testing.T) {
	h := newHarness(t, nil)
	u, err := h.client.User(context.Background(), h.fx.User.AuthToken)
	if err != nil {
		t.Fatalf("User: %v", err)
	}
	want := User{ID: h.fx.User.ID, UUID: h.fx.User.UUID, Username: h.fx.User.Username, Title: h.fx.User.Title}
	if u != want {
		t.Errorf("User = %+v, want %+v", u, want)
	}
}

func TestResources(t *testing.T) {
	tests := []struct {
		name  string
		owned bool
	}{
		{"owned server", true},
		{"shared server", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, func(fx *fakeplex.Fixture) { fx.Server.Owned = tt.owned })
			servers, err := h.client.Resources(context.Background(), h.fx.User.AuthToken)
			if err != nil {
				t.Fatalf("Resources: %v", err)
			}
			if want := 1 + len(h.fx.SharedServers); len(servers) != want {
				t.Fatalf("Resources returned %d servers, want %d", len(servers), want)
			}
			s := servers[0]
			if s.Name != h.fx.Server.Name || s.ClientIdentifier != h.fx.Server.MachineIdentifier ||
				s.AccessToken != h.fx.Server.AccessToken || s.Owned != tt.owned || s.ProductVersion != h.fx.Server.Version {
				t.Errorf("server = %+v, want fixture server with owned=%v", s, tt.owned)
			}
			if len(s.Connections) != 1 || s.Connections[0].URI == "" || !s.Connections[0].Local || s.Connections[0].Relay {
				t.Errorf("connections = %+v, want one local direct connection", s.Connections)
			}
		})
	}
}

func TestEveryCallSendsClientHeaders(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	token := h.fx.User.AuthToken

	pin, err := h.client.CreatePIN(ctx)
	if err != nil {
		t.Fatal(err)
	}
	calls := []func() error{
		func() error { _, err := h.client.CheckPIN(ctx, pin.ID, pin.Code); return err },
		func() error { _, err := h.client.User(ctx, token); return err },
		func() error { _, err := h.client.Resources(ctx, token); return err },
	}
	for _, call := range calls {
		if err := call(); err != nil {
			t.Fatal(err)
		}
	}

	want := map[string]string{
		"X-Plex-Client-Identifier": testIdentity.ClientIdentifier,
		"X-Plex-Product":           testIdentity.Product,
		"X-Plex-Version":           testIdentity.Version,
		"X-Plex-Platform":          testIdentity.Platform,
		"X-Plex-Device":            testIdentity.Device,
		"Accept":                   "application/json",
	}
	seen := h.rec.headers()
	if len(seen) != 4 {
		t.Fatalf("recorded %d requests, want 4", len(seen))
	}
	for i, hdr := range seen {
		for k, v := range want {
			if got := hdr.Get(k); got != v {
				t.Errorf("request %d: %s = %q, want %q", i, k, got, v)
			}
		}
	}
}

func TestFailureModes(t *testing.T) {
	type call struct {
		route string
		do    func(context.Context, *TVClient, string) error
	}
	calls := []call{
		{"POST /api/v2/pins", func(ctx context.Context, c *TVClient, _ string) error { _, err := c.CreatePIN(ctx); return err }},
		{"GET /api/v2/pins/{id}", func(ctx context.Context, c *TVClient, _ string) error {
			_, err := c.CheckPIN(ctx, 1, "FAKEPIN0001")
			return err
		}},
		{"GET /api/v2/user", func(ctx context.Context, c *TVClient, tok string) error { _, err := c.User(ctx, tok); return err }},
		{"GET /api/v2/resources", func(ctx context.Context, c *TVClient, tok string) error {
			_, err := c.Resources(ctx, tok)
			return err
		}},
	}
	failures := []struct {
		name    string
		failure fakeplex.Failure
		want    error
		code    int
	}{
		{"401", fakeplex.Unauthorized, ErrUnauthorized, http.StatusUnauthorized},
		{"503", fakeplex.Unavailable, ErrUnavailable, http.StatusServiceUnavailable},
	}
	for _, c := range calls {
		for _, f := range failures {
			t.Run(c.route+" "+f.name, func(t *testing.T) {
				h := newHarness(t, nil)
				h.fake.Fail(c.route, f.failure)
				err := c.do(context.Background(), h.client, h.fx.User.AuthToken)
				if !errors.Is(err, f.want) {
					t.Fatalf("err = %v, want %v", err, f.want)
				}
				var se *StatusError
				if !errors.As(err, &se) || se.Code != f.code {
					t.Errorf("err = %v, want StatusError %d", err, f.code)
				}
			})
		}
	}
}

func TestWrongTokenIsUnauthorized(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	if _, err := h.client.User(ctx, "stale"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("User with stale token: err = %v, want ErrUnauthorized", err)
	}
	if _, err := h.client.Resources(ctx, "stale"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("Resources with stale token: err = %v, want ErrUnauthorized", err)
	}
}

func TestErrorsNeverContainTokens(t *testing.T) {
	h := newHarness(t, nil)
	h.fake.Fail("GET /api/v2/resources", fakeplex.Unavailable)
	_, err := h.client.Resources(context.Background(), h.fx.User.AuthToken)
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), h.fx.User.AuthToken) {
		t.Errorf("error text leaks the token: %q", err)
	}
}
