package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// Conversation is one chat about one library. SeedItemID is the item it
// was started from, or empty; SeedOutputID the managed output, or empty.
type Conversation struct {
	ID, LibraryID, Title, SeedItemID, SeedOutputID string
	CreatedAt, UpdatedAt                           time.Time
}

// ConversationSeed is what a conversation is started from: one of the
// library's live items, one of its live managed outputs, both or neither.
type ConversationSeed struct {
	ItemID, OutputID string
}

// ToolCall is one native tool call an assistant message made. Input is the
// JSON arguments the model sent.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ToolResult is the answer to one tool call, kept on a tool message. Output
// is the JSON the tool returned, an error included.
type ToolResult struct {
	CallID string          `json:"callId"`
	Name   string          `json:"name"`
	Output json.RawMessage `json:"output"`
}

// NewChatMessage is a message to add at the end of a conversation. Role is
// user, assistant or tool.
type NewChatMessage struct {
	ConversationID, Role, Text string
	ToolCalls                  []ToolCall
	ToolResults                []ToolResult
	InputTokens, OutputTokens  int64
	// Model is, on a person's message, the chat model it was sent to.
	Model ChatPick
}

// ChatMessage is a stored message. Position orders a conversation's
// messages from 0.
type ChatMessage struct {
	ID, ConversationID, Role, Text string
	Position                       int64
	ToolCalls                      []ToolCall
	ToolResults                    []ToolResult
	InputTokens, OutputTokens      int64
	// Model is, on a person's message, the chat model it was sent to; zero
	// on the model's messages and on messages from before people picked.
	Model     ChatPick
	CreatedAt time.Time
}

// ChatDraft is a proposal draft the model produced in a conversation.
// ProposalID is set once the draft is staged. ProposalDeleted is true when
// the proposal it was staged as has been deleted since.
type ChatDraft struct {
	ID, ConversationID, MessageID, ProposalID string
	ProposalDeleted                           bool
	Draft                                     json.RawMessage
	CreatedAt, UpdatedAt                      time.Time
}

// CreateConversation starts a conversation in one of the user's libraries.
func (t *Tenant) CreateConversation(ctx context.Context, libraryID, title string) (Conversation, error) {
	return t.CreateSeededConversation(ctx, libraryID, title, ConversationSeed{})
}

// CreateSeededConversation starts a conversation in one of the user's
// libraries from a seed. A library, seed item or seed output the user
// cannot see in that library is ErrNotFound.
func (t *Tenant) CreateSeededConversation(ctx context.Context, libraryID, title string, seed ConversationSeed) (Conversation, error) {
	id := t.s.newID()
	n, err := t.s.q.CreateChatConversation(ctx, db.CreateChatConversationParams{
		ID: id, Title: title, Now: t.s.nowMillis(), LibraryID: libraryID, UserID: t.userID,
		SeedItemID:   sql.NullString{String: seed.ItemID, Valid: seed.ItemID != ""},
		SeedOutputID: sql.NullString{String: seed.OutputID, Valid: seed.OutputID != ""},
	})
	if err := rowsOrNotFound("create conversation", n, err); err != nil {
		return Conversation{}, err
	}
	return t.Conversation(ctx, id)
}

// Conversation returns one of the user's conversations.
func (t *Tenant) Conversation(ctx context.Context, id string) (Conversation, error) {
	row, err := t.s.q.GetChatConversation(ctx, db.GetChatConversationParams{ID: id, UserID: t.userID})
	if err != nil {
		return Conversation{}, notFound("conversation", err)
	}
	return conversationFromRow(row), nil
}

// TitleConversation gives one of the user's conversations a title if it has
// none yet, and reports whether it did.
func (t *Tenant) TitleConversation(ctx context.Context, id, title string) (bool, error) {
	n, err := t.s.q.TitleChatConversation(ctx, db.TitleChatConversationParams{Title: title, ID: id, UserID: t.userID})
	if err != nil {
		return false, fmt.Errorf("title conversation: %w", err)
	}
	return n > 0, nil
}

// Conversations lists a page of a library's conversations, the most recently
// updated first. A foreign library has none.
func (t *Tenant) Conversations(ctx context.Context, libraryID string, offset, limit int) ([]Conversation, error) {
	rows, err := t.s.q.ListChatConversations(ctx, db.ListChatConversationsParams{
		LibraryID: libraryID, UserID: t.userID, Off: int64(offset), Lim: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	out := make([]Conversation, 0, len(rows))
	for _, r := range rows {
		out = append(out, conversationFromRow(r))
	}
	return out, nil
}

// ConversationInLibrary is a conversation with its library's title.
type ConversationInLibrary struct {
	Conversation
	LibraryTitle string
}

// ConversationsOnConnections lists a page of the user's conversations in
// every library on connectionIDs, the most recently updated first. No
// connections means no conversations.
func (t *Tenant) ConversationsOnConnections(ctx context.Context, connectionIDs []string, offset, limit int) ([]ConversationInLibrary, error) {
	if len(connectionIDs) == 0 {
		return []ConversationInLibrary{}, nil
	}
	ids, err := json.Marshal(connectionIDs)
	if err != nil {
		return nil, fmt.Errorf("encode connection ids: %w", err)
	}
	rows, err := t.s.q.ListChatConversationsOnConnections(ctx, db.ListChatConversationsOnConnectionsParams{
		UserID: t.userID, ConnectionIds: string(ids), Off: int64(offset), Lim: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list conversations on connections: %w", err)
	}
	out := make([]ConversationInLibrary, 0, len(rows))
	for _, r := range rows {
		out = append(out, ConversationInLibrary{
			Conversation: Conversation{
				ID: r.ID, LibraryID: r.LibraryID, Title: r.Title, SeedItemID: r.SeedItemID.String, SeedOutputID: r.SeedOutputID.String,
				CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
			},
			LibraryTitle: r.LibraryTitle,
		})
	}
	return out, nil
}

// DeleteConversation deletes one of the user's conversations with its
// messages and drafts. Proposals staged from its drafts stay.
func (t *Tenant) DeleteConversation(ctx context.Context, id string) error {
	n, err := t.s.q.DeleteChatConversation(ctx, db.DeleteChatConversationParams{ID: id, UserID: t.userID})
	return rowsOrNotFound("delete conversation", n, err)
}

// AppendChatMessage adds a message after the conversation's last one and
// returns it.
func (t *Tenant) AppendChatMessage(ctx context.Context, m NewChatMessage) (ChatMessage, error) {
	var out ChatMessage
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		var err error
		out, err = t.appendChatMessage(ctx, q, m)
		return err
	})
	return out, err
}

// ErrBusy means the user already has an AI request queued or running.
var ErrBusy = errors.New("store: an AI request of this user is already running")

// StartChatTurn adds the user's message to a conversation and queues a job of
// jobType for it, whose payload is the conversation ID, in one transaction.
// If the user already has a queued or running job of jobType, in any
// conversation, nothing is saved and it returns that run with ErrBusy.
func (t *Tenant) StartChatTurn(ctx context.Context, conversationID, text string, model ChatPick, jobType string) (ChatMessage, JobRun, error) {
	active := func(q *db.Queries) (string, error) {
		row, err := q.GetActiveTenantJobRunOfType(ctx, db.GetActiveTenantJobRunOfTypeParams{UserID: nullString(t.userID), Type: jobType})
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("find active job run: %w", err)
		}
		return row.ID, nil
	}
	var msg ChatMessage
	insertRun := t.insertJobRun(ctx, jobType, []byte(conversationID), false)
	run, created, err := t.s.enqueueJob(ctx, jobType, active, func(q *db.Queries, id, messageID string) error {
		var err error
		if msg, err = t.appendChatMessage(ctx, q, NewChatMessage{ConversationID: conversationID, Role: "user", Text: text, Model: model}); err != nil {
			return err
		}
		return insertRun(q, id, messageID)
	})
	switch {
	case err != nil:
		return ChatMessage{}, JobRun{}, err
	case !created:
		return ChatMessage{}, run, ErrBusy
	}
	return msg, run, nil
}

func (t *Tenant) appendChatMessage(ctx context.Context, q *db.Queries, m NewChatMessage) (ChatMessage, error) {
	calls, err := json.Marshal(emptyIfNil(m.ToolCalls))
	if err != nil {
		return ChatMessage{}, fmt.Errorf("encode tool calls: %w", err)
	}
	results, err := json.Marshal(emptyIfNil(m.ToolResults))
	if err != nil {
		return ChatMessage{}, fmt.Errorf("encode tool results: %w", err)
	}
	id, now := t.s.newID(), t.s.nowMillis()
	pos, err := q.AppendChatMessage(ctx, db.AppendChatMessageParams{
		ID: id, Role: m.Role, Text: m.Text, ToolCalls: string(calls), ToolResults: string(results),
		InputTokens: m.InputTokens, OutputTokens: m.OutputTokens,
		ChatProviderID: m.Model.ProviderID, ChatModel: m.Model.Model, ChatModelName: m.Model.Name, Now: now,
		ConversationID: m.ConversationID, UserID: t.userID,
	})
	if err != nil {
		return ChatMessage{}, notFound("append chat message", err)
	}
	if err := q.TouchChatConversation(ctx, db.TouchChatConversationParams{Now: now, ID: m.ConversationID, UserID: t.userID}); err != nil {
		return ChatMessage{}, fmt.Errorf("touch conversation: %w", err)
	}
	return ChatMessage{
		ID: id, ConversationID: m.ConversationID, Role: m.Role, Text: m.Text, Position: pos,
		ToolCalls: emptyIfNil(m.ToolCalls), ToolResults: emptyIfNil(m.ToolResults),
		InputTokens: m.InputTokens, OutputTokens: m.OutputTokens, Model: m.Model, CreatedAt: fromMillis(now),
	}, nil
}

// ChatAliases returns the item IDs of a conversation's aliases: alias n is
// element n-1.
func (t *Tenant) ChatAliases(ctx context.Context, conversationID string) ([]string, error) {
	row, err := t.s.q.GetChatConversation(ctx, db.GetChatConversationParams{ID: conversationID, UserID: t.userID})
	if err != nil {
		return nil, notFound("conversation", err)
	}
	var ids []string
	if err := json.Unmarshal([]byte(row.ItemAliases), &ids); err != nil {
		return nil, fmt.Errorf("decode chat aliases: %w", err)
	}
	return ids, nil
}

// SaveChatAliases replaces a conversation's aliases.
func (t *Tenant) SaveChatAliases(ctx context.Context, conversationID string, ids []string) error {
	raw, err := json.Marshal(emptyIfNil(ids))
	if err != nil {
		return fmt.Errorf("encode chat aliases: %w", err)
	}
	n, err := t.s.q.SaveChatAliases(ctx, db.SaveChatAliasesParams{ItemAliases: string(raw), ID: conversationID, UserID: t.userID})
	return rowsOrNotFound("save chat aliases", n, err)
}

// ChatMessages lists a conversation's messages in order. A foreign
// conversation has none.
func (t *Tenant) ChatMessages(ctx context.Context, conversationID string) ([]ChatMessage, error) {
	rows, err := t.s.q.ListChatMessages(ctx, db.ListChatMessagesParams{ConversationID: conversationID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list chat messages: %w", err)
	}
	out := make([]ChatMessage, 0, len(rows))
	for _, r := range rows {
		m := ChatMessage{
			ID: r.ID, ConversationID: r.ConversationID, Role: r.Role, Text: r.Text, Position: r.Position,
			InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CreatedAt: fromMillis(r.CreatedAt),
			Model: ChatPick{ProviderID: r.ChatProviderID, Model: r.ChatModel, Name: r.ChatModelName},
		}
		if err := json.Unmarshal([]byte(r.ToolCalls), &m.ToolCalls); err != nil {
			return nil, fmt.Errorf("decode tool calls: %w", err)
		}
		if err := json.Unmarshal([]byte(r.ToolResults), &m.ToolResults); err != nil {
			return nil, fmt.Errorf("decode tool results: %w", err)
		}
		out = append(out, m)
	}
	return out, nil
}

// DeleteChatMessagesAfter deletes the messages of one of the user's
// conversations that come after position, with their drafts, and returns how
// many it deleted. Proposals staged from those drafts stay. A foreign
// conversation loses nothing.
func (t *Tenant) DeleteChatMessagesAfter(ctx context.Context, conversationID string, position int64) (int64, error) {
	n, err := t.s.q.DeleteChatMessagesAfter(ctx, db.DeleteChatMessagesAfterParams{
		ConversationID: conversationID, UserID: t.userID, Position: position,
	})
	if err != nil {
		return 0, fmt.Errorf("delete chat messages: %w", err)
	}
	return n, nil
}

// SaveChatDraft keeps a proposal draft produced by one of the conversation's
// messages. draft must be a JSON object. It records the chat model the job
// run of ctx (WithJobRun) last called as the draft's author, or the chat
// role's model when it called none.
func (t *Tenant) SaveChatDraft(ctx context.Context, conversationID, messageID string, draft json.RawMessage) (ChatDraft, error) {
	id, now := t.s.newID(), t.s.nowMillis()
	n, err := t.s.q.CreateChatProposal(ctx, db.CreateChatProposalParams{
		ID: id, Draft: string(draft), Now: now, JobRunID: nullString(JobRunID(ctx)),
		MessageID: messageID, ConversationID: conversationID, UserID: t.userID,
	})
	if err := rowsOrNotFound("save chat draft", n, err); err != nil {
		return ChatDraft{}, err
	}
	return ChatDraft{
		ID: id, ConversationID: conversationID, MessageID: messageID, Draft: draft,
		CreatedAt: fromMillis(now), UpdatedAt: fromMillis(now),
	}, nil
}

// ChatDrafts lists a conversation's drafts, oldest first. A foreign
// conversation has none.
func (t *Tenant) ChatDrafts(ctx context.Context, conversationID string) ([]ChatDraft, error) {
	rows, err := t.s.q.ListChatProposals(ctx, db.ListChatProposalsParams{ConversationID: conversationID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list chat drafts: %w", err)
	}
	out := make([]ChatDraft, 0, len(rows))
	for _, r := range rows {
		out = append(out, ChatDraft{
			ID: r.ID, ConversationID: r.ConversationID, MessageID: r.MessageID, ProposalID: r.ProposalID.String,
			ProposalDeleted: r.ProposalDeletedAt.Valid, Draft: json.RawMessage(r.Draft), CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
		})
	}
	return out, nil
}

func conversationFromRow(r db.ChatConversation) Conversation {
	return Conversation{
		ID: r.ID, LibraryID: r.LibraryID, Title: r.Title, SeedItemID: r.SeedItemID.String, SeedOutputID: r.SeedOutputID.String,
		CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
}

func emptyIfNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// ChatDraft returns one of the user's drafts and the library of its
// conversation.
func (t *Tenant) ChatDraft(ctx context.Context, id string) (ChatDraft, string, error) {
	r, err := t.s.q.GetChatProposal(ctx, db.GetChatProposalParams{ID: id, UserID: t.userID})
	if err != nil {
		return ChatDraft{}, "", notFound("chat draft", err)
	}
	return ChatDraft{
		ID: r.ID, ConversationID: r.ConversationID, MessageID: r.MessageID, ProposalID: r.ProposalID.String,
		ProposalDeleted: r.ProposalDeletedAt.Valid, Draft: json.RawMessage(r.Draft), CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}, r.LibraryID, nil
}

// stageInRun creates a staged proposal from np in a run, with its items:
// a proposal to add them to np.OutputID when that is set. It returns
// ErrUnknownItem if an item is not in the run's library, and
// ErrUnknownOutput if np.OutputID is not a live managed collection of it.
func (t *Tenant) stageInRun(ctx context.Context, q *db.Queries, runID string, now int64, np NewProposal) (string, error) {
	id := t.s.newID()
	if np.OutputID != "" {
		n, err := q.CreateAddProposal(ctx, db.CreateAddProposalParams{
			ID: id, Title: np.Title, Explanation: np.Explanation, Now: now,
			RunID: runID, UserID: t.userID, OutputID: np.OutputID,
		})
		if err != nil {
			return "", fmt.Errorf("create add proposal: %w", err)
		}
		if n == 0 {
			return "", ErrUnknownOutput
		}
	} else {
		n, err := q.CreateProposal(ctx, db.CreateProposalParams{
			ID: id, Type: np.Type, Title: np.Title, Explanation: np.Explanation, Target: np.Target,
			Now: now, RunID: runID, UserID: t.userID,
		})
		if err := rowsOrNotFound("create proposal", n, err); err != nil {
			return "", err
		}
	}
	if err := t.insertProposalItems(ctx, q, id, np.ItemIDs); errors.Is(err, ErrNotFound) {
		return "", ErrUnknownItem
	} else if err != nil {
		return "", err
	}
	return id, nil
}

// errAlreadyStaged rolls back a staging that lost to another request.
var errAlreadyStaged = errors.New("chat draft already staged")

// StageChatDraft stages a draft as a proposal, in one transaction: a chat
// run in the conversation's library holding one staged proposal made from
// np (whose RunID is ignored), linked from the draft. A draft that is
// already staged gets no second proposal: it returns the existing one and
// created is false. It returns ErrUnknownItem if an item is not in the
// library, and ErrUnknownOutput if np.OutputID is set and is not a live
// managed collection of the library.
func (t *Tenant) StageChatDraft(ctx context.Context, draftID string, np NewProposal) (p Proposal, created bool, err error) {
	var proposalID string
	err = t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		draft, err := q.GetChatProposal(ctx, db.GetChatProposalParams{ID: draftID, UserID: t.userID})
		if err != nil {
			return notFound("chat draft", err)
		}
		if draft.ProposalID.Valid {
			proposalID = draft.ProposalID.String
			return nil
		}
		runID, now := t.s.newID(), t.s.nowMillis()
		n, err := q.CreateChatProposalRun(ctx, db.CreateChatProposalRunParams{
			ID: runID, Provider: draft.Provider, Model: draft.Model, Now: now, LibraryID: draft.LibraryID, UserID: t.userID,
		})
		if err := rowsOrNotFound("create proposal run", n, err); err != nil {
			return err
		}
		if proposalID, err = t.stageInRun(ctx, q, runID, now, np); err != nil {
			return err
		}
		n, err = q.LinkChatProposal(ctx, db.LinkChatProposalParams{ProposalID: nullString(proposalID), Now: now, ID: draftID, UserID: t.userID})
		if err != nil {
			return fmt.Errorf("link chat draft: %w", err)
		}
		if n == 0 {
			return errAlreadyStaged
		}
		created = true
		return nil
	})
	if errors.Is(err, errAlreadyStaged) {
		var d ChatDraft
		if d, _, err = t.ChatDraft(ctx, draftID); err == nil {
			proposalID, created = d.ProposalID, false
		}
	}
	if err != nil {
		return Proposal{}, false, err
	}
	p, err = t.Proposal(ctx, proposalID)
	return p, created, err
}
