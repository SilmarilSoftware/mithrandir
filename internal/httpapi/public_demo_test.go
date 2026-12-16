package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

const demoPrompt = "Find me some Christmas movies"

// newPublicDemo is the public demo, set up as the app sets it up: its owner
// signed in, connected and synced before any visitor arrives. edit, if set,
// changes the demo before it serves.
func newPublicDemo(t *testing.T, edit ...func(*PublicDemo)) (*authEnv, reviewer, *PublicDemo) {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	var deps Deps
	e := newAuthEnvDeps(t, testOrigin, fx, func(d *Deps) { deps = *d })
	owner := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	demo := &PublicDemo{OwnerID: owner.tn.UserID(), ResetsAt: t0.Add(time.Hour), Prompts: []string{demoPrompt}, FilmPrompt: "More like this"}
	for _, f := range edit {
		f(demo)
	}
	deps.PublicDemo = demo
	e.srv = httptest.NewServer(New(deps))
	t.Cleanup(e.srv.Close)
	return e, owner, demo
}

func TestPublicDemoSignsVisitorsInAsItsOwner(t *testing.T) {
	t.Parallel()
	e, _, demo := newPublicDemo(t)

	resp, _ := e.do(t, req{method: http.MethodPost, path: "/api/v1/auth/demo", origin: testOrigin})
	i := slices.IndexFunc(resp.cookies, func(c *http.Cookie) bool { return c.Name == e.cookies.SessionName() && c.Value != "" })
	if resp.StatusCode != http.StatusNoContent || i < 0 {
		t.Fatalf("demo sign-in = %d with cookies %v, want 204 and a session", resp.StatusCode, resp.cookies)
	}
	_, session := e.do(t, req{method: http.MethodGet, path: "/api/v1/auth/session", token: resp.cookies[i].Value})
	user, _ := session["user"].(map[string]any)
	got, _ := json.Marshal(session["demo"])
	if user["id"] != demo.OwnerID || string(got) != `{"prompts":["`+demoPrompt+`"],"resetsAt":"2026-11-23T11:00:00Z"}` {
		t.Errorf("visitor's session = %v, want the owner's with the demo's prompts", session)
	}
	if _, setup := e.do(t, req{method: http.MethodGet, path: "/api/v1/setup"}); setup["publicDemo"] != true {
		t.Errorf("setup = %v, want publicDemo", setup)
	}
}

func TestDemoSignInFailsWithoutItsOwner(t *testing.T) {
	t.Parallel()
	e, _, _ := newPublicDemo(t, func(d *PublicDemo) { d.OwnerID = "gone" })
	if resp, _ := e.do(t, req{method: http.MethodPost, path: "/api/v1/auth/demo", origin: testOrigin}); resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("demo sign-in = %d, want 500", resp.StatusCode)
	}
}

func TestDemoSignInIsOnlyOnThePublicDemo(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	if resp, _ := e.do(t, req{method: http.MethodPost, path: "/api/v1/auth/demo", origin: testOrigin}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("demo sign-in = %d, want 404", resp.StatusCode)
	}
	s := e.signInWithPlex(t, "plex-a")
	if _, session := e.do(t, req{method: http.MethodGet, path: "/api/v1/auth/session", token: s.Token}); session["demo"] != nil {
		t.Errorf("session = %v, want no demo", session)
	}
	if _, setup := e.do(t, req{method: http.MethodGet, path: "/api/v1/setup"}); setup["publicDemo"] != false {
		t.Errorf("setup = %v, want publicDemo false", setup)
	}
}

func TestPublicDemoRefusesWhatItKeepsTheSameForEveryone(t *testing.T) {
	t.Parallel()
	e, r, _ := newPublicDemo(t)
	_, conv := e.review(t, r.s, http.MethodPost, "/api/v1/libraries/"+r.libraryID+"/conversations", map[string]any{})
	messages := "/api/v1/conversations/" + conv["id"].(string) + "/messages"

	refused := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/v1/auth/logout", nil},
		{http.MethodDelete, "/api/v1/conversations/" + conv["id"].(string), nil},
		{http.MethodDelete, "/api/v1/proposals/" + r.collection, nil},
		{http.MethodPut, "/api/v1/admin/sync-settings", map[string]any{"intervalSeconds": 0}},
		{http.MethodPost, "/api/v1/admin/invitations", map[string]any{}},
		{http.MethodPost, "/api/v1/auth/plex/start", map[string]any{"kind": "login"}},
		{http.MethodPost, "/api/v1/webhooks/plex/secret", map[string]any{}},
		// Only the demo's questions, and only a proposal's films: no text a
		// visitor wrote reaches the next one.
		{http.MethodPost, messages, map[string]any{"text": "Heists?"}},
		{http.MethodPost, "/api/v1/libraries/" + r.libraryID + "/conversations", map[string]any{"title": "Mine now"}},
		{http.MethodPatch, "/api/v1/proposals/" + r.collection, map[string]any{"title": "Mine now"}},
		{http.MethodPatch, "/api/v1/proposals/" + r.collection, map[string]any{"explanation": "Mine now"}},
	}
	for _, tt := range refused {
		code, body := e.review(t, r.s, tt.method, tt.path, tt.body)
		if detail, _ := body["detail"].(string); code != http.StatusForbidden || !strings.HasPrefix(detail, "demo_mode: ") {
			t.Errorf("%s %s = %d %v, want 403 demo_mode", tt.method, tt.path, code, body)
		}
	}
	if p, err := r.tn.Proposal(t.Context(), r.collection); err != nil || p.Title != "A collection" {
		t.Errorf("proposal after refused changes = %+v, %v; want it unchanged", p, err)
	}

	// What shows Mithrandir working goes through.
	if code, body := e.review(t, r.s, http.MethodPatch, "/api/v1/proposals/"+r.collection, map[string]any{"itemIds": r.items[:1]}); code != http.StatusOK {
		t.Errorf("edit a proposal's films = %d %v, want 200", code, body)
	}
	if code, body := e.review(t, r.s, http.MethodPost, "/api/v1/proposals/"+r.playlist+"/state", map[string]any{"state": "rejected"}); code != http.StatusOK {
		t.Errorf("reject = %d %v, want 200", code, body)
	}
	// The demo's questions reach chat, which here has no model.
	for _, text := range []string{" " + demoPrompt + "\n", "More like this"} {
		if code, body := e.review(t, r.s, http.MethodPost, messages, map[string]any{"text": text}); code != http.StatusConflict {
			t.Errorf("send %q = %d %v, want chat's own 409", text, code, body)
		}
	}
}

// Every operation the demo allows exists: a renamed one would quietly turn
// into a refusal.
func TestDemoAllowsOnlyRealUnsafeOperations(t *testing.T) {
	t.Parallel()
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		} `json:"paths"`
	}
	raw, err := OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	unsafe := map[string]bool{}
	for _, ops := range doc.Paths {
		for method, op := range ops {
			unsafe[op.OperationID] = unsafeMethod(strings.ToUpper(method))
		}
	}
	for id := range demoAllowed {
		if !unsafe[id] {
			t.Errorf("demoAllowed names %q, which is not an unsafe operation", id)
		}
	}
}
