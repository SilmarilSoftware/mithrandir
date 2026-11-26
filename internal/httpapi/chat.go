package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// ConversationSummary is a conversation without its messages. It is exported
// only so that Huma documents the fields it adds to the detail by embedding.
type ConversationSummary struct {
	ID        string    `json:"id"`
	LibraryID string    `json:"libraryId"`
	Title     string    `json:"title" doc:"Empty until the conversation is titled"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt" doc:"When the conversation was created or last got a message"`
}

type chatMessageJSON struct {
	ID           string             `json:"id"`
	Role         string             `json:"role" enum:"user,assistant,tool"`
	Text         string             `json:"text"`
	ToolCalls    []store.ToolCall   `json:"toolCalls" doc:"The tool calls an assistant message made"`
	ToolResults  []store.ToolResult `json:"toolResults" doc:"The results a tool message carries"`
	InputTokens  int64              `json:"inputTokens"`
	OutputTokens int64              `json:"outputTokens"`
	CreatedAt    time.Time          `json:"createdAt"`
}

type chatDraftJSON struct {
	ID         string          `json:"id"`
	MessageID  string          `json:"messageId" doc:"The message that produced the draft"`
	Draft      json.RawMessage `json:"draft" doc:"The draft the model produced"`
	ProposalID string          `json:"proposalId,omitempty" doc:"The proposal staged from the draft, once staged"`
	CreatedAt  time.Time       `json:"createdAt"`
}

type conversationOutput struct {
	Body ConversationSummary
}

type conversationDetailOutput struct {
	Body struct {
		ConversationSummary
		Messages []chatMessageJSON `json:"messages" doc:"In order"`
		Drafts   []chatDraftJSON   `json:"drafts" doc:"Oldest first"`
	}
}

type createConversationInput struct {
	LibraryID string `path:"id" maxLength:"64"`
	Body      struct {
		Title string `json:"title,omitempty" maxLength:"200" doc:"Optional; left empty for an automatic title later"`
	}
}

type listConversationsInput struct {
	LibraryID string `path:"id" maxLength:"64"`
	Offset    int    `query:"offset" minimum:"0" default:"0"`
	Limit     int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

type listConversationsOutput struct {
	Body struct {
		Conversations []ConversationSummary `json:"conversations" doc:"Most recently updated first"`
		Offset        int                   `json:"offset"`
		Limit         int                   `json:"limit"`
	}
}

type conversationIDInput struct {
	ID string `path:"id" maxLength:"64"`
}

// registerChat adds library-scoped chat conversations: create, list, open
// and delete. Every route checks the user's fresh access to the library's
// server; anything they cannot reach is 404.
func registerChat(api huma.API, d Deps) {
	tags := []string{"chat"}
	errs := []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway}
	huma.Register(api, huma.Operation{
		OperationID: "createConversation", Method: http.MethodPost, Path: "/api/v1/libraries/{id}/conversations",
		Summary: "Start a conversation about a library", Tags: tags, Errors: errs, DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *createConversationInput) (*conversationOutput, error) {
		p, _, err := libraryAccess(ctx, d, in.LibraryID)
		if err != nil {
			return nil, err
		}
		c, err := p.Tenant.CreateConversation(ctx, in.LibraryID, in.Body.Title)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("no such library")
		}
		if err != nil {
			return nil, internalError(ctx, d, "create conversation", err)
		}
		return &conversationOutput{Body: toConversationJSON(c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listConversations", Method: http.MethodGet, Path: "/api/v1/libraries/{id}/conversations",
		Summary: "A page of a library's conversations, most recently updated first", Tags: tags, Errors: errs,
	}, func(ctx context.Context, in *listConversationsInput) (*listConversationsOutput, error) {
		p, _, err := libraryAccess(ctx, d, in.LibraryID)
		if err != nil {
			return nil, err
		}
		list, err := p.Tenant.Conversations(ctx, in.LibraryID, in.Offset, in.Limit)
		if err != nil {
			return nil, internalError(ctx, d, "list conversations", err)
		}
		out := &listConversationsOutput{}
		out.Body.Offset, out.Body.Limit = in.Offset, in.Limit
		out.Body.Conversations = make([]ConversationSummary, 0, len(list))
		for _, c := range list {
			out.Body.Conversations = append(out.Body.Conversations, toConversationJSON(c))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getConversation", Method: http.MethodGet, Path: "/api/v1/conversations/{id}",
		Summary: "One conversation with its messages and drafts", Tags: tags, Errors: errs,
	}, func(ctx context.Context, in *conversationIDInput) (*conversationDetailOutput, error) {
		p, c, err := conversationAccess(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		msgs, err := p.Tenant.ChatMessages(ctx, c.ID)
		if err != nil {
			return nil, internalError(ctx, d, "list chat messages", err)
		}
		drafts, err := p.Tenant.ChatDrafts(ctx, c.ID)
		if err != nil {
			return nil, internalError(ctx, d, "list chat drafts", err)
		}
		out := &conversationDetailOutput{}
		out.Body.ConversationSummary = toConversationJSON(c)
		out.Body.Messages = make([]chatMessageJSON, 0, len(msgs))
		for _, m := range msgs {
			out.Body.Messages = append(out.Body.Messages, chatMessageJSON{
				ID: m.ID, Role: m.Role, Text: m.Text, ToolCalls: m.ToolCalls, ToolResults: m.ToolResults,
				InputTokens: m.InputTokens, OutputTokens: m.OutputTokens, CreatedAt: m.CreatedAt,
			})
		}
		out.Body.Drafts = make([]chatDraftJSON, 0, len(drafts))
		for _, dr := range drafts {
			out.Body.Drafts = append(out.Body.Drafts, chatDraftJSON{
				ID: dr.ID, MessageID: dr.MessageID, Draft: dr.Draft, ProposalID: dr.ProposalID, CreatedAt: dr.CreatedAt,
			})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteConversation", Method: http.MethodDelete, Path: "/api/v1/conversations/{id}",
		Summary: "Delete a conversation with its messages and drafts; staged proposals stay", Tags: tags,
		Errors: errs, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *conversationIDInput) (*struct{}, error) {
		p, c, err := conversationAccess(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		switch err := p.Tenant.DeleteConversation(ctx, c.ID); {
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such conversation")
		case err != nil:
			return nil, internalError(ctx, d, "delete conversation", err)
		}
		return nil, nil
	})
}

// conversationAccess returns one of the user's conversations if their
// access to its library's server is fresh. Anything else is 404.
func conversationAccess(ctx context.Context, d Deps, id string) (auth.Principal, store.Conversation, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return p, store.Conversation{}, huma.Error401Unauthorized("sign in to continue")
	}
	c, err := p.Tenant.Conversation(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return p, store.Conversation{}, huma.Error404NotFound("no such conversation")
	}
	if err != nil {
		return p, store.Conversation{}, internalError(ctx, d, "get conversation", err)
	}
	if _, _, err := libraryAccess(ctx, d, c.LibraryID); err != nil {
		return p, store.Conversation{}, err
	}
	return p, c, nil
}

func toConversationJSON(c store.Conversation) ConversationSummary {
	return ConversationSummary{ID: c.ID, LibraryID: c.LibraryID, Title: c.Title, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}
