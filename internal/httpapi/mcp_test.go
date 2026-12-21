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
	"github.com/SilmarilSoftware/mithrandir/internal/events"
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
			srv, err := mcpserver.New(d.Connections, nil, nil, d.Events, d.Logger)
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
		stages := strings.HasPrefix(str(m["name"]), "propose")
		if readOnly, _ := annotations["readOnlyHint"].(bool); readOnly == stages {
			t.Errorf("%s readOnlyHint = %v", m["name"], readOnly)
		}
		if stages && annotations["destructiveHint"] != false {
			t.Errorf("%s destructiveHint = %v, want false", m["name"], annotations["destructiveHint"])
		}
		if m["name"] != "list_libraries" && !slices.Contains(required, any("library")) {
			t.Errorf("%s requires %v, want library", m["name"], required)
		}
	}
	slices.Sort(names)
	want := []string{"filter_library", "inspect_items", "list_collections", "list_libraries", "propose", "propose_addition",
		"search_library", "similar_items", "suggest_candidates"}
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
		{"no arguments", ownerToken, "filter_library", nil, "give library"},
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

	// Arguments that are not an object.
	status, res, _ := e.rpc(t, mcpReq{token: ownerToken, method: "tools/call", params: map[string]any{"name": "filter_library", "arguments": []int{1}}})
	if raw, _ := json.Marshal(res); status != http.StatusOK || !strings.Contains(string(raw), "JSON object") {
		t.Errorf("filter_library with an array of arguments = %d %s", status, raw)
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

// The propose tools put a proposal in the person's Review, named for the
// agent token, and write nothing to Plex.
func TestMCPToolsStageProposals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newMCPEnv(t)
	owner := e.newReviewerAs(t, "plex-admin", fakeAccountToken, store.RoleAdmin)
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	token, friendToken := e.agentToken(t, owner.tn), e.agentToken(t, friend.tn)
	lib := owner.libraryID
	for tok, l := range map[string]string{token: lib, friendToken: friend.libraryID} {
		if text, isErr := e.call(t, tok, "filter_library", map[string]any{"library": l, "limit": 3}); isErr {
			t.Fatalf("filter_library = %s", text)
		}
	}
	writes := len(e.plex.Writes())

	type staged struct {
		Proposal, Title, Target string
		Items                   int
		Staged                  bool
	}
	stage := func(tool string, args map[string]any) staged {
		t.Helper()
		text, isErr := e.call(t, token, tool, args)
		var got staged
		if err := json.Unmarshal([]byte(text), &got); err != nil || isErr || got.Proposal == "" {
			t.Fatalf("%s = %s, %v", tool, text, err)
		}
		return got
	}
	// Open pages hear of each proposal staged, so Review shows it.
	sub := e.events.Subscribe(owner.s.Session.UserID)
	defer sub.Close()
	heard := func() []events.Event {
		var got []events.Event
		for {
			select {
			case ev := <-sub.Events():
				got = append(got, ev)
			default:
				return got
			}
		}
	}

	propose := map[string]any{"library": lib, "title": "Pair", "type": "genre", "items": []int{1, 2}, "explanation": "Both fun.", "target": "playlist"}
	first := stage("propose", propose)
	if !first.Staged || first.Items != 2 || first.Target != "playlist" || first.Title != "Pair" {
		t.Fatalf("propose = %+v", first)
	}
	if got := heard(); len(got) != 1 || got[0] != (events.Staged{ProposalID: first.Proposal, LibraryID: lib}) {
		t.Errorf("events = %v, want the proposal staged", got)
	}
	// It waits in Review, named for the agent token.
	status, detail := e.review(t, owner.s, "GET", "/api/v1/proposals/"+first.Proposal, nil)
	why, _ := detail["why"].(map[string]any)
	if status != http.StatusOK || detail["state"] != "staged" || why["source"] != "agent" || why["agent"] != "Claude Code" {
		t.Errorf("GET the proposal = %d %v, want it staged, from the agent", status, detail)
	}
	_, list := e.review(t, owner.s, "GET", "/api/v1/proposals?limit=200", nil)
	rows, _ := list["proposals"].([]any)
	if !slices.ContainsFunc(rows, func(r any) bool {
		m, _ := r.(map[string]any)
		return m["id"] == first.Proposal && m["source"] == "agent" && m["agent"] == "Claude Code"
	}) {
		t.Errorf("proposals = %v, want the agent's", rows)
	}
	// Proposing it again stages nothing new.
	if again := stage("propose", propose); again.Staged || again.Proposal != first.Proposal {
		t.Errorf("propose again = %+v, want the first, not staged", again)
	}
	if got := heard(); len(got) != 0 {
		t.Errorf("events after staging nothing = %v, want none", got)
	}

	// An addition to a managed collection, named ignoring case.
	col, err := owner.tn.AdoptOutput(ctx, store.Adoption{LibraryID: lib, Kind: "collection", RatingKey: "70", Title: "Heists"})
	if err != nil {
		t.Fatal(err)
	}
	add := stage("propose_addition", map[string]any{"library": lib, "collection": "heists", "items": []int{3}, "explanation": "A crew."})
	if _, detail := e.review(t, owner.s, "GET", "/api/v1/proposals/"+add.Proposal, nil); !add.Staged || detail["outputId"] != col.ID {
		t.Errorf("propose_addition = %+v, proposal %v; want an addition to %s", add, detail, col.ID)
	}
	if got := len(e.plex.Writes()); got != writes {
		t.Errorf("Plex writes = %d, want none from proposing", got-writes)
	}

	for _, tt := range []struct {
		name, token, tool string
		args              map[string]any
		want              string
	}{
		{"an unknown alias", token, "propose", map[string]any{"library": lib, "title": "X", "type": "genre", "items": []int{1, 99}}, "alias 99"},
		{"one item", token, "propose", map[string]any{"library": lib, "title": "X", "type": "genre", "items": []int{1}}, "give 2 to"},
		{"arguments of the wrong type", token, "propose", map[string]any{"library": lib, "items": "all"}, "do not fit"},
		{"an unknown collection", token, "propose_addition", map[string]any{"library": lib, "collection": "Westerns", "items": []int{1}}, "no collection titled"},
		{"a collection as a shared user", friendToken, "propose", map[string]any{"library": friend.libraryID, "title": "X", "type": "genre", "items": []int{1, 2}, "target": "collection"}, "only the server owner"},
		{"an addition as a shared user", friendToken, "propose_addition", map[string]any{"library": friend.libraryID, "collection": "Heists", "items": []int{1}}, "only the owner"},
		{"another person's library", friendToken, "propose", map[string]any{"library": lib, "title": "X", "type": "genre", "items": []int{1, 2}}, "no library of yours"},
		{"no library", token, "propose", map[string]any{"title": "X"}, "give library"},
		{"too long", token, "propose", map[string]any{"library": lib, "title": "X", "explanation": strings.Repeat("x", 4<<10)}, "over the limit"},
	} {
		if text, isErr := e.call(t, tt.token, tt.tool, tt.args); !isErr || !strings.Contains(text, tt.want) {
			t.Errorf("%s: %s = %s, %v; want an error with %q", tt.name, tt.tool, text, isErr, tt.want)
		}
	}
	// A shared user proposes playlists.
	if text, isErr := e.call(t, friendToken, "propose", map[string]any{"library": friend.libraryID, "title": "Mine", "type": "genre", "items": []int{1, 2}}); isErr ||
		!strings.Contains(text, `"target":"playlist"`) {
		t.Errorf("a shared user's propose = %s, want a playlist", text)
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
