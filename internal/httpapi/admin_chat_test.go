package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestChatDebugSnapshots(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const apiKey = "sk-debug-view-secret"
	call := toolCall("filter_library", `{"genre":"Comedy"}`)
	call.Reply.Usage = &fakellm.Usage{InputTokens: 300, OutputTokens: 12}
	answer := textReply("Here are the comedies.")
	answer.Reply.Usage = &fakellm.Usage{InputTokens: 420, OutputTokens: 6}
	url, _ := startFakeLLM(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{call, answer, textReply("Comedies")}})

	e := newAuthEnv(t, testOrigin)
	admin := e.newReviewerAs(t, "plex-admin", fakeAccountToken, store.RoleAdmin)
	provider := e.createProvider(t, admin.s, `{"type":"openai_compatible","name":"Fake","baseUrl":"`+url+`/v1","apiKey":"`+apiKey+`",
		"capabilities":{"tools":true,"jsonSchema":true,"streaming":false,"contextTokens":8192}}`)
	if code, out := e.send(t, admin.s, "PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"`+provider+`","model":"fake-chat"}`); code != http.StatusNoContent {
		t.Fatalf("pick chat model = %d %v", code, out)
	}
	_, conv := e.review(t, admin.s, "POST", "/api/v1/libraries/"+admin.libraryID+"/conversations", map[string]any{})
	status, sent := e.review(t, admin.s, "POST", "/api/v1/conversations/"+conv["id"].(string)+"/messages", map[string]any{"text": "Comedies?"})
	if status != http.StatusAccepted {
		t.Fatalf("send = %d %v", status, sent)
	}
	turn := sent["message"].(map[string]any)["id"].(string)

	settings := &ai.Settings{Sealer: e.sealer, NewID: func() string { return "usage" }, Usage: e.st, Clock: e.clock}
	svc := &chat.Service{Store: e.st, Model: func(ctx context.Context) (ai.Model, error) { return settings.RoleModel(ctx, ai.ModelRoleChat) }}
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(chat.JobType, svc.Run)
	if n, err := runner.Drain(ctx); err != nil || n != 1 {
		t.Fatalf("Drain = %d, %v", n, err)
	}

	// Debug starts off, and the admin turns it on.
	if status, body := e.review(t, admin.s, "GET", "/api/v1/admin/chat-debug", nil); status != http.StatusOK || body["enabled"] != false {
		t.Fatalf("GET chat-debug = %d %v, want off", status, body)
	}
	if status, body := e.review(t, admin.s, "PUT", "/api/v1/admin/chat-debug", map[string]any{"enabled": true}); status != http.StatusOK || body["enabled"] != true {
		t.Fatalf("PUT chat-debug = %d %v", status, body)
	}
	if _, body := e.review(t, admin.s, "GET", "/api/v1/admin/chat-debug", nil); body["enabled"] != true {
		t.Fatalf("GET chat-debug after turning it on = %v", body)
	}

	snapshots := "/api/v1/admin/chat-debug/snapshots"
	status, created := e.review(t, admin.s, "POST", snapshots, map[string]any{"messageId": turn})
	if status != http.StatusCreated || created["messageId"] != turn || created["conversationId"] != conv["id"] || created["turnCount"] != float64(1) {
		t.Fatalf("POST snapshot = %d %v", status, created)
	}
	path := snapshots + "/" + created["id"].(string)
	status, body := e.review(t, admin.s, "GET", path, nil)
	if status != http.StatusOK {
		t.Fatalf("GET snapshot = %d %v", status, body)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	// The snapshot never carries a secret: not the provider's API key, the
	// user's plex.tv token or the server's token.
	for _, secret := range []string{apiKey, fakeAccountToken, "fake-server-token"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the snapshot contains the secret %q", secret)
		}
	}
	var snap struct {
		ID, Title, Model, Text string
		Turns                  []struct {
			MessageID, Asked string
			Debug            struct {
				System, Error string
				Tools         []string
				Messages      []chatMessageJSON
				Rounds        []struct {
					Reply                     chatMessageJSON
					Results                   []store.ToolResult
					InputTokens, OutputTokens int
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Title != "Comedies" || snap.Model != "openai_compatible fake-chat" || len(snap.Turns) != 1 ||
		snap.Turns[0].MessageID != turn || snap.Turns[0].Asked != "Comedies?" {
		t.Fatalf("snapshot = %+v", snap)
	}
	got := snap.Turns[0].Debug
	// The reviewer owns the server, so the prompt offers additions too.
	if got.System != chat.SystemPrompt+"\n"+chat.AdditionPrompt || got.Error != "" {
		t.Errorf("debug = %+v", got)
	}
	if !strings.Contains(strings.Join(got.Tools, ","), "filter_library") || !strings.Contains(strings.Join(got.Tools, ","), "draft_proposal") ||
		!strings.Contains(strings.Join(got.Tools, ","), "draft_addition") {
		t.Errorf("tools = %v, want the tool names", got.Tools)
	}
	if len(got.Messages) != 1 || got.Messages[0].Text != "Comedies?" {
		t.Errorf("messages = %+v, want the user's message", got.Messages)
	}
	if len(got.Rounds) != 2 {
		t.Fatalf("rounds = %+v, want the tool call and the answer", got.Rounds)
	}
	first, last := got.Rounds[0], got.Rounds[1]
	if len(first.Reply.ToolCalls) != 1 || first.Reply.ToolCalls[0].Name != "filter_library" || len(first.Results) != 1 ||
		!strings.Contains(string(first.Results[0].Output), "cards") || first.InputTokens != 300 || first.OutputTokens != 12 {
		t.Errorf("first round = %+v", first)
	}
	if last.Reply.Text != "Here are the comedies." || len(last.Results) != 0 || last.InputTokens != 420 {
		t.Errorf("last round = %+v", last)
	}
	if !strings.Contains(snap.Text, "Chat: Comedies\n") || !strings.Contains(snap.Text, "call filter_library") ||
		!strings.Contains(snap.Text, "Here are the comedies.") {
		t.Errorf("text = %s", snap.Text)
	}

	// A turn not answered yet has no debug to save.
	_, next := e.review(t, admin.s, "POST", "/api/v1/conversations/"+conv["id"].(string)+"/messages", map[string]any{"text": "More?"})
	pending := next["message"].(map[string]any)["id"].(string)
	if code, out := e.review(t, admin.s, "POST", snapshots, map[string]any{"messageId": pending}); code != http.StatusConflict {
		t.Errorf("POST snapshot of an unanswered turn = %d %v, want 409", code, out)
	}

	// Only the admin who saved it sees it; anyone else, and an unknown
	// snapshot or message, is 404.
	member := e.signInWithPlex(t, "plex-member")
	for _, tc := range []struct {
		who, method, path string
		body              any
	}{
		{"plex-member", "GET", path, nil},
		{"plex-member", "GET", snapshots, nil},
		{"plex-member", "DELETE", path, nil},
		{"plex-member", "GET", "/api/v1/admin/chat-debug", nil},
		{"plex-member", "POST", snapshots, map[string]any{"messageId": turn}},
		{"plex-admin", "GET", snapshots + "/no-such-snapshot", nil},
		{"plex-admin", "DELETE", snapshots + "/no-such-snapshot", nil},
		{"plex-admin", "POST", snapshots, map[string]any{"messageId": "no-such-message"}},
	} {
		s := admin.s
		if tc.who == "plex-member" {
			s = member
		}
		if code, _ := e.review(t, s, tc.method, tc.path, tc.body); code != http.StatusNotFound {
			t.Errorf("%s %s %s = %d, want 404", tc.who, tc.method, tc.path, code)
		}
	}

	// Snapshots are listed newest first, and delete one at a time or all.
	e.advance(time.Minute)
	_, second := e.review(t, admin.s, "POST", snapshots, map[string]any{"messageId": turn})
	if _, list := e.review(t, admin.s, "GET", snapshots, nil); len(list["snapshots"].([]any)) != 2 ||
		list["snapshots"].([]any)[0].(map[string]any)["id"] != second["id"] {
		t.Fatalf("list = %v, want both, newest first", list)
	}
	if code, out := e.review(t, admin.s, "DELETE", path, nil); code != http.StatusNoContent {
		t.Fatalf("DELETE snapshot = %d %v", code, out)
	}
	if code, _ := e.review(t, admin.s, "GET", path, nil); code != http.StatusNotFound {
		t.Errorf("GET deleted snapshot = %d, want 404", code)
	}
	e.review(t, admin.s, "POST", snapshots, map[string]any{"messageId": turn})
	if code, out := e.review(t, admin.s, "DELETE", snapshots, nil); code != http.StatusNoContent {
		t.Fatalf("DELETE all snapshots = %d %v", code, out)
	}
	if _, list := e.review(t, admin.s, "GET", snapshots, nil); len(list["snapshots"].([]any)) != 0 {
		t.Errorf("list after deleting all = %v", list)
	}
}
