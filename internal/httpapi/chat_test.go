package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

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
