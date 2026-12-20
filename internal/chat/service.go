package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// JobType is the job type of a chat turn. Its payload is the conversation ID.
const JobType = "chat.turn"

// ErrNoModel means no model is picked for the chat role.
var ErrNoModel = errors.New("no model is picked for chat; pick one in the model settings")

// Service takes the user's chat messages and runs each turn as a job.
type Service struct {
	Store *store.Store
	// Model returns the chat role's model, the default, metered. It returns
	// store.ErrNotFound when no model is picked.
	Model func(ctx context.Context) (ai.Model, error)
	// PickedModel returns the offered chat model a person sent their message
	// to, metered. It returns store.ErrNotFound once that model is no longer
	// offered, and the default answers instead. Nil answers every message
	// with the default.
	PickedModel func(ctx context.Context, pick store.ChatPick) (ai.Model, error)
	// Embed returns the embed role's model, for search_library. It returns
	// store.ErrNotFound when no model is picked.
	Embed func(ctx context.Context) (ai.EmbedModel, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
	// Events, if set, carries each turn's steps to the user's event
	// streams.
	Events *events.Broker
	// Logger reports writes that failed after a turn without failing it.
	// Nil discards them.
	Logger *slog.Logger
	// Vectors, if set, keeps libraries' vectors loaded for search_library
	// and similar_items between turns.
	Vectors *Vectors
}

// WarmSearch starts loading the vectors of the library's ready index, as a
// chat page opens, so its first search does not wait for them. It does
// nothing without Vectors or a ready index, and returns at once. A nil
// Service does nothing.
func (s *Service) WarmSearch(ctx context.Context, tn *store.Tenant, libraryID string) {
	if s == nil || s.Vectors == nil {
		return
	}
	ready, err := tn.ReadyEmbeddingIndex(ctx, libraryID)
	if err != nil {
		return
	}
	s.Vectors.Warm(tn, ready)
}

// Send saves the user's message to one of their conversations and queues a
// turn to answer it, with the chat model the user picked, else the default.
// While the user has a turn queued or running, in any conversation, it
// saves nothing and returns that run with store.ErrBusy. A message the chat
// model cannot take is ErrEmptyMessage or an *OverBudgetError, and no model
// is ErrNoModel.
func (s *Service) Send(ctx context.Context, tn *store.Tenant, conversationID, text string) (store.ChatMessage, store.JobRun, error) {
	pick, err := tn.ChatModelPick(ctx)
	var p store.AIProvider
	if err == nil {
		p, err = s.Store.OfferedChatProvider(ctx, pick.ProviderID, pick.Model)
	}
	if errors.Is(err, store.ErrNotFound) {
		return store.ChatMessage{}, store.JobRun{}, ErrNoModel
	}
	if err != nil {
		return store.ChatMessage{}, store.JobRun{}, err
	}
	if err := NewBudget(p.ContextTokens, fixedTokens).CheckUserMessage(text); err != nil {
		return store.ChatMessage{}, store.JobRun{}, err
	}
	msg, run, err := tn.StartChatTurn(ctx, conversationID, text, pick, JobType)
	if err == nil && s.Wake != nil {
		s.Wake()
	}
	return msg, run, err
}

// Usage is how a conversation's next message would fill the context window
// of the chat model the user has picked.
type Usage struct {
	Context
	// Model is the picked model's name. WindowSet is false when its provider
	// has no context window set and Budget.Window is a guess.
	Model     string
	WindowSet bool
	// TrimmedThrough is the ID of the user message whose turn is the newest
	// to lose detail, or empty when every earlier turn is sent whole.
	TrimmedThrough string
}

// Usage measures msgs, a conversation's stored messages, as the turn
// answering its next message would send them with the user's picked model.
// Mentions count as stored, not as the model reads them. No picked model is
// ErrNoModel.
func (s *Service) Usage(ctx context.Context, tn *store.Tenant, msgs []store.ChatMessage) (Usage, error) {
	pick, err := tn.ChatModelPick(ctx)
	var p store.AIProvider
	if err == nil {
		p, err = s.Store.OfferedChatProvider(ctx, pick.ProviderID, pick.Model)
	}
	if errors.Is(err, store.ErrNotFound) {
		return Usage{}, ErrNoModel
	}
	if err != nil {
		return Usage{}, err
	}
	history := make([]ai.Message, 0, len(msgs))
	var users []string // turn i starts at the user message users[i]
	for _, m := range msgs {
		history = append(history, aiMessage(m))
		if m.Role == string(ai.RoleUser) {
			users = append(users, m.ID)
		}
	}
	u := Usage{Context: NewBudget(p.ContextTokens, fixedTokens).Context(history), Model: pick.Name, WindowSet: p.ContextTokens > 0}
	for i, k := range u.Turns {
		if k != KeptAll && i < len(users) {
			u.TrimmedThrough = users[i]
		}
	}
	return u, nil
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
	stored, err := tn.ChatMessages(ctx, conv.ID)
	if err != nil {
		return jobs.Permanent(err)
	}
	if stored, err = dropCutOffRound(ctx, tn, conv.ID, stored); err != nil {
		return jobs.Permanent(err)
	}
	var first, last string  // the conversation's first user message and the one this turn answers
	var pick store.ChatPick // the chat model the last one was sent to
	history := make([]ai.Message, 0, len(stored))
	for _, m := range stored {
		history = append(history, aiMessage(m))
		if m.Role == string(ai.RoleUser) {
			last, pick = m.ID, m.Model
			if first == "" {
				first = PlainMentions(m.Text)
			}
		}
	}
	emit := func(ev events.Chat) {
		ev.ConversationID, ev.MessageID = conv.ID, last
		s.Events.Publish(j.UserID, ev)
	}
	runErr := s.runTurn(ctx, tn, conv, pick, last, history, emit)
	if conv.Title == "" {
		// A title that cannot be saved does not undo the turn: the
		// conversation stays untitled and the next turn tries again.
		if err := s.title(ctx, tn, conv.ID, pick, first, runErr == nil, emit); err != nil {
			s.warn(ctx, "save chat title", conv.ID, err)
		}
	}
	if runErr != nil {
		emit(events.Chat{Kind: events.ChatFailed, Error: runErr.Error()})
	} else {
		emit(events.Chat{Kind: events.ChatFinished})
	}
	return jobs.Permanent(runErr)
}

// dropCutOffRound deletes, with their drafts, the messages after the
// conversation's last user message and returns the rest. A turn answers the
// last user message, so messages after it were saved by an earlier attempt
// at this turn that a restart cut off; the rerun replaces them rather than
// showing the round twice.
func dropCutOffRound(ctx context.Context, tn *store.Tenant, conversationID string, stored []store.ChatMessage) ([]store.ChatMessage, error) {
	i := len(stored) - 1
	for i >= 0 && stored[i].Role != string(ai.RoleUser) {
		i--
	}
	if i < 0 || i == len(stored)-1 {
		return stored, nil
	}
	if _, err := tn.DeleteChatMessagesAfter(ctx, conversationID, stored[i].Position); err != nil {
		return nil, err
	}
	return stored[:i+1], nil
}

// runTurn sets up the agent loop and answers the conversation's last
// message, the user message messageID, under which it saves the turn's
// debug, failed turns included.
func (s *Service) runTurn(ctx context.Context, tn *store.Tenant, conv store.Conversation, pick store.ChatPick, messageID string, history []ai.Message, emit func(events.Chat)) error {
	turn, err := s.turn(ctx, tn, conv, pick)
	if err != nil {
		return err
	}
	turn.Emit = emit
	// The model reads each mention as @Title with a note on what it names.
	for i, m := range history {
		if m.Role != ai.RoleUser {
			continue
		}
		if history[i].Text, err = turn.Session.RenderMentions(ctx, m.Text); err != nil {
			return fmt.Errorf("chat mentions: %w", err)
		}
	}
	runErr := turn.Run(ctx, history)
	// The aliases handed out are kept even when the turn failed, since the
	// saved tool results already show them. Aliases that cannot be saved do
	// not fail the turn, whose messages and drafts are saved already and
	// would stay saved either way.
	if err := tn.SaveChatAliases(ctx, conv.ID, turn.Session.Aliases.IDs()); err != nil {
		s.warn(ctx, "save chat aliases", conv.ID, err)
	}
	if err := saveDebug(ctx, tn, conv.ID, messageID, turn.Debug, runErr); err != nil {
		runErr = errors.Join(runErr, err)
	}
	return runErr
}

// warn logs a write that failed after a turn.
func (s *Service) warn(ctx context.Context, msg, conversationID string, err error) {
	if s.Logger != nil {
		s.Logger.WarnContext(ctx, msg, "conversation", conversationID, "err", err)
	}
}

func saveDebug(ctx context.Context, tn *store.Tenant, conversationID, messageID string, d TurnDebug, runErr error) error {
	if messageID == "" {
		return nil
	}
	if runErr != nil {
		d.Error = errorDetail(runErr)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("encode chat turn debug: %w", err)
	}
	return tn.SaveChatTurnDebug(ctx, conversationID, messageID, raw, KeepDebugTurns)
}

// title names an untitled conversation after its first turn. The chat
// model names it after a turn that worked; after a failed one, or when the
// model gives no usable title, the first message's words stand in.
func (s *Service) title(ctx context.Context, tn *store.Tenant, conversationID string, pick store.ChatPick, first string, ask bool, emit func(events.Chat)) error {
	var model ai.Model
	if ask {
		model, _ = s.modelFor(ctx, pick) // without a model the fallback title stands in
	}
	title := Title(ctx, model, first)
	if title == "" {
		return nil
	}
	ok, err := tn.TitleConversation(ctx, conversationID, title)
	if ok {
		emit(events.Chat{Kind: events.ChatTitle, Title: title})
	}
	return err
}

// modelFor is the model that answers a message sent to pick: the pick while
// it is still offered, else the default. A message from before people
// picked has no pick and gets the default.
func (s *Service) modelFor(ctx context.Context, pick store.ChatPick) (ai.Model, error) {
	if pick.ProviderID != "" && s.PickedModel != nil {
		m, err := s.PickedModel(ctx, pick)
		if !errors.Is(err, store.ErrNotFound) {
			return m, err
		}
	}
	return s.Model(ctx)
}

// turn sets up the agent loop for a conversation, answering with the chat
// model the last message was sent to.
func (s *Service) turn(ctx context.Context, tn *store.Tenant, conv store.Conversation, pick store.ChatPick) (*Turn, error) {
	lib, err := tn.Library(ctx, conv.LibraryID)
	if err != nil {
		return nil, fmt.Errorf("chat library: %w", err)
	}
	conn, err := tn.PlexConnection(ctx, lib.ConnectionID)
	if err != nil {
		return nil, fmt.Errorf("chat connection: %w", err)
	}
	model, err := s.modelFor(ctx, pick)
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
	owner := conn.Role == store.PlexRoleOwner
	kind := media.Of(lib.MediaType)
	tools, base := append(LibraryTools(), TurnTools()...), SystemPromptFor(kind)
	if owner {
		tools, base = append(tools, CollectionTools()...), base+"\n"+AdditionPromptFor(kind)
	}
	reg, err := NewRegistry(tools...)
	if err != nil {
		return nil, err
	}
	window := model.Capabilities().ContextTokens
	sess := NewSession(tn, conv.LibraryID, window, NewAliases(ids...))
	sess.Owner = owner
	sess.Kind = kind
	sess.Embed = s.Embed
	sess.Vectors = s.Vectors
	saved, err := tn.ChatDrafts(ctx, conv.ID)
	if err != nil {
		return nil, err
	}
	sess.Drafts = CurrentDrafts(saved)
	system, err := seedPrompt(ctx, tn, conv, sess, base)
	if err != nil {
		return nil, err
	}
	part, err := sess.DraftsPrompt(ctx)
	if err != nil {
		return nil, fmt.Errorf("chat drafts: %w", err)
	}
	if part != "" {
		system += "\n" + part
	}
	return &Turn{
		System: system, Model: model, Tools: reg, Session: sess, Budget: NewBudget(window, fixedTokens),
		Save: func(ctx context.Context, m ai.Message, u ai.Usage) (string, error) {
			saved, err := tn.AppendChatMessage(ctx, storeMessage(conv.ID, m, u))
			return saved.ID, err
		},
		SaveDraft: func(ctx context.Context, messageID string, d Draft) (string, error) {
			raw, err := json.Marshal(d)
			if err != nil {
				return "", err
			}
			saved, err := tn.SaveChatDraft(ctx, conv.ID, messageID, raw)
			return saved.ID, err
		},
	}, nil
}

// seedPrompt is the system prompt of a conversation started from a managed
// output or an item: the base prompt, then the output's part (see
// Session.OutputSeed), then the seed item's card, with an alias handed out,
// so the model can name it and pass it to similar_items without searching
// for it. A seed that has left the library adds nothing.
func seedPrompt(ctx context.Context, tn *store.Tenant, conv store.Conversation, sess *Session, base string) (string, error) {
	prompt := base
	if conv.SeedOutputID != "" {
		part, err := sess.OutputSeed(ctx, conv.SeedOutputID)
		if err != nil {
			return "", fmt.Errorf("chat seed: %w", err)
		}
		if part != "" {
			prompt += "\n" + part
		}
	}
	if conv.SeedItemID == "" {
		return prompt, nil
	}
	d, err := tn.Item(ctx, conv.LibraryID, conv.SeedItemID)
	if errors.Is(err, store.ErrNotFound) {
		return prompt, nil
	}
	if err != nil {
		return "", fmt.Errorf("chat seed: %w", err)
	}
	card := candidates.Card(sess.Aliases.Alias(d.ID), candidateItem(d.LibraryItem), sess.Tier)
	return prompt + "\nThe user started this chat from this item; \"this\" and \"this " + sess.Kind.One + "\" mean it:\n" + card, nil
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
