package chat

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Snapshot is a saved copy of what a conversation's turns sent to the
// model, from its first user message to the one the admin pressed Debug
// on. It holds prompts, titles and tool results, never a provider key or a
// Plex token.
type Snapshot struct {
	Title string `json:"title"`
	// Model is the chat model when the snapshot was saved, such as
	// "anthropic claude-sonnet-5-5", or "" when none is set.
	Model string         `json:"model,omitempty"`
	Turns []SnapshotTurn `json:"turns"`
}

// SnapshotTurn is one user message and what the turn that answered it sent.
type SnapshotTurn struct {
	MessageID string `json:"messageId"`
	Asked     string `json:"asked"`
	// Debug is nil for a turn whose debug was no longer kept.
	Debug *TurnDebug `json:"debug,omitempty"`
}

// ErrTurnNotRecorded means the turn Debug was pressed on has no debug
// kept, so there is nothing to snapshot.
var ErrTurnNotRecorded = errors.New("chat: this turn's debug is no longer kept")

// SaveSnapshot saves a snapshot of the admin's conversation up to the user
// message messageID. It returns store.ErrNotFound unless the message is one
// of the admin's own, and ErrTurnNotRecorded when its turn's debug is gone.
func SaveSnapshot(ctx context.Context, tn *store.Tenant, a *store.Admin, messageID string) (store.ChatDebugSnapshot, error) {
	records, err := a.ChatDebugTurns(ctx, messageID)
	if err != nil {
		return store.ChatDebugSnapshot{}, err
	}
	conv, err := tn.Conversation(ctx, records[0].ConversationID)
	if err != nil {
		return store.ChatDebugSnapshot{}, err
	}
	model, err := chatModel(ctx, a)
	if err != nil {
		return store.ChatDebugSnapshot{}, err
	}
	snap, err := NewSnapshot(cmp.Or(conv.Title, "Untitled chat"), model, records)
	if err != nil {
		return store.ChatDebugSnapshot{}, err
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return store.ChatDebugSnapshot{}, fmt.Errorf("encode chat debug snapshot: %w", err)
	}
	return a.SaveChatDebugSnapshot(ctx, store.ChatDebugSnapshot{
		ConversationID: conv.ID, MessageID: messageID, Title: snap.Title, Turns: len(snap.Turns), Snapshot: raw,
	})
}

// NewSnapshot builds a snapshot from a conversation's user messages, oldest
// first, the last being the one Debug was pressed on.
func NewSnapshot(title, model string, records []store.ChatTurnRecord) (Snapshot, error) {
	if len(records) == 0 || records[len(records)-1].Debug == nil {
		return Snapshot{}, ErrTurnNotRecorded
	}
	s := Snapshot{Title: title, Model: model, Turns: make([]SnapshotTurn, 0, len(records))}
	for _, r := range records {
		t := SnapshotTurn{MessageID: r.MessageID, Asked: r.Text}
		if r.Debug != nil {
			var d TurnDebug
			if err := json.Unmarshal(r.Debug, &d); err != nil {
				return Snapshot{}, fmt.Errorf("decode chat turn debug: %w", err)
			}
			t.Debug = &d
		}
		s.Turns = append(s.Turns, t)
	}
	return s, nil
}

// chatModel names the admin's chat model by its provider's type, never by
// anything secret.
func chatModel(ctx context.Context, a *store.Admin) (string, error) {
	roles, err := a.AIRoleModels(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(roles, func(r store.AIRoleModel) bool { return r.Role == ai.ModelRoleChat })
	if i < 0 {
		return "", nil
	}
	p, err := a.AIProvider(ctx, roles[i].ProviderID)
	if errors.Is(err, store.ErrNotFound) {
		return roles[i].Model, nil
	}
	if err != nil {
		return "", err
	}
	return p.Type + " " + roles[i].Model, nil
}

// Text writes the snapshot as plain text, ready to paste into a bug report
// or another chat. The last turn comes in full: its system prompt, tools,
// the conversation it sent and its model calls. Earlier turns, whose
// messages the last turn sent again, give their model calls, and their
// system prompt and tools only where they differ from the last turn's.
func (s Snapshot) Text(saved time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Mithrandir chat debug snapshot\nChat: %s\nSaved: %s\n", s.Title, saved.UTC().Format("2006-01-02 15:04 MST"))
	if s.Model != "" {
		fmt.Fprintf(&b, "Chat model when saved: %s\n", s.Model)
	}
	missing := 0
	for _, t := range s.Turns {
		if t.Debug == nil {
			missing++
		}
	}
	fmt.Fprintf(&b, "Turns: %d", len(s.Turns))
	if missing > 0 {
		fmt.Fprintf(&b, " (%d no longer kept)", missing)
	}
	b.WriteString("\n")
	last := s.Turns[len(s.Turns)-1].Debug
	for i, t := range s.Turns {
		fmt.Fprintf(&b, "\n=== Turn %d of %d ===\nAsked: %s\n", i+1, len(s.Turns), t.Asked)
		if t.Debug == nil {
			fmt.Fprintf(&b, "(Not kept: Mithrandir keeps only your last %d turns.)\n", KeepDebugTurns)
			continue
		}
		writeTurn(&b, t.Debug, last)
	}
	return b.String()
}

// writeTurn writes one turn's debug; last is the snapshot's last turn.
func writeTurn(b *strings.Builder, d, last *TurnDebug) {
	fmt.Fprintf(b, "%s\n", d.Totals())
	if d.Error != "" {
		fmt.Fprintf(b, "Error: %s\n", d.Error)
	}
	full := d == last
	if full || d.System != last.System {
		fmt.Fprintf(b, "\n--- System prompt ---\n%s\n", d.System)
	}
	if full || !slices.Equal(d.Tools, last.Tools) {
		fmt.Fprintf(b, "\n--- Tools ---\n%s\n", strings.Join(d.Tools, ", "))
	}
	if full {
		b.WriteString("\n--- Conversation sent (after budgeting, as the first call sent it) ---\n")
		for _, m := range d.Messages {
			writeMessage(b, m)
		}
	}
	for j, r := range d.Rounds {
		fmt.Fprintf(b, "\n--- Call %d: %s ---\n", j+1, r.Usage.text())
		if len(r.Request) > 0 {
			b.WriteString("Sent without tools, instead of the conversation:\n")
			for _, m := range r.Request {
				writeMessage(b, m)
			}
		}
		writeMessage(b, r.Reply)
		if len(r.Results) > 0 {
			writeMessage(b, ai.Message{Role: ai.RoleTool, ToolResults: r.Results})
		}
	}
}

// Totals sums the turn's model calls in one line.
func (d *TurnDebug) Totals() string {
	var u UsageDebug
	for _, r := range d.Rounds {
		u.InputTokens += r.Usage.InputTokens
		u.OutputTokens += r.Usage.OutputTokens
		u.CacheReadTokens += r.Usage.CacheReadTokens
		u.CacheWriteTokens += r.Usage.CacheWriteTokens
	}
	calls := "calls"
	if len(d.Rounds) == 1 {
		calls = "call"
	}
	return fmt.Sprintf("%d model %s, %s", len(d.Rounds), calls, u.text())
}

func (u UsageDebug) text() string {
	s := fmt.Sprintf("%d input and %d output tokens", u.InputTokens, u.OutputTokens)
	if u.CacheReadTokens > 0 || u.CacheWriteTokens > 0 {
		s += fmt.Sprintf(", of the input %d read from the prompt cache and %d written to it", u.CacheReadTokens, u.CacheWriteTokens)
	}
	return s
}

func writeMessage(b *strings.Builder, m ai.Message) {
	fmt.Fprintf(b, "[%s]", m.Role)
	if m.Text != "" {
		fmt.Fprintf(b, " %s", m.Text)
	}
	b.WriteString("\n")
	for _, c := range m.ToolCalls {
		fmt.Fprintf(b, "  call %s %s\n", c.Name, compact(c.Input))
	}
	for _, r := range m.ToolResults {
		fmt.Fprintf(b, "  result %s %s\n", r.Name, compact(r.Output))
	}
}

// compact writes JSON on one line, or as it is when it is not JSON.
func compact(raw json.RawMessage) string {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}
