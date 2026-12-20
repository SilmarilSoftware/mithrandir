package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func debugJSON(t *testing.T, d chat.TurnDebug) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// errDecode stands for any error decoding a turn's debug.
var errDecode = errors.New("decode")

func TestNewSnapshotNeedsTheLastTurnsDebug(t *testing.T) {
	t.Parallel()
	recorded := debugJSON(t, chat.TurnDebug{System: "sys"})
	tests := []struct {
		name    string
		records []store.ChatTurnRecord
		wantErr error
		turns   int
	}{
		{name: "none", wantErr: chat.ErrTurnNotRecorded},
		{name: "last pruned", records: []store.ChatTurnRecord{{MessageID: "a", Debug: recorded}, {MessageID: "b"}}, wantErr: chat.ErrTurnNotRecorded},
		{name: "undecodable", records: []store.ChatTurnRecord{{MessageID: "a", Debug: json.RawMessage(`{"rounds":1}`)}}, wantErr: errDecode},
		{name: "earlier pruned", records: []store.ChatTurnRecord{{MessageID: "a"}, {MessageID: "b", Debug: recorded}}, turns: 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, err := chat.NewSnapshot("Chat", "", tc.records)
			if errors.Is(tc.wantErr, errDecode) {
				if err == nil || !strings.Contains(err.Error(), "decode chat turn debug") {
					t.Fatalf("NewSnapshot = %v, want a decode error", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) || len(s.Turns) != tc.turns {
				t.Fatalf("NewSnapshot = %d turns, %v; want %d, %v", len(s.Turns), err, tc.turns, tc.wantErr)
			}
			if tc.turns > 0 && (s.Turns[0].Debug != nil || s.Turns[1].Debug == nil || s.Turns[1].Debug.System != "sys") {
				t.Errorf("turns = %+v", s.Turns)
			}
		})
	}
}

func TestSnapshotTextGivesTheLastTurnInFull(t *testing.T) {
	t.Parallel()
	first := chat.TurnDebug{System: "old system", Tools: []string{"filter_library"},
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Comedies?"}},
		Rounds: []chat.RoundDebug{{Reply: ai.Message{Role: ai.RoleAssistant, Text: "Here."},
			Usage: chat.UsageDebug{InputTokens: 100, OutputTokens: 5}}}}
	last := chat.TurnDebug{System: "new system", Tools: []string{"filter_library"}, Window: 262144, History: 168850,
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Comedies?"}, {Role: ai.RoleAssistant, Text: "Here."}, {Role: ai.RoleUser, Text: "Older ones?"}},
		Rounds: []chat.RoundDebug{
			{Reply: ai.Message{Role: ai.RoleAssistant, ToolCalls: []ai.ToolCall{{ID: "c1", Name: "filter_library", Input: json.RawMessage(`{ "decade": 1920 }`)}}},
				Results: []ai.ToolResult{{ID: "c1", Name: "filter_library", Output: json.RawMessage(`{"cards": []}`)}},
				Usage:   chat.UsageDebug{InputTokens: 300, OutputTokens: 12, CacheReadTokens: 200}},
			{Request: []ai.Message{{Role: ai.RoleUser, Text: "Draft it as JSON."}},
				Reply: ai.Message{Role: ai.RoleAssistant, Text: "None, sorry."}, Usage: chat.UsageDebug{InputTokens: 320, OutputTokens: 4}},
		},
		Error: "the model gave up"}
	s, err := chat.NewSnapshot("Old comedies", "anthropic claude-sonnet-5-5", []store.ChatTurnRecord{
		{MessageID: "gone", Text: "Hello"},
		{MessageID: "a", Text: "Comedies?", Debug: debugJSON(t, first)},
		{MessageID: "b", Text: "Older ones?", Debug: debugJSON(t, last)},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := s.Text(time.Date(2026, 12, 13, 3, 50, 0, 0, time.UTC))
	for _, want := range []string{
		"Chat: Old comedies\n",
		"Saved: 2026-12-13 03:50 UTC\n",
		"Chat model when saved: anthropic claude-sonnet-5-5\n",
		"Turns: 3 (1 no longer kept)\n",
		"=== Turn 1 of 3 ===\nAsked: Hello\n(Not kept",
		// The earlier turn's system prompt differs, so it is given; its
		// tools match, so they are not.
		"=== Turn 2 of 3 ===\nAsked: Comedies?\n1 model call, 100 input and 5 output tokens\n\n--- System prompt ---\nold system\n\n--- Call 1",
		"=== Turn 3 of 3 ===\nAsked: Older ones?\n2 model calls, 620 input and 16 output tokens, of the input 200 read from the prompt cache and 0 written to it\nError: the model gave up\n",
		"--- System prompt ---\nnew system\n\n--- Tools ---\nfilter_library\n",
		// The budget it was sent with says how much room earlier turns had.
		"--- Conversation sent (after budgeting, as the first call sent it) ---\nContext window 262,144 tokens, room for earlier turns about 168,850\n[user] Comedies?\n[assistant] Here.\n[user] Older ones?\n",
		"[assistant]\n  call filter_library {\"decade\":1920}\n[tool]\n  result filter_library {\"cards\":[]}\n",
		"Sent without tools, instead of the conversation:\n[user] Draft it as JSON.\n[assistant] None, sorry.\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "--- Tools ---") != 1 || strings.Count(text, "--- Conversation sent") != 1 {
		t.Errorf("earlier turns repeat what the last turn gives:\n%s", text)
	}
}

func TestSaveSnapshotCopiesTheChatUpToATurn(t *testing.T) {
	ctx := context.Background()
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Reply: fakellm.Reply{Text: "Here."}}, {Reply: fakellm.Reply{Text: "Keaton"}}, {Reply: fakellm.Reply{Text: "More."}},
	}}, store.AIProvider{})
	e.stepsMayGoUnused = true
	for _, ask := range []string{"Something old", "And more?"} {
		if run := e.send(t, ask); run.Status != store.JobSucceeded {
			t.Fatalf("turn = %s %q", run.Status, run.Error)
		}
	}
	var asks []string
	for _, m := range e.messages(t) {
		if m.Role == "user" {
			asks = append(asks, m.ID)
		}
	}
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := chat.SaveSnapshot(ctx, a, asks[1])
	if err != nil || saved.Turns != 2 || saved.MessageID != asks[1] || saved.ConversationID != e.conv.ID {
		t.Fatalf("SaveSnapshot = %+v, %v", saved, err)
	}
	var snap chat.Snapshot
	if err := json.Unmarshal(saved.Snapshot, &snap); err != nil {
		t.Fatal(err)
	}
	// The model is named by its provider's type, never its key or address.
	if snap.Model != "openai_compatible fake-chat" || snap.Turns[0].Asked != "Something old" || snap.Turns[1].Debug == nil || snap.Title != saved.Title {
		t.Errorf("snapshot = %+v", snap)
	}
	if _, err := chat.SaveSnapshot(ctx, a, "no-such-message"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SaveSnapshot of an unknown message = %v, want ErrNotFound", err)
	}
}
