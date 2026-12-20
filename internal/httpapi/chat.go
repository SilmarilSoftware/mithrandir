package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// ConversationSummary is a conversation without its messages. It is exported
// only so that Huma documents the fields it adds to the detail by embedding.
type ConversationSummary struct {
	ID        string    `json:"id"`
	LibraryID string    `json:"libraryId"`
	Title     string    `json:"title" doc:"Empty until the conversation is titled"`
	SeedItem  string    `json:"seedItemId,omitempty" doc:"The library item the conversation was started from, if any"`
	SeedOut   string    `json:"seedOutputId,omitempty" doc:"The managed collection or playlist the conversation was started from, if any"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt" doc:"When the conversation was created or last got a message"`
}

// ConversationInLibrary is a conversation in the list across libraries,
// with its library's title.
type ConversationInLibrary struct {
	ConversationSummary
	LibraryTitle string `json:"libraryTitle"`
}

type listAllConversationsInput struct {
	Offset int `query:"offset" minimum:"0" default:"0"`
	Limit  int `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

type listAllConversationsOutput struct {
	Body struct {
		Conversations []ConversationInLibrary `json:"conversations" doc:"Most recently updated first"`
		Offset        int                     `json:"offset"`
		Limit         int                     `json:"limit"`
	}
}

type chatMessageJSON struct {
	ID           string             `json:"id"`
	Role         string             `json:"role" enum:"user,assistant,tool"`
	Text         string             `json:"text"`
	ToolCalls    []store.ToolCall   `json:"toolCalls" doc:"The tool calls an assistant message made"`
	ToolResults  []store.ToolResult `json:"toolResults" doc:"The results a tool message carries"`
	Results      []itemSummary      `json:"results,omitempty" doc:"Up to six live library items from the search or inspection results of a recent tool message, in result order"`
	InputTokens  int64              `json:"inputTokens"`
	OutputTokens int64              `json:"outputTokens"`
	ChatModel    string             `json:"chatModel,omitempty" doc:"On a person's message, the name of the chat model it was sent to; absent on older messages"`
	CreatedAt    time.Time          `json:"createdAt"`
}

type chatDraftJSON struct {
	ID         string          `json:"id"`
	MessageID  string          `json:"messageId" doc:"The message that produced the draft"`
	Draft      json.RawMessage `json:"draft" doc:"The draft the model produced"`
	Items      []itemSummary   `json:"items" doc:"The draft's items that are still in the library, in draft order"`
	ProposalID string          `json:"proposalId,omitempty" doc:"The proposal staged from the draft, once staged"`
	Deleted    bool            `json:"proposalDeleted,omitempty" doc:"True when the proposal staged from the draft was deleted; the draft can be staged again"`
	Replaced   bool            `json:"replaced,omitempty" doc:"True when a later draft in the conversation revised this one; it can no longer be staged"`
	CreatedAt  time.Time       `json:"createdAt"`
}

type conversationOutput struct {
	Body ConversationSummary
}

type conversationDetailOutput struct {
	Body struct {
		ConversationSummary
		Seed     *itemSummary      `json:"seed,omitempty" doc:"The item the conversation was started from, while it is still in the library"`
		SeedOut  *seedOutputJSON   `json:"seedOutput,omitempty" doc:"The managed collection or playlist the conversation was started from, while Mithrandir manages it and the user may see it"`
		Messages []chatMessageJSON `json:"messages" doc:"In order"`
		Drafts   []chatDraftJSON   `json:"drafts" doc:"Oldest first"`
		Context  *chatContextJSON  `json:"context,omitempty" doc:"How the next message would fill the picked chat model's context window; absent when no chat model is picked"`
	}
}

// chatContextJSON is how a conversation's next message would fill the
// picked chat model's context window, in estimated tokens.
type chatContextJSON struct {
	Percent        int    `json:"percent" doc:"How full the room for the instructions and earlier messages is, 0 to 100; at 100 older messages shed detail"`
	Model          string `json:"model" doc:"The picked chat model's name"`
	Window         int    `json:"window" doc:"The picked chat model's context window"`
	WindowSet      bool   `json:"windowSet" doc:"False when the model's provider has no context window set and Mithrandir assumes one"`
	Instructions   int    `json:"instructions" doc:"The system prompt and tools, as the chat budget counts them"`
	Words          int    `json:"words" doc:"Earlier messages' text, as the next message would send it"`
	Tools          int    `json:"tools" doc:"Earlier tool calls and results, such as search results, as the next message would send them"`
	Room           int    `json:"room" doc:"The most that earlier messages may take before older ones shed detail"`
	Reserved       int    `json:"reserved" doc:"The rest of the window, kept for the next message, its tool results and the reply"`
	Titles         int    `json:"titles" doc:"Earlier turns whose search results are cut to titles"`
	WordsOnly      int    `json:"wordsOnly" doc:"Earlier turns sent without their tool calls and results"`
	Dropped        int    `json:"dropped" doc:"Earliest turns left out"`
	TrimmedThrough string `json:"trimmedThrough,omitempty" doc:"The person's message whose turn is the newest to lose detail; absent when none has"`
}

func toChatContextJSON(u chat.Usage) *chatContextJSON {
	b := u.Budget
	return &chatContextJSON{
		Percent: u.Used(), Model: u.Model, Window: b.Window, WindowSet: u.WindowSet,
		Instructions: b.Fixed, Words: u.Words, Tools: u.Tools, Room: b.History,
		Reserved: max(0, b.Window-b.Fixed-b.History), Titles: u.Count(chat.KeptTitles),
		WordsOnly: u.Count(chat.KeptWords), Dropped: u.Count(chat.KeptNone), TrimmedThrough: u.TrimmedThrough,
	}
}

type createConversationInput struct {
	LibraryID string `path:"id" maxLength:"64"`
	Body      struct {
		Title        string `json:"title,omitempty" maxLength:"200" doc:"Optional; left empty for an automatic title later"`
		SeedItemID   string `json:"seedItemId,omitempty" maxLength:"64" doc:"Optional; an item of the library to start from, which the chat model is told about"`
		SeedOutputID string `json:"seedOutputId,omitempty" maxLength:"64" doc:"Optional; a managed collection or playlist of the library to start from, which the chat model is told about"`
	}
}

// seedOutputJSON is the managed output a conversation was started from.
type seedOutputJSON struct {
	ID    string `json:"id"`
	Kind  string `json:"kind" enum:"collection,playlist"`
	Title string `json:"title"`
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

type sendMessageInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct {
		Text string `json:"text" maxLength:"65536" doc:"The user's message; the chat model's budget may allow less"`
	}
}

type sendMessageOutput struct {
	Body struct {
		Message chatMessageJSON `json:"message" doc:"The saved user message"`
		Job     events.Job      `json:"job" doc:"The queued chat.turn job that answers it"`
	}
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
	}, d.createConversation)

	huma.Register(api, huma.Operation{
		OperationID: "listConversations", Method: http.MethodGet, Path: "/api/v1/libraries/{id}/conversations",
		Summary: "A page of a library's conversations, most recently updated first", Tags: tags, Errors: errs,
	}, d.listConversations)

	huma.Register(api, huma.Operation{
		OperationID: "listAllConversations", Method: http.MethodGet, Path: "/api/v1/conversations",
		Summary: "A page of the user's conversations in every library, most recently updated first", Tags: tags,
		Description: "Leaves out conversations in libraries on servers the user can no longer reach.",
		Errors:      []int{http.StatusUnauthorized, http.StatusBadGateway},
	}, d.listAllConversations)

	huma.Register(api, huma.Operation{
		OperationID: "getConversation", Method: http.MethodGet, Path: "/api/v1/conversations/{id}",
		Summary: "One conversation with its messages and drafts", Tags: tags, Errors: errs,
	}, d.getConversation)

	huma.Register(api, huma.Operation{
		OperationID: "sendChatMessage", Method: http.MethodPost, Path: "/api/v1/conversations/{id}/messages",
		Summary: "Send a message; a chat.turn job answers it", Tags: tags, DefaultStatus: http.StatusAccepted,
		Description: "Answers 409 while the user has a chat turn queued or running, in any conversation, or when no chat model is picked; " +
			"422 for an empty message or one over the chat model's budget.",
		Errors: append(errs, http.StatusConflict, http.StatusUnprocessableEntity),
	}, d.sendChatMessage)

	huma.Register(api, huma.Operation{
		OperationID: "deleteConversation", Method: http.MethodDelete, Path: "/api/v1/conversations/{id}",
		Summary: "Delete a conversation with its messages and drafts; staged proposals stay", Tags: tags,
		Errors: errs, DefaultStatus: http.StatusNoContent,
	}, d.deleteConversation)

	registerChatStage(api, d)
	registerChatModelPicks(api, d)
}

// createConversation serves POST /api/v1/libraries/{id}/conversations.
func (d Deps) createConversation(ctx context.Context, in *createConversationInput) (*conversationOutput, error) {
	p, conn, err := libraryAccess(ctx, d, in.LibraryID)
	if err != nil {
		return nil, err
	}
	if d.PublicDemo != nil && in.Body.Title != "" {
		return nil, demoRefused(demoRenameMessage)
	}
	if in.Body.SeedOutputID != "" {
		// A collection exists only for the server owner, as on its own page.
		if _, ok := seedOutput(ctx, p.Tenant, conn, in.Body.SeedOutputID); !ok {
			return nil, huma.Error404NotFound("no such library, item or collection")
		}
	}
	seed := store.ConversationSeed{ItemID: in.Body.SeedItemID, OutputID: in.Body.SeedOutputID}
	c, err := p.Tenant.CreateSeededConversation(ctx, in.LibraryID, in.Body.Title, seed)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("no such library, item or collection")
	}
	if err != nil {
		return nil, internalError(ctx, d, "create conversation", err)
	}
	d.Chat.WarmSearch(ctx, p.Tenant, in.LibraryID)
	return &conversationOutput{Body: toConversationJSON(c)}, nil
}

// listConversations serves GET /api/v1/libraries/{id}/conversations.
func (d Deps) listConversations(ctx context.Context, in *listConversationsInput) (*listConversationsOutput, error) {
	p, _, err := libraryAccess(ctx, d, in.LibraryID)
	if err != nil {
		return nil, err
	}
	// The library's chat page is opening: have its search ready.
	d.Chat.WarmSearch(ctx, p.Tenant, in.LibraryID)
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
}

// listAllConversations serves GET /api/v1/conversations.
func (d Deps) listAllConversations(ctx context.Context, in *listAllConversationsInput) (*listAllConversationsOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	conns, err := reachableConnections(ctx, d, p)
	if err != nil {
		return nil, err
	}
	list, err := p.Tenant.ConversationsOnConnections(ctx, conns, in.Offset, in.Limit)
	if err != nil {
		return nil, internalError(ctx, d, "list conversations", err)
	}
	out := &listAllConversationsOutput{}
	out.Body.Offset, out.Body.Limit = in.Offset, in.Limit
	out.Body.Conversations = make([]ConversationInLibrary, 0, len(list))
	for _, c := range list {
		out.Body.Conversations = append(out.Body.Conversations, ConversationInLibrary{
			ConversationSummary: toConversationJSON(c.Conversation), LibraryTitle: c.LibraryTitle,
		})
	}
	return out, nil
}

// getConversation serves GET /api/v1/conversations/{id}.
func (d Deps) getConversation(ctx context.Context, in *conversationIDInput) (*conversationDetailOutput, error) {
	p, c, err := conversationAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	d.Chat.WarmSearch(ctx, p.Tenant, c.LibraryID)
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
	if c.SeedItemID != "" {
		live, err := p.Tenant.LiveItems(ctx, c.LibraryID, []string{c.SeedItemID})
		if err != nil {
			return nil, internalError(ctx, d, "get chat seed", err)
		}
		for _, it := range live {
			out.Body.Seed = &itemSummary{ID: it.ID, Title: it.Title, Year: it.Year}
		}
	}
	if c.SeedOutputID != "" {
		_, conn, err := libraryAccess(ctx, d, c.LibraryID)
		if err != nil {
			return nil, err
		}
		if o, ok := seedOutput(ctx, p.Tenant, conn, c.SeedOutputID); ok {
			out.Body.SeedOut = &seedOutputJSON{ID: o.ID, Kind: o.Kind, Title: o.Title}
		}
	}
	out.Body.Messages = make([]chatMessageJSON, 0, len(msgs))
	for _, m := range msgs {
		out.Body.Messages = append(out.Body.Messages, toChatMessageJSON(m))
	}
	if err := addChatResults(ctx, p.Tenant, c, out.Body.Messages); err != nil {
		return nil, internalError(ctx, d, "list chat result items", err)
	}
	out.Body.Drafts, err = draftsJSON(ctx, p.Tenant, c.LibraryID, drafts)
	if err != nil {
		return nil, internalError(ctx, d, "list chat draft items", err)
	}
	if d.Chat != nil {
		switch u, err := d.Chat.Usage(ctx, p.Tenant, msgs); {
		case errors.Is(err, chat.ErrNoModel):
		case err != nil:
			return nil, internalError(ctx, d, "measure chat context", err)
		default:
			out.Body.Context = toChatContextJSON(u)
		}
	}
	return out, nil
}

// sendChatMessage serves POST /api/v1/conversations/{id}/messages.
func (d Deps) sendChatMessage(ctx context.Context, in *sendMessageInput) (*sendMessageOutput, error) {
	p, c, err := conversationAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	if err := d.demoChatRefusal(in.Body.Text); err != nil {
		return nil, err
	}
	m, run, err := d.Chat.Send(ctx, p.Tenant, c.ID, in.Body.Text)
	switch {
	case errors.Is(err, store.ErrBusy):
		// The refusal names the running reply's job, so the page can hold
		// the message until that job ends and send it then.
		return nil, huma.NewError(http.StatusConflict, "a chat reply is still running; wait for it to finish",
			&huma.ErrorDetail{Message: "a chat reply is running", Location: "job", Value: run.ID})
	case errors.Is(err, chat.ErrNoModel):
		return nil, huma.Error409Conflict(err.Error())
	case errors.Is(err, chat.ErrEmptyMessage), errors.Is(err, chat.ErrOverBudget):
		return nil, huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such conversation")
	case err != nil:
		return nil, internalError(ctx, d, "send chat message", err)
	}
	out := &sendMessageOutput{}
	out.Body.Message, out.Body.Job = toChatMessageJSON(m), jobJSON(run)
	return out, nil
}

// deleteConversation serves DELETE /api/v1/conversations/{id}.
func (d Deps) deleteConversation(ctx context.Context, in *conversationIDInput) (*struct{}, error) {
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
}

// reachableConnections returns the IDs of the user's connections whose
// access is fresh, checking stale ones again. A server plex.tv no longer
// lists for the user is left out; a failed check fails the whole call.
func reachableConnections(ctx context.Context, d Deps, p auth.Principal) ([]string, error) {
	conns, err := p.Tenant.PlexConnections(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list connections", err)
	}
	ids := make([]string, 0, len(conns))
	for _, c := range conns {
		if _, err := entitled(ctx, d, p, c.ID); err != nil {
			var se huma.StatusError
			if errors.As(err, &se) && se.GetStatus() == http.StatusNotFound {
				continue
			}
			return nil, err
		}
		ids = append(ids, c.ID)
	}
	return ids, nil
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

func toChatMessageJSON(m store.ChatMessage) chatMessageJSON {
	return chatMessageJSON{
		ID: m.ID, Role: m.Role, Text: m.Text, ToolCalls: m.ToolCalls, ToolResults: m.ToolResults,
		InputTokens: m.InputTokens, OutputTokens: m.OutputTokens, ChatModel: m.Model.Name, CreatedAt: m.CreatedAt,
	}
}

// seedOutput returns a managed output the user may start a chat from or see
// as a chat's seed: a live one of theirs, and a collection only while Plex
// reports them as the server owner. Errors count as not found.
func seedOutput(ctx context.Context, tn *store.Tenant, conn store.PlexConnection, id string) (store.ManagedOutput, bool) {
	o, err := tn.ManagedOutput(ctx, id)
	if err != nil || (o.Kind == string(proposals.TargetCollection) && conn.Role != store.PlexRoleOwner) {
		return store.ManagedOutput{}, false
	}
	return o, true
}

func toConversationJSON(c store.Conversation) ConversationSummary {
	return ConversationSummary{ID: c.ID, LibraryID: c.LibraryID, Title: c.Title, SeedItem: c.SeedItemID, SeedOut: c.SeedOutputID, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

// draftsJSON answers with drafts and the titles of their items that are
// still in the library, looked up in one query.
func draftsJSON(ctx context.Context, tn *store.Tenant, libraryID string, drafts []store.ChatDraft) ([]chatDraftJSON, error) {
	itemIDs := make([][]string, len(drafts))
	var all []string
	seen := map[string]bool{}
	for i, dr := range drafts {
		var parsed struct {
			Items []string `json:"items"`
		}
		if json.Unmarshal(dr.Draft, &parsed) == nil {
			itemIDs[i] = parsed.Items
		}
		for _, id := range itemIDs[i] {
			if !seen[id] {
				seen[id] = true
				all = append(all, id)
			}
		}
	}
	live, err := tn.LiveItems(ctx, libraryID, all)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]itemSummary, len(live))
	for _, it := range live {
		byID[it.ID] = itemSummary{ID: it.ID, Title: it.Title, Year: it.Year}
	}
	replaced := chat.Replaced(drafts)
	out := make([]chatDraftJSON, 0, len(drafts))
	for i, dr := range drafts {
		items := make([]itemSummary, 0, len(itemIDs[i]))
		for _, id := range itemIDs[i] {
			if it, ok := byID[id]; ok {
				items = append(items, it)
			}
		}
		out = append(out, chatDraftJSON{
			ID: dr.ID, MessageID: dr.MessageID, Draft: dr.Draft, Items: items, ProposalID: dr.ProposalID,
			Deleted: dr.ProposalDeleted, Replaced: replaced[dr.ID] && dr.ProposalID == "", CreatedAt: dr.CreatedAt,
		})
	}
	return out, nil
}
