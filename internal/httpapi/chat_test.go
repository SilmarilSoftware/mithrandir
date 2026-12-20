package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func conversationIDs(body map[string]any) []string {
	list, _ := body["conversations"].([]any)
	out := []string{}
	for _, c := range list {
		c, _ := c.(map[string]any)
		id, _ := c["id"].(string)
		out = append(out, id)
	}
	return out
}

func TestChatConversations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	list := "/api/v1/libraries/" + r.libraryID + "/conversations"

	status, first := e.review(t, r.s, "POST", list, map[string]any{"title": "Heists"})
	firstID, _ := first["id"].(string)
	if status != http.StatusCreated || firstID == "" || first["title"] != "Heists" || first["libraryId"] != r.libraryID {
		t.Fatalf("POST conversation = %d %v", status, first)
	}
	status, second := e.review(t, r.s, "POST", list, map[string]any{})
	secondID, _ := second["id"].(string)
	if status != http.StatusCreated || second["title"] != "" {
		t.Fatalf("POST untitled conversation = %d %v", status, second)
	}

	// Messages keep their tool calls and results; a draft points at the
	// message that produced it.
	called, err := r.tn.AppendChatMessage(ctx, store.NewChatMessage{
		ConversationID: firstID, Role: "assistant", InputTokens: 50, OutputTokens: 7,
		ToolCalls: []store.ToolCall{{ID: "c1", Name: "filter_library", Input: json.RawMessage(`{"genre":"Crime"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.tn.AppendChatMessage(ctx, store.NewChatMessage{
		ConversationID: firstID, Role: "tool",
		ToolResults: []store.ToolResult{{CallID: "c1", Name: "filter_library", Output: json.RawMessage(`{"items":[]}`)}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.tn.SaveChatDraft(ctx, firstID, called.ID, json.RawMessage(`{"title":"Heists","target":"collection"}`)); err != nil {
		t.Fatal(err)
	}

	status, body := e.review(t, r.s, "GET", list, nil)
	if got := conversationIDs(body); status != http.StatusOK || len(got) != 2 || got[0] != firstID || got[1] != secondID {
		t.Errorf("GET conversations = %d %v, want the one with messages first", status, got)
	}
	if _, body := e.review(t, r.s, "GET", list+"?offset=1&limit=1", nil); len(conversationIDs(body)) != 1 || conversationIDs(body)[0] != secondID {
		t.Errorf("GET conversations page 2 = %v", body)
	}

	status, conv := e.review(t, r.s, "GET", "/api/v1/conversations/"+firstID, nil)
	msgs, _ := conv["messages"].([]any)
	drafts, _ := conv["drafts"].([]any)
	if status != http.StatusOK || conv["title"] != "Heists" || len(msgs) != 2 || len(drafts) != 1 {
		t.Fatalf("GET conversation = %d %v", status, conv)
	}
	m, _ := msgs[0].(map[string]any)
	calls, _ := m["toolCalls"].([]any)
	call, _ := calls[0].(map[string]any)
	input, _ := call["input"].(map[string]any)
	if m["role"] != "assistant" || m["inputTokens"] != 50.0 || call["name"] != "filter_library" || input["genre"] != "Crime" {
		t.Errorf("assistant message = %v", m)
	}
	if tool, _ := msgs[1].(map[string]any); len(tool["toolResults"].([]any)) != 1 {
		t.Errorf("tool message = %v", tool)
	}
	dr, _ := drafts[0].(map[string]any)
	if draft, _ := dr["draft"].(map[string]any); dr["messageId"] != called.ID || draft["target"] != "collection" {
		t.Errorf("draft = %v", dr)
	}

	// Another user's IDs are 404 on every route.
	other := e.signInWithPlex(t, "plex-b")
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", list, map[string]any{}},
		{"GET", list, nil},
		{"GET", "/api/v1/conversations/" + firstID, nil},
		{"DELETE", "/api/v1/conversations/" + firstID, nil},
	} {
		if status, _ := e.review(t, other, c.method, c.path, c.body); status != http.StatusNotFound {
			t.Errorf("another user %s %s = %d, want 404", c.method, c.path, status)
		}
	}

	if status, _ := e.review(t, r.s, "DELETE", "/api/v1/conversations/"+firstID, nil); status != http.StatusNoContent {
		t.Errorf("DELETE conversation = %d, want 204", status)
	}
	if status, _ := e.review(t, r.s, "GET", "/api/v1/conversations/"+firstID, nil); status != http.StatusNotFound {
		t.Errorf("GET deleted conversation = %d, want 404", status)
	}
	if status, _ := e.review(t, r.s, "DELETE", "/api/v1/conversations/"+firstID, nil); status != http.StatusNotFound {
		t.Errorf("DELETE deleted conversation = %d, want 404", status)
	}

	// The library needs a fresh entitlement: a stale one is checked again
	// and fails closed when plex.tv cannot answer.
	e.advance(connections.EntitlementTTL)
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unavailable)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", list, map[string]any{}},
		{"GET", list, nil},
		{"GET", "/api/v1/conversations/" + secondID, nil},
		{"DELETE", "/api/v1/conversations/" + secondID, nil},
	} {
		if status, _ := e.review(t, r.s, c.method, c.path, c.body); status != http.StatusBadGateway {
			t.Errorf("stale %s %s = %d, want 502", c.method, c.path, status)
		}
	}
	if _, err := r.tn.Conversation(ctx, secondID); err != nil {
		t.Errorf("a refused DELETE removed the conversation: %v", err)
	}
}

func TestSendChatMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	list := "/api/v1/libraries/" + r.libraryID + "/conversations"
	_, first := e.review(t, r.s, "POST", list, map[string]any{})
	_, second := e.review(t, r.s, "POST", list, map[string]any{})
	send := func(c map[string]any) string { return "/api/v1/conversations/" + c["id"].(string) + "/messages" }

	if status, body := e.review(t, r.s, "POST", send(first), map[string]any{"text": "Heists?"}); status != http.StatusConflict ||
		!strings.Contains(body["detail"].(string), "model settings") {
		t.Errorf("POST with no chat model = %d %v, want 409", status, body)
	}
	if _, err := e.st.BootstrapAIProvider(ctx, store.AIProvider{ID: "prov-1", Type: ai.TypeOllama, Name: "Local",
		BaseURL: "http://ollama.invalid", Tools: true, ContextTokens: 4096}, map[string]string{ai.ModelRoleChat: "small"}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{" ", strings.Repeat("long ", 2000)} {
		if status, _ := e.review(t, r.s, "POST", send(first), map[string]any{"text": text}); status != http.StatusUnprocessableEntity {
			t.Errorf("POST %d characters = %d, want 422", len(text), status)
		}
	}
	status, body := e.review(t, r.s, "POST", send(first), map[string]any{"text": "Heists?"})
	msg, _ := body["message"].(map[string]any)
	job, _ := body["job"].(map[string]any)
	if status != http.StatusAccepted || msg["role"] != "user" || msg["text"] != "Heists?" || job["type"] != chat.JobType || job["status"] != "queued" {
		t.Fatalf("POST message = %d %v, want 202 with the message and a queued turn", status, body)
	}
	// One AI request per user: another conversation waits for that turn,
	// and the refusal names its job so the page can send once it ends.
	status, body = e.review(t, r.s, "POST", send(second), map[string]any{"text": "Capers?"})
	if errs, _ := body["errors"].([]any); status != http.StatusConflict ||
		!strings.Contains(body["detail"].(string), "still running") ||
		len(errs) != 1 || errs[0].(map[string]any)["location"] != "job" || errs[0].(map[string]any)["value"] != job["id"] {
		t.Errorf("POST while a turn is queued = %d %v, want 409 naming job %v", status, body, job["id"])
	}
	if msgs, _ := r.tn.ChatMessages(ctx, second["id"].(string)); len(msgs) != 0 {
		t.Errorf("a refused message was saved: %+v", msgs)
	}
	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "POST", send(first), map[string]any{"text": "Hi"}); status != http.StatusNotFound {
		t.Errorf("another user POST = %d, want 404", status)
	}
}

func TestChatConversationsAcrossLibraries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	movies, err := r.tn.Library(ctx, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	anime, err := r.tn.SaveLibrary(ctx, movies.ConnectionID, "9", "Anime", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	// A server plex.tv no longer lists for this user: its conversations
	// are left out, never an error.
	gone, err := r.tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "conn-gone", MachineIdentifier: "pms-gone", Role: store.PlexRoleOwner, BaseURL: "https://gone.example",
		EndpointKind: store.EndpointLocal, ServerTokenSealed: []byte("sealed"), VerifiedAt: time.Unix(1, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := r.tn.SaveLibrary(ctx, gone.ID, "1", "Elsewhere", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	inMovies, _ := r.tn.CreateConversation(ctx, movies.ID, "Heists")
	e.advance(time.Second)
	inAnime, _ := r.tn.CreateConversation(ctx, anime.ID, "Ghibli")
	if _, err := r.tn.CreateConversation(ctx, elsewhere.ID, "Hidden"); err != nil {
		t.Fatal(err)
	}

	status, body := e.review(t, r.s, "GET", "/api/v1/conversations", nil)
	list, _ := body["conversations"].([]any)
	if got := conversationIDs(body); status != http.StatusOK || len(got) != 2 || got[0] != inAnime.ID || got[1] != inMovies.ID {
		t.Fatalf("GET /conversations = %d %v, want Ghibli then Heists", status, body)
	}
	for i, want := range []map[string]any{
		{"libraryId": anime.ID, "libraryTitle": "Anime", "title": "Ghibli"},
		{"libraryId": movies.ID, "libraryTitle": "Movies", "title": "Heists"},
	} {
		c, _ := list[i].(map[string]any)
		for k, v := range want {
			if c[k] != v {
				t.Errorf("conversation %d %s = %v, want %v", i, k, c[k], v)
			}
		}
	}
	if _, body := e.review(t, r.s, "GET", "/api/v1/conversations?offset=1&limit=1", nil); len(conversationIDs(body)) != 1 || conversationIDs(body)[0] != inMovies.ID {
		t.Errorf("GET /conversations page 2 = %v", body)
	}

	// Another user sees none of them.
	other := e.signInWithPlex(t, "plex-b")
	if status, body := e.review(t, other, "GET", "/api/v1/conversations", nil); status != http.StatusOK || len(conversationIDs(body)) != 0 {
		t.Errorf("another user GET /conversations = %d %v, want an empty list", status, body)
	}

	// A stale entitlement is checked again and fails closed.
	e.advance(connections.EntitlementTTL)
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unavailable)
	if status, _ := e.review(t, r.s, "GET", "/api/v1/conversations", nil); status != http.StatusBadGateway {
		t.Errorf("stale GET /conversations = %d, want 502", status)
	}
}

func TestSeededConversation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	other := e.newReviewer(t, "plex-b", fakeAccountToken)
	list := "/api/v1/libraries/" + r.libraryID + "/conversations"
	seed, err := r.tn.Item(ctx, r.libraryID, r.items[2])
	if err != nil {
		t.Fatal(err)
	}

	status, created := e.review(t, r.s, "POST", list, map[string]any{"seedItemId": seed.ID})
	id, _ := created["id"].(string)
	if status != http.StatusCreated || created["seedItemId"] != seed.ID {
		t.Fatalf("POST seeded conversation = %d %v", status, created)
	}
	status, conv := e.review(t, r.s, "GET", "/api/v1/conversations/"+id, nil)
	got, _ := conv["seed"].(map[string]any)
	if status != http.StatusOK || got["id"] != seed.ID || got["title"] != seed.Title {
		t.Errorf("GET seeded conversation = %d, seed %v, want %q", status, conv["seed"], seed.Title)
	}
	// A plain conversation has no seed.
	_, plain := e.review(t, r.s, "POST", list, map[string]any{})
	if _, ok := plain["seedItemId"]; ok {
		t.Errorf("POST plain conversation = %v, want no seed", plain)
	}

	// A seed the user cannot see in the library is 404, and starts nothing.
	for _, c := range []struct {
		name string
		as   reviewer
		seed string
	}{
		{"an unknown item", r, "no-such-item"},
		{"another user's item", other, r.items[0]},
	} {
		path := "/api/v1/libraries/" + c.as.libraryID + "/conversations"
		if status, body := e.review(t, c.as.s, "POST", path, map[string]any{"seedItemId": c.seed}); status != http.StatusNotFound {
			t.Errorf("%s: POST = %d %v, want 404", c.name, status, body)
		}
	}
	if _, body := e.review(t, other.s, "GET", "/api/v1/libraries/"+other.libraryID+"/conversations", nil); len(conversationIDs(body)) != 0 {
		t.Errorf("a refused seed started a conversation: %v", body)
	}
}

func TestChatSeededFromACollection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	list := func(rv reviewer) string { return "/api/v1/libraries/" + rv.libraryID + "/conversations" }
	col, err := r.tn.AdoptOutput(ctx, store.Adoption{LibraryID: r.libraryID, Kind: "collection", RatingKey: "70", Title: "Heists"})
	if err != nil {
		t.Fatal(err)
	}

	status, created := e.review(t, r.s, "POST", list(r), map[string]any{"seedOutputId": col.ID})
	id, _ := created["id"].(string)
	if status != http.StatusCreated || created["seedOutputId"] != col.ID {
		t.Fatalf("POST collection-seeded conversation = %d %v", status, created)
	}
	status, conv := e.review(t, r.s, "GET", "/api/v1/conversations/"+id, nil)
	got, _ := conv["seedOutput"].(map[string]any)
	if status != http.StatusOK || got["id"] != col.ID || got["title"] != "Heists" || got["kind"] != "collection" {
		t.Errorf("GET collection-seeded conversation = %d, seedOutput %v", status, conv["seedOutput"])
	}

	// A collection is the server owner's: a shared user cannot start from
	// one, even their own row, and anything unknown or foreign is 404.
	shared, err := friend.tn.AdoptOutput(ctx, store.Adoption{LibraryID: friend.libraryID, Kind: "collection", RatingKey: "71", Title: "Theirs"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		as   reviewer
		seed string
	}{
		{"an unknown output", r, "no-such-output"},
		{"a shared user's collection", friend, shared.ID},
		{"another user's collection", friend, col.ID},
	} {
		if status, body := e.review(t, c.as.s, "POST", list(c.as), map[string]any{"seedOutputId": c.seed}); status != http.StatusNotFound {
			t.Errorf("%s: POST = %d %v, want 404", c.name, status, body)
		}
	}

	// Once the collection is deleted the chat stays, without its seed.
	if err := r.tn.MarkOutputDeleted(ctx, col.ID); err != nil {
		t.Fatal(err)
	}
	if _, conv := e.review(t, r.s, "GET", "/api/v1/conversations/"+id, nil); conv["seedOutput"] != nil {
		t.Errorf("seedOutput after delete = %v, want none", conv["seedOutput"])
	}
}

// A conversation says how its next message would fill the picked chat
// model's window, and which turns already lost detail to make room.
func TestConversationContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	_, conv := e.review(t, r.s, "POST", "/api/v1/libraries/"+r.libraryID+"/conversations", map[string]any{})
	id := conv["id"].(string)
	path := "/api/v1/conversations/" + id

	if _, body := e.review(t, r.s, "GET", path, nil); body["context"] != nil {
		t.Errorf("context with no chat model = %v, want none", body["context"])
	}
	if _, err := e.st.BootstrapAIProvider(ctx, store.AIProvider{ID: "prov-1", Type: ai.TypeOllama, Name: "Local",
		BaseURL: "http://ollama.invalid", Tools: true, ContextTokens: 4096}, map[string]string{ai.ModelRoleChat: "small"}); err != nil {
		t.Fatal(err)
	}
	// Two turns: a search with long cards, then a short question. On a 4k
	// window the first turn's search no longer fits whole.
	cards := strings.Repeat("1 | Alien (1979, 117 min) | Sci-Fi, Horror | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt\n", 60)
	result, _ := json.Marshal(map[string]string{"cards": cards})
	var first string
	for _, m := range []store.NewChatMessage{
		{Role: "user", Text: "Something scary"},
		{Role: "assistant", ToolCalls: []store.ToolCall{{ID: "c1", Name: "filter_library", Input: json.RawMessage(`{"genre":"Horror"}`)}}},
		{Role: "tool", ToolResults: []store.ToolResult{{CallID: "c1", Name: "filter_library", Output: result}}},
		{Role: "assistant", Text: "Alien, for a start."},
		{Role: "user", Text: "How long is it?"},
		{Role: "assistant", Text: "117 minutes."},
	} {
		m.ConversationID = id
		saved, err := r.tn.AppendChatMessage(ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = saved.ID
		}
	}
	status, body := e.review(t, r.s, "GET", path, nil)
	c, _ := body["context"].(map[string]any)
	if status != http.StatusOK || c == nil {
		t.Fatalf("GET conversation = %d %v, want its context", status, body)
	}
	if c["window"] != 4096.0 || c["windowSet"] != true || c["percent"] != 100.0 || c["model"] == "" {
		t.Errorf("context = %v, want a full 4,096-token window of the picked model", c)
	}
	if c["trimmedThrough"] != first || c["titles"].(float64)+c["wordsOnly"].(float64) != 1 || c["dropped"] != 0.0 {
		t.Errorf("context = %v, want the first turn, %s, trimmed and none dropped", c, first)
	}
	room, reserved, used := c["room"].(float64), c["reserved"].(float64), c["instructions"].(float64)+c["words"].(float64)+c["tools"].(float64)
	if room <= 0 || used > c["instructions"].(float64)+room || c["instructions"].(float64)+room+reserved != 4096 {
		t.Errorf("context = %v, want what is sent within the room, and room plus reserve the whole window", c)
	}
}
