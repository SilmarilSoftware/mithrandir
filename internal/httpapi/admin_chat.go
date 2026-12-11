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

type chatTurnDebugOutput struct {
	Body struct {
		MessageID      string            `json:"messageId" doc:"The user message the turn answered"`
		ConversationID string            `json:"conversationId"`
		CreatedAt      time.Time         `json:"createdAt" doc:"When the turn ended"`
		System         string            `json:"system"`
		Tools          []string          `json:"tools" doc:"The names of the tools each round offered"`
		Messages       []chatTurnMessage `json:"messages" doc:"The conversation after budgeting, as the first round sent it"`
		Rounds         []chatTurnRound   `json:"rounds" doc:"The model calls, in order"`
		Error          string            `json:"error,omitempty" doc:"Why the turn failed, if it did"`
	}
}

// registerAdminChat adds the prompt debug view: what one of the admin's own
// chat turns sent to the model.
func registerAdminChat(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getChatTurnDebug", Method: http.MethodGet, Path: "/api/v1/admin/chat-turns/{id}/debug",
		Summary: "What one of the admin's chat turns sent to the model",
		Description: "The turn is named by the user message it answered. Each round with tools sent the system prompt, " +
			"the named tools, and messages followed by the replies and results of the rounds before it. " +
			"Only the admin's last " + strconv.Itoa(chat.KeepDebugTurns) + " turns are kept; older ones, and anyone else's, are 404.",
		Tags:   []string{"admin", "chat"},
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, d.getChatTurnDebug)
}

// getChatTurnDebug serves GET /api/v1/admin/chat-turns/{id}/debug.
func (d Deps) getChatTurnDebug(ctx context.Context, in *conversationIDInput) (*chatTurnDebugOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	row, err := a.ChatTurnDebug(ctx, in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("no such chat turn")
	}
	if err != nil {
		return nil, internalError(ctx, d, "chat turn debug", err)
	}
	var dbg chat.TurnDebug
	if err := json.Unmarshal(row.Debug, &dbg); err != nil {
		return nil, internalError(ctx, d, "decode chat turn debug", err)
	}
	out := &chatTurnDebugOutput{}
	b := &out.Body
	b.MessageID, b.ConversationID, b.CreatedAt = row.MessageID, row.ConversationID, row.CreatedAt
	b.System, b.Tools, b.Messages, b.Error = dbg.System, nonNil(dbg.Tools), debugMessages(dbg.Messages), dbg.Error
	b.Rounds = make([]chatTurnRound, 0, len(dbg.Rounds))
	for _, r := range dbg.Rounds {
		b.Rounds = append(b.Rounds, chatTurnRound{
			Request: debugMessages(r.Request), Reply: debugMessage(r.Reply), Results: debugResults(r.Results),
			InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens,
			CacheRead: r.Usage.CacheReadTokens, CacheWrite: r.Usage.CacheWriteTokens,
		})
	}
	return out, nil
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
