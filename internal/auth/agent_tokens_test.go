package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

// steps is a deterministic random source: each byte read is the next value
// of a counter.
type steps struct {
	mu sync.Mutex
	n  byte
}

func (s *steps) Read(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range p {
		s.n++
		p[i] = s.n
	}
	return len(p), nil
}

type tokenEnv struct {
	st     *store.Store
	tokens *AgentTokens
	mu     sync.Mutex
	now    time.Time
}

func (e *tokenEnv) clock() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }

func (e *tokenEnv) advance(d time.Duration) { e.mu.Lock(); e.now = e.now.Add(d); e.mu.Unlock() }

func newTokenEnv(t *testing.T) *tokenEnv {
	t.Helper()
	e := &tokenEnv{now: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	e.st = storetest.Open(t, filepath.Join(t.TempDir(), "m.db"), store.Options{Clock: e.clock})
	e.tokens = &AgentTokens{Store: e.st, Clock: e.clock, Random: &steps{}}
	return e
}

func (e *tokenEnv) user(t *testing.T, plexUUID string, role store.Role) (store.User, *store.Tenant) {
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
	if err := tn.SavePlexCredential(ctx, store.PlexCredential{AccountTokenSealed: []byte("sealed"), VerifiedAt: e.clock()}); err != nil {
		t.Fatal(err)
	}
	return u, tn
}

func TestAgentTokensAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newTokenEnv(t)
	_, admin := e.user(t, "plex-a", store.RoleAdmin)
	member, tn := e.user(t, "plex-b", store.RoleMember)

	made, err := e.tokens.Create(ctx, tn, "  Claude Code  ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(made.Token, AgentTokenPrefix) || len(made.Token) != len(AgentTokenPrefix)+43 {
		t.Errorf("token = %q, want %s and 32 random bytes", made.Token, AgentTokenPrefix)
	}
	if made.AgentToken.Name != "Claude Code" || made.AgentToken.UserID != member.ID {
		t.Errorf("AgentToken = %+v", made.AgentToken)
	}
	e.advance(time.Second)
	other, err := e.tokens.Create(ctx, tn, "Cursor")
	if err != nil || other.Token == made.Token {
		t.Fatalf("second token = %q, %v; want a different one", other.Token, err)
	}

	p, err := e.tokens.Authenticate(ctx, made.Token)
	if err != nil {
		t.Fatal(err)
	}
	if p.User.ID != member.ID || p.Tenant.UserID() != member.ID || p.AgentTokenID != made.AgentToken.ID ||
		p.SessionID != "" || p.CSRFToken != "" || p.ValidCSRF("") {
		t.Errorf("principal = %+v, want the member, the token and no session or CSRF token", p)
	}
	list, err := tn.AgentTokens(ctx)
	if err != nil || len(list) != 2 || !list[1].LastUsedAt.Equal(e.clock()) {
		t.Fatalf("AgentTokens after use = %+v, %v; want the token marked used now", list, err)
	}
	// A use within the minute writes nothing; a later one moves it on.
	e.advance(30 * time.Second)
	if _, err := e.tokens.Authenticate(ctx, made.Token); err != nil {
		t.Fatal(err)
	}
	if list, _ := tn.AgentTokens(ctx); !list[1].LastUsedAt.Equal(e.clock().Add(-30 * time.Second)) {
		t.Errorf("LastUsedAt within a minute = %v, want unchanged", list[1].LastUsedAt)
	}
	e.advance(time.Minute)
	if _, err := e.tokens.Authenticate(ctx, made.Token); err != nil {
		t.Fatal(err)
	}
	if list, _ := tn.AgentTokens(ctx); !list[1].LastUsedAt.Equal(e.clock()) {
		t.Errorf("LastUsedAt a minute later = %v, want now", list[1].LastUsedAt)
	}

	for _, bad := range []string{"", "nope", AgentTokenPrefix, AgentTokenPrefix + "unknown", strings.TrimPrefix(made.Token, AgentTokenPrefix)} {
		if _, err := e.tokens.Authenticate(ctx, bad); !errors.Is(err, ErrNoAgentToken) {
			t.Errorf("Authenticate(%q) = %v, want ErrNoAgentToken", bad, err)
		}
	}

	// Revoked: gone.
	if err := tn.DeleteAgentToken(ctx, other.AgentToken.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tokens.Authenticate(ctx, other.Token); !errors.Is(err, ErrNoAgentToken) {
		t.Errorf("a revoked token = %v, want ErrNoAgentToken", err)
	}
	// Disabled user: every token stops.
	a, err := admin.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DisableUser(ctx, member.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tokens.Authenticate(ctx, made.Token); !errors.Is(err, ErrNoAgentToken) {
		t.Errorf("a disabled user's token = %v, want ErrNoAgentToken", err)
	}
}

func TestRequireAgentToken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newTokenEnv(t)
	member, tn := e.user(t, "plex-b", store.RoleMember)
	made, err := e.tokens.Create(ctx, tn, "Claude Code")
	if err != nil {
		t.Fatal(err)
	}
	var seen Principal
	h := RequireAgentToken(func() *AgentTokens { return e.tokens }, slog.New(slog.NewTextHandler(io.Discard, nil)))(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen, _ = PrincipalFrom(r.Context())
			w.WriteHeader(http.StatusNoContent)
		}))

	tests := []struct {
		name, header string
		want         int
	}{
		{"bearer", "Bearer " + made.Token, http.StatusNoContent},
		{"scheme in any case", "bearer " + made.Token, http.StatusNoContent},
		{"none", "", http.StatusUnauthorized},
		{"basic", "Basic " + made.Token, http.StatusUnauthorized},
		{"no scheme", made.Token, http.StatusUnauthorized},
		{"unknown", "Bearer " + AgentTokenPrefix + "unknown", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen = Principal{}
			r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			if tt.header != "" {
				r.Header.Set("Authorization", tt.header)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d", w.Code, tt.want)
			}
			if tt.want != http.StatusUnauthorized {
				if seen.User.ID != member.ID {
					t.Errorf("principal = %+v, want the member", seen)
				}
				return
			}
			if got := w.Header().Get("WWW-Authenticate"); got != `Bearer realm="mithrandir"` {
				t.Errorf("WWW-Authenticate = %q", got)
			}
			var body struct{ Status int }
			if err := json.NewDecoder(w.Body).Decode(&body); err != nil || body.Status != http.StatusUnauthorized {
				t.Errorf("body = %+v, %v; want a 401 problem", body, err)
			}
		})
	}

	// A session cookie is not an agent token.
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.AddCookie(&http.Cookie{Name: CookieName, Value: made.Token})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("token as a cookie = %d, want 401", w.Code)
	}
}

func TestAgentTokensFailWithTheStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newTokenEnv(t)
	_, tn := e.user(t, "plex-b", store.RoleMember)
	made, err := e.tokens.Create(ctx, tn, "Claude Code")
	if err != nil {
		t.Fatal(err)
	}
	h := RequireAgentToken(func() *AgentTokens { return e.tokens }, slog.New(slog.NewTextHandler(io.Discard, nil)))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	restore := storetest.BreakTable(t, e.st, "agent_tokens")
	if _, err := e.tokens.Create(ctx, tn, "Cursor"); err == nil {
		t.Error("Create with a broken table succeeded")
	}
	if _, err := e.tokens.Authenticate(ctx, made.Token); err == nil || errors.Is(err, ErrNoAgentToken) {
		t.Errorf("Authenticate with a broken table = %v, want a store error", err)
	}
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+made.Token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status with a broken table = %d, want 500", w.Code)
	}
	restore()

	broken := &AgentTokens{Store: e.st, Clock: e.clock, Random: failingReader{}}
	if _, err := broken.Create(ctx, tn, "Cursor"); err == nil {
		t.Error("Create without randomness succeeded")
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("no randomness") }
