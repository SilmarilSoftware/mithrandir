package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/mcpserver"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// mcpEnv serves the API with the MCP endpoint. restart swaps in a new MCP
// server on the same store, as a restart of the app would.
type mcpEnv struct {
	*authEnv
	restart func()
}

func newMCPEnv(t *testing.T) *mcpEnv {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	var current atomic.Pointer[http.Handler]
	m := &mcpEnv{}
	m.authEnv = newAuthEnvDeps(t, testOrigin, fx, func(d *Deps) {
		m.restart = func() {
			srv, err := mcpserver.New(d.Connections, nil, nil, d.Logger)
			if err != nil {
				t.Fatal(err)
			}
			h := srv.Handler()
			current.Store(&h)
		}
		m.restart()
		d.MCP = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { (*current.Load()).ServeHTTP(w, r) })
	})
	return m
}

// agentToken makes an agent token for the reviewer.
func (e *mcpEnv) agentToken(t *testing.T, tn *store.Tenant) string {
	t.Helper()
	made, err := e.tokens.Create(context.Background(), tn, "Claude Code")
	if err != nil {
		t.Fatal(err)
	}
	return made.Token
}

type mcpReq struct {
	token, origin, method string
	params                any
}

// rpc sends one JSON-RPC request to the MCP endpoint and returns the HTTP
// status and, for a JSON answer, its result or error.
func (e *mcpEnv) rpc(t *testing.T, rq mcpReq) (int, map[string]any, map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": rq.method, "params": rq.params})
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequest(http.MethodPost, e.srv.URL+MCPPath, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if rq.token != "" {
		r.Header.Set("Authorization", "Bearer "+rq.token)
	}
	if rq.origin != "" {
		r.Header.Set("Origin", rq.origin)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Result map[string]any `json:"result"`
		Error  map[string]any `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out.Result, out.Error
}

// call calls a tool and returns its text and whether it is an error.
func (e *mcpEnv) call(t *testing.T, token, name string, args map[string]any) (string, bool) {
	t.Helper()
	status, res, rpcErr := e.rpc(t, mcpReq{token: token, method: "tools/call", params: map[string]any{"name": name, "arguments": args}})
	if status != http.StatusOK || rpcErr != nil {
		t.Fatalf("tools/call %s = %d %v", name, status, rpcErr)
	}
	content, _ := res["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("tools/call %s content = %v", name, res)
	}
	first, _ := content[0].(map[string]any)
	isErr, _ := res["isError"].(bool)
	return str(first["text"]), isErr
}

func TestMCPNeedsAnAgentToken(t *testing.T) {
	t.Parallel()
	e := newMCPEnv(t)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	token := e.agentToken(t, r.tn)
	list := mcpReq{method: "tools/list", params: map[string]any{}}

	for name, rq := range map[string]mcpReq{
		"no token":      list,
		"unknown token": {token: auth.AgentTokenPrefix + "unknown", method: "tools/list"},
		"session token": {token: r.s.Token, method: "tools/list"},
	} {
		if status, _, _ := e.rpc(t, rq); status != http.StatusUnauthorized {
			t.Errorf("%s = %d, want 401", name, status)
		}
	}
	// A browser page on another origin is refused even with a token; MCP
	// clients send no Origin, and Mithrandir's own pages may.
	if status, _, _ := e.rpc(t, mcpReq{token: token, origin: "https://evil.example", method: "tools/list"}); status != http.StatusForbidden {
		t.Errorf("foreign origin = %d, want 403", status)
	}
	if status, _, _ := e.rpc(t, mcpReq{token: token, origin: testOrigin, method: "tools/list"}); status != http.StatusOK {
		t.Errorf("own origin = %d, want 200", status)
	}

	status, res, _ := e.rpc(t, mcpReq{token: token, method: "tools/list"})
	if status != http.StatusOK {
		t.Fatalf("tools/list = %d", status)
	}
	tools, _ := res["tools"].([]any)
	var names []string
	for _, tl := range tools {
		m, _ := tl.(map[string]any)
		names = append(names, str(m["name"]))
		schema, _ := m["inputSchema"].(map[string]any)
		required, _ := schema["required"].([]any)
		annotations, _ := m["annotations"].(map[string]any)
		if annotations["readOnlyHint"] != true {
			t.Errorf("%s is not marked read only", m["name"])
		}
		if m["name"] != "list_libraries" && !slices.Contains(required, any("library")) {
			t.Errorf("%s requires %v, want library", m["name"], required)
		}
	}
	slices.Sort(names)
	want := []string{"filter_library", "inspect_items", "list_collections", "list_libraries", "search_library", "similar_items", "suggest_candidates"}
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}

	// Revoking the token ends it at once.
	ctx := context.Background()
	list2, err := r.tn.AgentTokens(ctx)
	if err != nil || len(list2) != 1 {
		t.Fatal(list2, err)
	}
	if err := r.tn.DeleteAgentToken(ctx, list2[0].ID); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := e.rpc(t, mcpReq{token: token, method: "tools/list"}); status != http.StatusUnauthorized {
		t.Errorf("revoked token = %d, want 401", status)
	}
}

func TestMCPToolsReadTheLibrary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newMCPEnv(t)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	token := e.agentToken(t, r.tn)

	text, isErr := e.call(t, token, "list_libraries", nil)
	var libs struct {
		Libraries []map[string]any `json:"libraries"`
	}
	if err := json.Unmarshal([]byte(text), &libs); err != nil || isErr {
		t.Fatalf("list_libraries = %s, %v", text, err)
	}
	i := slices.IndexFunc(libs.Libraries, func(l map[string]any) bool { return l["id"] == r.libraryID })
	if i < 0 || libs.Libraries[i]["role"] != "owner" || libs.Libraries[i]["kind"] != "movie library" || libs.Libraries[i]["server"] == "" {
		t.Fatalf("list_libraries = %s, want the movie library as its owner", text)
	}

	// Cards carry aliases that later calls take.
	text, isErr = e.call(t, token, "filter_library", map[string]any{"library": r.libraryID, "limit": 3})
	if isErr || !strings.Contains(text, `1 | `) {
		t.Fatalf("filter_library = %s", text)
	}
	saved, err := r.tn.AgentTokenAliases(ctx, mustTokenID(t, r.tn))
	if err != nil || len(saved) == 0 || len(saved) > 3 {
		t.Fatalf("saved aliases = %v, %v; want the ones shown", saved, err)
	}
	first, err := r.tn.Item(ctx, r.libraryID, saved[0])
	if err != nil {
		t.Fatal(err)
	}
	text, isErr = e.call(t, token, "inspect_items", map[string]any{"library": r.libraryID, "items": []int{1}})
	if isErr || !strings.Contains(text, first.Title) {
		t.Fatalf("inspect_items 1 = %s, want %s", text, first.Title)
	}
	// An alias means the same item after a restart.
	e.restart()
	text, isErr = e.call(t, token, "inspect_items", map[string]any{"library": r.libraryID, "items": []int{1}})
	if isErr || !strings.Contains(text, first.Title) {
		t.Errorf("inspect_items 1 after a restart = %s, want %s", text, first.Title)
	}
	// The owner sees the library's collections.
	if text, isErr := e.call(t, token, "list_collections", map[string]any{"library": r.libraryID}); isErr {
		t.Errorf("list_collections as the owner = %s", text)
	}
	// A chat tool's own failure reaches the model as an error.
	if text, isErr := e.call(t, token, "inspect_items", map[string]any{"library": r.libraryID, "items": []int{999}}); !isErr || !strings.Contains(text, "999") {
		t.Errorf("inspect_items of an unknown alias = %s, %v; want an error", text, isErr)
	}
}

func TestMCPToolsStayInTheirScope(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newMCPEnv(t)
	owner := e.newReviewerAs(t, "plex-admin", fakeAccountToken, store.RoleAdmin)
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	ownerToken, friendToken := e.agentToken(t, owner.tn), e.agentToken(t, friend.tn)

	tests := []struct {
		name, token, tool string
		args              map[string]any
		want              string
	}{
		{"no library", ownerToken, "filter_library", map[string]any{}, "give library"},
		{"not an object", ownerToken, "filter_library", nil, "give library"},
		{"unknown library", ownerToken, "filter_library", map[string]any{"library": "no-such-library"}, "no library of yours"},
		{"another person's library", ownerToken, "filter_library", map[string]any{"library": friend.libraryID}, "no library of yours"},
		{"collections as a shared user", friendToken, "list_collections", map[string]any{"library": friend.libraryID}, "only the owner"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, isErr := e.call(t, tt.token, tt.tool, tt.args)
			if !isErr || !strings.Contains(text, tt.want) {
				t.Errorf("%s = %s, %v; want an error with %q", tt.tool, text, isErr, tt.want)
			}
		})
	}

	text, _ := e.call(t, friendToken, "list_libraries", nil)
	if !strings.Contains(text, friend.libraryID) || !strings.Contains(text, `"role":"shared"`) || strings.Contains(text, owner.libraryID) {
		t.Errorf("a shared user's list_libraries = %s, want only their library, as shared", text)
	}

	// A library turned off reads as off, and drops out of the list.
	admin, err := owner.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.SetLibraryEnabled(ctx, owner.libraryID, false); err != nil {
		t.Fatal(err)
	}
	if text, isErr := e.call(t, ownerToken, "filter_library", map[string]any{"library": owner.libraryID}); !isErr || !strings.Contains(text, "turned off") {
		t.Errorf("filter_library on a library turned off = %s, %v", text, isErr)
	}
	if text, _ := e.call(t, ownerToken, "list_libraries", nil); strings.Contains(text, owner.libraryID) {
		t.Errorf("list_libraries = %s, want the library turned off left out", text)
	}
}

// Every tool checks the person's access with Plex as the web API does.
func TestMCPToolsCheckPlexAccess(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newMCPEnv(t)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	token := e.agentToken(t, r.tn)
	filter := map[string]any{"library": r.libraryID}

	// A server plex.tv no longer lists for them drops out, and its
	// libraries read as not theirs.
	gone, err := r.tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "conn-gone", MachineIdentifier: "pms-gone", Name: "Gone", Role: store.PlexRoleOwner, BaseURL: "https://gone.example",
		EndpointKind: store.EndpointLocal, ServerTokenSealed: []byte("sealed"), VerifiedAt: time.Unix(1, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := r.tn.SaveLibrary(ctx, gone.ID, "1", "Elsewhere", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	if text, isErr := e.call(t, token, "list_libraries", nil); isErr || strings.Contains(text, elsewhere.ID) || !strings.Contains(text, r.libraryID) {
		t.Errorf("list_libraries = %s, want the server Plex no longer lists left out", text)
	}
	if text, isErr := e.call(t, token, "filter_library", map[string]any{"library": elsewhere.ID}); !isErr || !strings.Contains(text, "no library of yours") {
		t.Errorf("filter_library on a server Plex no longer lists = %s, %v", text, isErr)
	}

	// A check plex.tv cannot answer denies access for now.
	e.advance(connections.EntitlementTTL)
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unavailable)
	for name, args := range map[string]map[string]any{"list_libraries": nil, "filter_library": filter} {
		if text, isErr := e.call(t, token, name, args); !isErr || !strings.Contains(text, "could not check") {
			t.Errorf("%s with plex.tv down = %s, %v", name, text, isErr)
		}
	}

	// plex.tv refusing the account token signs them out, and their agent
	// tokens stop until they sign in again.
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unauthorized)
	if text, isErr := e.call(t, token, "filter_library", filter); !isErr || !strings.Contains(text, "signed this person out") {
		t.Errorf("filter_library with the Plex token refused = %s, %v", text, isErr)
	}
	if status, _, _ := e.rpc(t, mcpReq{token: token, method: "tools/list"}); status != http.StatusUnauthorized {
		t.Errorf("tools/list after Plex signed them out = %d, want 401", status)
	}
}

func mustTokenID(t *testing.T, tn *store.Tenant) string {
	t.Helper()
	list, err := tn.AgentTokens(context.Background())
	if err != nil || len(list) == 0 {
		t.Fatal(list, err)
	}
	return list[0].ID
}
