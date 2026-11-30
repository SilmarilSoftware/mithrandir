package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestChatTurnDebug(t *testing.T) {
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

	path := "/api/v1/admin/chat-turns/" + turn + "/debug"
	status, body := e.review(t, admin.s, "GET", path, nil)
	if status != http.StatusOK {
		t.Fatalf("GET debug = %d %v", status, body)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	// The view never carries a secret: not the provider's API key, the
	// user's plex.tv token or the server's token.
	for _, secret := range []string{apiKey, fakeAccountToken, "fake-server-token"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the debug view contains the secret %q", secret)
		}
	}
	var got struct {
		MessageID, ConversationID, System, Error string
		Tools                                    []string
		Messages                                 []chatMessageJSON
		Rounds                                   []struct {
			Reply                     chatMessageJSON
			Results                   []store.ToolResult
			InputTokens, OutputTokens int
		}
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	// The reviewer owns the server, so the prompt offers additions too.
	if got.MessageID != turn || got.ConversationID != conv["id"] || got.System != chat.SystemPrompt+"\n"+chat.AdditionPrompt || got.Error != "" {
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

	// Only admins see it; anyone else, and a turn with no debug, is 404.
	member := e.signInWithPlex(t, "plex-member")
	for _, tc := range []struct {
		who  string
		path string
	}{{"plex-member", path}, {"plex-admin", "/api/v1/admin/chat-turns/no-such-turn/debug"}} {
		s := admin.s
		if tc.who == "plex-member" {
			s = member
		}
		if code, _ := e.review(t, s, "GET", tc.path, nil); code != http.StatusNotFound {
			t.Errorf("%s GET %s = %d, want 404", tc.who, tc.path, code)
		}
	}
}
