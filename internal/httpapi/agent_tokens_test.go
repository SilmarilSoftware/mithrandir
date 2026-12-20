package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestAgentTokensAPI(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	s := e.signIn(t, "plex-a", store.RoleMember)
	other := e.signIn(t, "plex-b", store.RoleMember)
	post := func(s auth.Started, body string) req {
		return req{method: "POST", path: "/api/v1/agent-tokens", token: s.Token, origin: testOrigin, csrf: s.CSRFToken, body: body}
	}
	list := func(s auth.Started) []any {
		t.Helper()
		resp, body := e.do(t, req{method: "GET", path: "/api/v1/agent-tokens", token: s.Token})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET agent-tokens = %d %v", resp.StatusCode, body)
		}
		tokens, _ := body["tokens"].([]any)
		return tokens
	}

	if got := list(s); len(got) != 0 {
		t.Fatalf("tokens before any = %v", got)
	}
	resp, body := e.do(t, post(s, `{"name": "Claude Code on laptop"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST agent-tokens = %d %v", resp.StatusCode, body)
	}
	token, _ := body["token"].(string)
	made, _ := body["agentToken"].(map[string]any)
	id, _ := made["id"].(string)
	if !strings.HasPrefix(token, auth.AgentTokenPrefix) || id == "" || made["name"] != "Claude Code on laptop" || made["lastUsedAt"] != nil {
		t.Fatalf("POST agent-tokens body = %v", body)
	}

	// Listing never shows the token again.
	got := list(s)
	if len(got) != 1 {
		t.Fatalf("tokens = %v, want one", got)
	}
	first, _ := got[0].(map[string]any)
	if first["id"] != id || first["token"] != nil || first["lastUsedAt"] != nil {
		t.Errorf("listed token = %v, want it without the token or a use", first)
	}
	// Using it shows when.
	if _, err := e.tokens.Authenticate(ctx, token); err != nil {
		t.Fatal(err)
	}
	first, _ = list(s)[0].(map[string]any)
	if first["lastUsedAt"] != t0.Format(time.RFC3339) {
		t.Errorf("lastUsedAt after a use = %v, want %s", first["lastUsedAt"], t0.Format(time.RFC3339))
	}

	// Another person sees none of it and cannot revoke it.
	if got := list(other); len(got) != 0 {
		t.Errorf("another person's tokens = %v, want none", got)
	}
	del := func(s auth.Started, id string) req {
		return req{method: "DELETE", path: "/api/v1/agent-tokens/" + id, token: s.Token, origin: testOrigin, csrf: s.CSRFToken}
	}
	if got := e.status(t, del(other, id)); got != http.StatusNotFound {
		t.Errorf("another person's DELETE = %d, want 404", got)
	}

	for _, bad := range []string{`{}`, `{"name": ""}`, `{"name": "   "}`, `{"name": "` + strings.Repeat("x", 81) + `"}`} {
		if got := e.status(t, post(s, bad)); got != http.StatusUnprocessableEntity {
			t.Errorf("POST %s = %d, want 422", bad, got)
		}
	}
	// A token is made only with the CSRF token.
	noCSRF := post(s, `{"name": "x"}`)
	noCSRF.csrf = ""
	if got := e.status(t, noCSRF); got != http.StatusForbidden {
		t.Errorf("POST without CSRF = %d, want 403", got)
	}

	if got := e.status(t, del(s, id)); got != http.StatusNoContent {
		t.Fatalf("DELETE = %d, want 204", got)
	}
	if _, err := e.tokens.Authenticate(ctx, token); !errors.Is(err, auth.ErrNoAgentToken) {
		t.Errorf("a revoked token = %v, want ErrNoAgentToken", err)
	}
	if got := e.status(t, del(s, id)); got != http.StatusNotFound {
		t.Errorf("DELETE again = %d, want 404", got)
	}
}

func TestAgentTokensAPICapsTokens(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	s := e.signIn(t, "plex-a", store.RoleMember)
	for i := range store.MaxAgentTokens {
		body := fmt.Sprintf(`{"name": "token %d"}`, i)
		if got := e.status(t, req{method: "POST", path: "/api/v1/agent-tokens", token: s.Token, origin: testOrigin, csrf: s.CSRFToken, body: body}); got != http.StatusCreated {
			t.Fatalf("token %d = %d", i, got)
		}
	}
	resp, body := e.do(t, req{method: "POST", path: "/api/v1/agent-tokens", token: s.Token, origin: testOrigin, csrf: s.CSRFToken, body: `{"name": "one more"}`})
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("token over the cap = %d %v, want 409", resp.StatusCode, body)
	}
}
