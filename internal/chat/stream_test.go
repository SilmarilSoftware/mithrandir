package chat_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// untitled starts a new conversation with no title and makes it the one
// e.send talks to.
func (e *turnEnv) untitled(t *testing.T) {
	t.Helper()
	conv, err := e.tn.CreateConversation(context.Background(), e.conv.LibraryID, "")
	if err != nil {
		t.Fatal(err)
	}
	e.conv = conv
}

// chatEvents returns the chat events sub has received so far.
func chatEvents(t *testing.T, sub *events.Subscription) []events.Chat {
	t.Helper()
	var out []events.Chat
	for {
		select {
		case ev, open := <-sub.Events():
			if !open {
				t.Fatal("the subscription was dropped")
			}
			if c, ok := ev.(events.Chat); ok {
				out = append(out, c)
			}
		default:
			return out
		}
	}
}

// sequence is the kinds of evs with the tool name of tool events, and one
// "token" for each run of token chunks.
func sequence(evs []events.Chat) string {
	var out []string
	for _, ev := range evs {
		switch {
		case ev.Kind == events.ChatToken && len(out) > 0 && out[len(out)-1] == events.ChatToken:
		case ev.Tool != "":
			out = append(out, ev.Kind+":"+ev.Tool)
		default:
			out = append(out, ev.Kind)
		}
	}
	return strings.Join(out, " ")
}

func TestTurnStreamsItsStepsAndTitlesTheConversation(t *testing.T) {
	ctx := context.Background()
	for _, streaming := range []bool{true, false} {
		t.Run(fmt.Sprintf("streaming=%v", streaming), func(t *testing.T) {
			script, err := fakellm.LoadFile("../../testdata/fakellm/chat-turn-draft.json")
			if err != nil {
				t.Fatal(err)
			}
			script.Steps = append(script.Steps, fakellm.Step{
				Expect: fakellm.Expect{LastUserContains: "Make me a Buster Keaton collection"},
				Reply:  fakellm.Reply{Text: "\"Buster Keaton Classics\"\n"},
			})
			e := setupTurn(t, script, store.AIProvider{ContextTokens: 8192, Streaming: streaming})
			e.untitled(t)
			sub := e.events.Subscribe(e.tn.UserID())
			defer sub.Close()

			if run := e.send(t, "Make me a Buster Keaton collection"); run.Status != store.JobSucceeded {
				t.Fatalf("turn = %s %q", run.Status, run.Error)
			}
			evs := chatEvents(t, sub)
			want := "tool_started:filter_library tool_finished:filter_library tool_started:draft_proposal tool_finished:draft_proposal draft token title finished"
			if got := sequence(evs); got != want {
				t.Fatalf("events = %s\nwant     %s", got, want)
			}

			msgs := e.messages(t)
			saved, err := e.tn.ChatDrafts(ctx, e.conv.ID)
			if err != nil || len(saved) != 1 {
				t.Fatalf("drafts = %+v, %v", saved, err)
			}
			var reply strings.Builder
			chunks := 0
			for _, ev := range evs {
				if ev.ConversationID != e.conv.ID || ev.MessageID != msgs[0].ID {
					t.Errorf("event %+v is not for conversation %s, message %s", ev, e.conv.ID, msgs[0].ID)
				}
				switch ev.Kind {
				case events.ChatToken:
					reply.WriteString(ev.Text)
					chunks++
				case events.ChatToolFinished:
					if ev.Tool == "filter_library" && ev.Summary != "3 items" {
						t.Errorf("filter_library summary = %q, want 3 items", ev.Summary)
					}
					if strings.Contains(ev.Summary, "The General") {
						t.Errorf("summary %q carries the raw result", ev.Summary)
					}
				case events.ChatToolStarted:
					if ev.Tool == "filter_library" && !strings.Contains(ev.Summary, "Buster Keaton") {
						t.Errorf("filter_library started summary = %q", ev.Summary)
					}
				case events.ChatDraft:
					if ev.DraftID != saved[0].ID {
						t.Errorf("draft event = %q, want %q", ev.DraftID, saved[0].ID)
					}
				case events.ChatTitle:
					if ev.Title != "Buster Keaton Classics" {
						t.Errorf("title event = %q", ev.Title)
					}
				}
			}
			// The streamed reply is the saved one: in many chunks when the
			// model streams, in one when it does not.
			if last := msgs[len(msgs)-1].Text; reply.String() != last {
				t.Errorf("streamed reply = %q, want %q", reply.String(), last)
			}
			if streaming && chunks < 2 || !streaming && chunks != 1 {
				t.Errorf("reply came in %d chunks", chunks)
			}
			if conv, _ := e.tn.Conversation(ctx, e.conv.ID); conv.Title != "Buster Keaton Classics" {
				t.Errorf("title = %q", conv.Title)
			}
		})
	}
}

func TestFailedTurnStreamsTheErrorAndTitlesFromTheMessage(t *testing.T) {
	ctx := context.Background()
	var steps []fakellm.Step
	for range chat.MaxRounds {
		steps = append(steps, fakellm.Step{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{
			{Name: "filter_library", Arguments: json.RawMessage(`{"genre":"Comedy"}`)},
		}}})
	}
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: steps}, store.AIProvider{})
	e.untitled(t)
	sub := e.events.Subscribe(e.tn.UserID())
	defer sub.Close()

	if run := e.send(t, "  Find   every silent comedy we own, please and thank you"); run.Status != store.JobFailed {
		t.Fatalf("turn = %s, want failed", run.Status)
	}
	evs := chatEvents(t, sub)
	if n := len(evs); n < 2 || evs[n-2].Kind != events.ChatTitle || evs[n-1].Kind != events.ChatFailed ||
		evs[n-1].Error != chat.ErrTooManyRounds.Error() {
		t.Fatalf("events = %s, last %+v", sequence(evs), evs[len(evs)-1])
	}
	// No model call for the title of a failed turn: the message's first
	// words stand in.
	const want = "Find every silent comedy we own"
	if conv, _ := e.tn.Conversation(ctx, e.conv.ID); conv.Title != want || evs[len(evs)-2].Title != want {
		t.Errorf("title = %q, event %q, want %q", conv.Title, evs[len(evs)-2].Title, want)
	}
}

// replyModel answers every call with text, or fails with err.
type replyModel struct {
	text string
	err  error
}

func (m replyModel) Capabilities() ai.Capabilities { return ai.Capabilities{} }

func (m replyModel) Chat(context.Context, ai.Request) (*ai.Response, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &ai.Response{Text: m.text}, nil
}

func TestTitle(t *testing.T) {
	const msg = "Make me a collection of every Buster Keaton feature in the library"
	tests := []struct {
		name  string
		model replyModel
		want  string
	}{
		{"model title", replyModel{text: "Buster Keaton Features"}, "Buster Keaton Features"},
		{"quotes and prefix trimmed", replyModel{text: "Title: \"Keaton's Silents\".\nThis title covers..."}, "Keaton's Silents"},
		{"model fails", replyModel{err: errors.New("down")}, "Make me a collection of every"},
		{"empty answer", replyModel{text: " \n "}, "Make me a collection of every"},
		{"long answer clipped", replyModel{text: strings.Repeat("Keaton ", 20)},
			"Keaton Keaton Keaton Keaton Keaton Keaton Keaton Keaton"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := chat.Title(context.Background(), tt.model, msg); got != tt.want {
				t.Errorf("Title = %q, want %q", got, tt.want)
			}
		})
	}
}

// The page shows a reply as in progress until its title is written, so the
// title call asks a thinking model not to think first.
func TestTitleAsksForNoThinking(t *testing.T) {
	m := &requestModel{}
	chat.Title(context.Background(), m, "Which Buster Keaton movies are in my library?")
	if !m.req.NoThinking {
		t.Error("the title request leaves thinking on")
	}
}

// requestModel records the last request.
type requestModel struct {
	replyModel
	req ai.Request
}

func (m *requestModel) Chat(ctx context.Context, req ai.Request) (*ai.Response, error) {
	m.req = req
	return m.replyModel.Chat(ctx, req)
}

// failConversationWrites makes every later write of column on chat
// conversations fail, through a trigger added on a second connection.
func (e *turnEnv) failConversationWrites(t *testing.T, column string) {
	t.Helper()
	conn, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_%[1]s BEFORE UPDATE OF %[1]s ON chat_conversations
BEGIN SELECT RAISE(ABORT, 'disk on fire'); END`, column)
	if _, err := conn.Exec(trigger); err != nil {
		t.Fatal(err)
	}
}

// A turn whose reply and draft were saved stands when a bookkeeping write
// after it fails: the conversation's title or its aliases.
func TestBookkeepingFailureKeepsAFinishedTurn(t *testing.T) {
	const want = "tool_started:filter_library tool_finished:filter_library tool_started:draft_proposal tool_finished:draft_proposal draft token finished"
	for _, tt := range []struct {
		column   string
		untitled bool
	}{
		{"title", true},
		{"item_aliases", false},
	} {
		t.Run(tt.column, func(t *testing.T) {
			script, err := fakellm.LoadFile("../../testdata/fakellm/chat-turn-draft.json")
			if err != nil {
				t.Fatal(err)
			}
			if tt.untitled {
				script.Steps = append(script.Steps, fakellm.Step{
					Expect: fakellm.Expect{LastUserContains: "Make me a Buster Keaton collection"},
					Reply:  fakellm.Reply{Text: "Buster Keaton Classics"},
				})
			}
			e := setupTurn(t, script, store.AIProvider{ContextTokens: 8192})
			if tt.untitled {
				e.untitled(t)
			}
			e.failConversationWrites(t, tt.column)
			sub := e.events.Subscribe(e.tn.UserID())
			defer sub.Close()

			if run := e.send(t, "Make me a Buster Keaton collection"); run.Status != store.JobSucceeded {
				t.Fatalf("turn = %s %q, want succeeded", run.Status, run.Error)
			}
			if got := sequence(chatEvents(t, sub)); got != want {
				t.Fatalf("events = %s\nwant     %s", got, want)
			}
			if n := len(drafts(t, e)); n != 1 {
				t.Errorf("drafts = %d, want 1", n)
			}
		})
	}
}
