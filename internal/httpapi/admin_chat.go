package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type chatTurnMessage struct {
	Role        string             `json:"role" enum:"user,assistant,tool"`
	Text        string             `json:"text"`
	ToolCalls   []store.ToolCall   `json:"toolCalls"`
	ToolResults []store.ToolResult `json:"toolResults"`
}

type chatTurnRound struct {
	Request      []chatTurnMessage  `json:"request,omitempty" doc:"Set for a call that did not send the conversation: the last-try draft call, without tools"`
	Reply        chatTurnMessage    `json:"reply"`
	Results      []store.ToolResult `json:"results" doc:"The answers to the reply's tool calls, as the next round sent them"`
	InputTokens  int                `json:"inputTokens" doc:"Every input token, including those read from or written to the prompt cache"`
	OutputTokens int                `json:"outputTokens"`
	CacheRead    int                `json:"cacheReadTokens" doc:"Input tokens read from the host's prompt cache"`
	CacheWrite   int                `json:"cacheWriteTokens" doc:"Input tokens written to the host's prompt cache"`
}

// chatTurnDebugJSON is what one turn sent to the model. Each round with
// tools sent the system prompt, the named tools, and messages followed by
// the replies and results of the rounds before it.
type chatTurnDebugJSON struct {
	System   string            `json:"system"`
	Tools    []string          `json:"tools" doc:"The names of the tools each round offered"`
	Messages []chatTurnMessage `json:"messages" doc:"The conversation after budgeting, as the first round sent it"`
	Rounds   []chatTurnRound   `json:"rounds" doc:"The model calls, in order"`
	Error    string            `json:"error,omitempty" doc:"Why the turn failed, if it did"`
}

type chatDebugSnapshotTurn struct {
	MessageID string             `json:"messageId" doc:"The user message the turn answered"`
	Asked     string             `json:"asked" doc:"The user message's text"`
	Debug     *chatTurnDebugJSON `json:"debug,omitempty" doc:"Missing when the turn's debug was no longer kept"`
}

// ChatDebugSnapshotSummary is exported so huma keeps its fields where it is
// embedded.
type ChatDebugSnapshotSummary struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversationId"`
	MessageID      string    `json:"messageId" doc:"The user message Debug was pressed on"`
	Title          string    `json:"title" doc:"The chat's title when the snapshot was saved"`
	TurnCount      int       `json:"turnCount" doc:"How many turns the snapshot covers"`
	CreatedAt      time.Time `json:"createdAt"`
}

type chatDebugSnapshotOutput struct {
	Body struct {
		ChatDebugSnapshotSummary
		Model string                  `json:"model,omitempty" doc:"The chat model when the snapshot was saved"`
		Turns []chatDebugSnapshotTurn `json:"turns" doc:"The chat's turns, oldest first"`
		Text  string                  `json:"text" doc:"The whole snapshot as plain text, to copy into a bug report"`
	}
}

type chatDebugSettingsBody struct {
	Enabled bool `json:"enabled" doc:"Whether the admin's chat turns show a Debug button"`
}

type chatDebugSettingsOutput struct {
	Body chatDebugSettingsBody
}

type chatDebugSettingsInput struct {
	Body chatDebugSettingsBody
}

type chatDebugSnapshotsOutput struct {
	Body struct {
		Snapshots []ChatDebugSnapshotSummary `json:"snapshots" doc:"Newest first"`
	}
}

type createChatDebugSnapshotInput struct {
	Body struct {
		MessageID string `json:"messageId" maxLength:"64" doc:"The user message of the turn Debug was pressed on"`
	}
}

type createChatDebugSnapshotOutput struct {
	Body ChatDebugSnapshotSummary
}

type chatDebugSnapshotIDInput struct {
	ID string `path:"id" maxLength:"64"`
}

// registerAdminChat adds chat Debug: an admin's own switch for the Debug
// button on their chat turns, and the snapshots that button saves.
func registerAdminChat(api huma.API, d Deps) {
	tags := []string{"admin", "chat"}
	errs := []int{http.StatusUnauthorized, http.StatusNotFound}
	huma.Register(api, huma.Operation{
		OperationID: "getChatDebugSettings", Method: http.MethodGet, Path: "/api/v1/admin/chat-debug",
		Summary: "Whether the admin's chat turns show a Debug button", Tags: tags, Errors: errs,
	}, d.getChatDebugSettings)
	huma.Register(api, huma.Operation{
		OperationID: "setChatDebugSettings", Method: http.MethodPut, Path: "/api/v1/admin/chat-debug",
		Summary: "Turn the Debug button on the admin's chat turns on or off", Tags: tags, Errors: errs,
	}, d.setChatDebugSettings)
	huma.Register(api, huma.Operation{
		OperationID: "listChatDebugSnapshots", Method: http.MethodGet, Path: "/api/v1/admin/chat-debug/snapshots",
		Summary: "The admin's saved chat debug snapshots", Tags: tags, Errors: errs,
	}, d.listChatDebugSnapshots)
	huma.Register(api, huma.Operation{
		OperationID: "createChatDebugSnapshot", Method: http.MethodPost, Path: "/api/v1/admin/chat-debug/snapshots",
		Summary: "Save what a chat sent to the model, up to one turn",
		Description: "Copies what each turn of the admin's chat sent to the model, from the first user message to the one named. " +
			"Only the admin's last " + strconv.Itoa(chat.KeepDebugTurns) + " turns keep their debug; " +
			"a turn whose debug is gone is 409, and anyone else's message is 404.",
		Tags: tags, DefaultStatus: http.StatusCreated, Errors: append(errs, http.StatusConflict),
	}, d.createChatDebugSnapshot)
	huma.Register(api, huma.Operation{
		OperationID: "getChatDebugSnapshot", Method: http.MethodGet, Path: "/api/v1/admin/chat-debug/snapshots/{id}",
		Summary: "One saved chat debug snapshot", Tags: tags, Errors: errs,
	}, d.getChatDebugSnapshot)
	huma.Register(api, huma.Operation{
		OperationID: "deleteChatDebugSnapshot", Method: http.MethodDelete, Path: "/api/v1/admin/chat-debug/snapshots/{id}",
		Summary: "Delete one chat debug snapshot", Tags: tags, DefaultStatus: http.StatusNoContent, Errors: errs,
	}, d.deleteChatDebugSnapshot)
	huma.Register(api, huma.Operation{
		OperationID: "deleteChatDebugSnapshots", Method: http.MethodDelete, Path: "/api/v1/admin/chat-debug/snapshots",
		Summary: "Delete every chat debug snapshot of the admin's", Tags: tags, DefaultStatus: http.StatusNoContent, Errors: errs,
	}, d.deleteChatDebugSnapshots)
}

func (d Deps) getChatDebugSettings(ctx context.Context, _ *struct{}) (*chatDebugSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	on, err := a.ChatDebugEnabled(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "chat debug setting", err)
	}
	return &chatDebugSettingsOutput{Body: chatDebugSettingsBody{Enabled: on}}, nil
}

func (d Deps) setChatDebugSettings(ctx context.Context, in *chatDebugSettingsInput) (*chatDebugSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	if err := a.SetChatDebugEnabled(ctx, in.Body.Enabled); err != nil {
		return nil, storeError(ctx, d, "set chat debug setting", err)
	}
	return &chatDebugSettingsOutput{Body: in.Body}, nil
}

func (d Deps) listChatDebugSnapshots(ctx context.Context, _ *struct{}) (*chatDebugSnapshotsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	rows, err := a.ChatDebugSnapshots(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list chat debug snapshots", err)
	}
	out := &chatDebugSnapshotsOutput{}
	out.Body.Snapshots = make([]ChatDebugSnapshotSummary, 0, len(rows))
	for _, r := range rows {
		out.Body.Snapshots = append(out.Body.Snapshots, snapshotSummary(r))
	}
	return out, nil
}

func (d Deps) createChatDebugSnapshot(ctx context.Context, in *createChatDebugSnapshotInput) (*createChatDebugSnapshotOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	p, _ := auth.PrincipalFrom(ctx)
	saved, err := chat.SaveSnapshot(ctx, p.Tenant, a, in.Body.MessageID)
	if errors.Is(err, chat.ErrTurnNotRecorded) {
		return nil, huma.Error409Conflict("this turn's debug is no longer kept")
	}
	if err != nil {
		return nil, storeError(ctx, d, "save chat debug snapshot", err)
	}
	return &createChatDebugSnapshotOutput{Body: snapshotSummary(saved)}, nil
}

func (d Deps) getChatDebugSnapshot(ctx context.Context, in *chatDebugSnapshotIDInput) (*chatDebugSnapshotOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	row, err := a.ChatDebugSnapshot(ctx, in.ID)
	if err != nil {
		return nil, storeError(ctx, d, "chat debug snapshot", err)
	}
	var snap chat.Snapshot
	if err := json.Unmarshal(row.Snapshot, &snap); err != nil || len(snap.Turns) == 0 {
		return nil, internalError(ctx, d, "decode chat debug snapshot", errors.Join(err, errors.New("no turns")))
	}
	out := &chatDebugSnapshotOutput{}
	b := &out.Body
	b.ChatDebugSnapshotSummary, b.Model, b.Text = snapshotSummary(row), snap.Model, snap.Text(row.CreatedAt)
	b.Turns = make([]chatDebugSnapshotTurn, 0, len(snap.Turns))
	for _, t := range snap.Turns {
		turn := chatDebugSnapshotTurn{MessageID: t.MessageID, Asked: t.Asked}
		if t.Debug != nil {
			turn.Debug = turnDebugJSON(*t.Debug)
		}
		b.Turns = append(b.Turns, turn)
	}
	return out, nil
}

func (d Deps) deleteChatDebugSnapshot(ctx context.Context, in *chatDebugSnapshotIDInput) (*struct{}, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	if err := a.DeleteChatDebugSnapshot(ctx, in.ID); err != nil {
		return nil, storeError(ctx, d, "delete chat debug snapshot", err)
	}
	return nil, nil
}

func (d Deps) deleteChatDebugSnapshots(ctx context.Context, _ *struct{}) (*struct{}, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	if _, err := a.DeleteChatDebugSnapshots(ctx); err != nil {
		return nil, internalError(ctx, d, "delete chat debug snapshots", err)
	}
	return nil, nil
}

// storeError maps store.ErrNotFound to 404 and logs any other error as 500.
func storeError(ctx context.Context, d Deps, op string, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return huma.Error404NotFound("")
	}
	return internalError(ctx, d, op, err)
}

func snapshotSummary(s store.ChatDebugSnapshot) ChatDebugSnapshotSummary {
	return ChatDebugSnapshotSummary{ID: s.ID, ConversationID: s.ConversationID, MessageID: s.MessageID,
		Title: s.Title, TurnCount: s.Turns, CreatedAt: s.CreatedAt}
}

func turnDebugJSON(dbg chat.TurnDebug) *chatTurnDebugJSON {
	b := &chatTurnDebugJSON{System: dbg.System, Tools: nonNil(dbg.Tools), Messages: debugMessages(dbg.Messages), Error: dbg.Error}
	b.Rounds = make([]chatTurnRound, 0, len(dbg.Rounds))
	for _, r := range dbg.Rounds {
		b.Rounds = append(b.Rounds, chatTurnRound{
			Request: debugMessages(r.Request), Reply: debugMessage(r.Reply), Results: debugResults(r.Results),
			InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens,
			CacheRead: r.Usage.CacheReadTokens, CacheWrite: r.Usage.CacheWriteTokens,
		})
	}
	return b
}

func debugMessages(ms []ai.Message) []chatTurnMessage {
	out := make([]chatTurnMessage, 0, len(ms))
	for _, m := range ms {
		out = append(out, debugMessage(m))
	}
	return out
}

func debugMessage(m ai.Message) chatTurnMessage {
	out := chatTurnMessage{Role: string(m.Role), Text: m.Text, ToolCalls: []store.ToolCall{}, ToolResults: debugResults(m.ToolResults)}
	for _, c := range m.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, store.ToolCall{ID: c.ID, Name: c.Name, Input: c.Input})
	}
	return out
}

func debugResults(rs []ai.ToolResult) []store.ToolResult {
	out := make([]store.ToolResult, 0, len(rs))
	for _, r := range rs {
		out = append(out, store.ToolResult{CallID: r.ID, Name: r.Name, Output: r.Output})
	}
	return out
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
