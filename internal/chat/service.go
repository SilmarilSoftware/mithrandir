package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// JobType is the job type of a chat turn. Its payload is the conversation ID.
const JobType = "chat.turn"

// ErrNoModel means no model is picked for the chat role.
var ErrNoModel = errors.New("no model is picked for chat; pick one in the model settings")

// Service takes the user's chat messages and runs each turn as a job.
type Service struct {
	Store *store.Store
	// Model returns the chat role's model, metered. It returns
	// store.ErrNotFound when no model is picked.
	Model func(ctx context.Context) (ai.Model, error)
	// Embed returns the embed role's model, for search_library. It returns
	// store.ErrNotFound when no model is picked.
	Embed func(ctx context.Context) (ai.EmbedModel, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
}

// Send saves the user's message to one of their conversations and queues a
// turn to answer it. While the user has a turn queued or running, in any
// conversation, it saves nothing and returns that run with store.ErrBusy.
// A message the chat model cannot take is ErrEmptyMessage or an
// *OverBudgetError, and no model is ErrNoModel.
func (s *Service) Send(ctx context.Context, tn *store.Tenant, conversationID, text string) (store.ChatMessage, store.JobRun, error) {
	p, _, err := s.Store.AIRoleProvider(ctx, ai.ModelRoleChat)
	if errors.Is(err, store.ErrNotFound) {
		return store.ChatMessage{}, store.JobRun{}, ErrNoModel
	}
	if err != nil {
		return store.ChatMessage{}, store.JobRun{}, err
	}
	if err := NewBudget(p.ContextTokens, fixedTokens).CheckUserMessage(text); err != nil {
		return store.ChatMessage{}, store.JobRun{}, err
	}
	msg, run, err := tn.StartChatTurn(ctx, conversationID, text, JobType)
	if err == nil && s.Wake != nil {
		s.Wake()
	}
	return msg, run, err
}

// Run is the job handler for JobType. A turn is not retried: its error,
// written for the user, fails the job, and the user can send again.
func (s *Service) Run(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return jobs.Permanent(fmt.Errorf("chat owner: %w", err))
	}
	conv, err := tn.Conversation(ctx, string(j.Payload))
	if err != nil {
		return jobs.Permanent(fmt.Errorf("chat conversation: %w", err))
	}
	turn, err := s.turn(ctx, tn, conv)
	if err != nil {
		return jobs.Permanent(err)
	}
	stored, err := tn.ChatMessages(ctx, conv.ID)
	if err != nil {
		return jobs.Permanent(err)
	}
	history := make([]ai.Message, 0, len(stored))
	for _, m := range stored {
		history = append(history, aiMessage(m))
	}
	runErr := turn.Run(ctx, history)
	// The aliases handed out are kept even when the turn failed, since the
	// saved tool results already show them.
	if err := tn.SaveChatAliases(ctx, conv.ID, turn.Session.Aliases.IDs()); err != nil {
		runErr = errors.Join(runErr, err)
	}
	if err := saveDebug(ctx, tn, conv.ID, stored, turn.Debug, runErr); err != nil {
		runErr = errors.Join(runErr, err)
	}
	return jobs.Permanent(runErr)
}

// saveDebug records what the turn sent to the model under the user message
// it answered, the last one of stored, failed turns included.
func saveDebug(ctx context.Context, tn *store.Tenant, conversationID string, stored []store.ChatMessage, d TurnDebug, runErr error) error {
	i := len(stored) - 1
	for i >= 0 && stored[i].Role != string(ai.RoleUser) {
		i--
	}
	if i < 0 {
		return nil
	}
	if runErr != nil {
		d.Error = runErr.Error()
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("encode chat turn debug: %w", err)
	}
	return tn.SaveChatTurnDebug(ctx, conversationID, stored[i].ID, raw, KeepDebugTurns)
}

// turn sets up the agent loop for a conversation.
func (s *Service) turn(ctx context.Context, tn *store.Tenant, conv store.Conversation) (*Turn, error) {
	lib, err := tn.Library(ctx, conv.LibraryID)
	if err != nil {
		return nil, fmt.Errorf("chat library: %w", err)
	}
	conn, err := tn.PlexConnection(ctx, lib.ConnectionID)
	if err != nil {
		return nil, fmt.Errorf("chat connection: %w", err)
	}
	model, err := s.Model(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNoModel
	}
	if err != nil {
		return nil, fmt.Errorf("chat model: %w", err)
	}
	ids, err := tn.ChatAliases(ctx, conv.ID)
	if err != nil {
		return nil, err
	}
	reg, err := NewRegistry(append(LibraryTools(), TurnTools()...)...)
	if err != nil {
		return nil, err
	}
	window := model.Capabilities().ContextTokens
	sess := NewSession(tn, conv.LibraryID, window, NewAliases(ids...))
	sess.Owner = conn.Role == store.PlexRoleOwner
	sess.Embed = s.Embed
	return &Turn{
		Model: model, Tools: reg, Session: sess, Budget: NewBudget(window, fixedTokens),
		Save: func(ctx context.Context, m ai.Message, u ai.Usage) (string, error) {
			saved, err := tn.AppendChatMessage(ctx, storeMessage(conv.ID, m, u))
			return saved.ID, err
		},
		SaveDraft: func(ctx context.Context, messageID string, d Draft) error {
			raw, err := json.Marshal(d)
			if err != nil {
				return err
			}
			_, err = tn.SaveChatDraft(ctx, conv.ID, messageID, raw)
			return err
		},
	}, nil
}

func storeMessage(conversationID string, m ai.Message, u ai.Usage) store.NewChatMessage {
	out := store.NewChatMessage{
		ConversationID: conversationID, Role: string(m.Role), Text: m.Text,
		InputTokens: int64(max(u.InputTokens, 0)), OutputTokens: int64(max(u.OutputTokens, 0)),
	}
	for _, c := range m.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, store.ToolCall{ID: c.ID, Name: c.Name, Input: c.Input})
	}
	for _, r := range m.ToolResults {
		out.ToolResults = append(out.ToolResults, store.ToolResult{CallID: r.ID, Name: r.Name, Output: r.Output})
	}
	return out
}

func aiMessage(m store.ChatMessage) ai.Message {
	out := ai.Message{Role: ai.Role(m.Role), Text: m.Text}
	for _, c := range m.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, ai.ToolCall{ID: c.ID, Name: c.Name, Input: c.Input})
	}
	for _, r := range m.ToolResults {
		out.ToolResults = append(out.ToolResults, ai.ToolResult{ID: r.CallID, Name: r.Name, Output: r.Output})
	}
	return out
}
