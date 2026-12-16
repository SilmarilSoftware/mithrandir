package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type stageDraftOutput struct {
	Status int
	Body   proposalDetail
}

// registerChatStage adds staging a chat draft as a proposal. Like other
// collection proposals, a collection draft exists only for a user Plex
// currently reports as the server owner.
func registerChatStage(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "stageChatDraft", Method: http.MethodPost, Path: "/api/v1/chat-drafts/{id}/stage",
		Summary: "Stage a chat draft as a proposal for review", Tags: []string{"chat"}, DefaultStatus: http.StatusCreated,
		Description: "Creates a chat proposal run in the conversation's library with one staged proposal and answers 201 with it. " +
			"A draft that is already staged answers 200 with its proposal. A draft that adds films to an existing managed collection (its `outputId`) " +
			"stages a proposal to add them to it. 409 when a later draft in the conversation revised this one. " +
			"422 when an item is no longer in the library, or the collection was deleted.",
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusBadGateway},
	}, d.stageChatDraft)
}

// stageChatDraft serves POST /api/v1/chat-drafts/{id}/stage.
func (d Deps) stageChatDraft(ctx context.Context, in *conversationIDInput) (*stageDraftOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	draft, libraryID, err := p.Tenant.ChatDraft(ctx, in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("no such draft")
	}
	if err != nil {
		return nil, internalError(ctx, d, "get chat draft", err)
	}
	_, lib, conn, err := libraryAccessOf(ctx, d, libraryID)
	if err != nil {
		return nil, err
	}
	var dr chat.Draft
	if err := json.Unmarshal(draft.Draft, &dr); err != nil {
		return nil, internalError(ctx, d, "decode chat draft", err)
	}
	if dr.Target == proposals.TargetCollection && conn.Role != store.PlexRoleOwner {
		return nil, huma.Error404NotFound("no such draft")
	}
	if dr.Title == "" || len(dr.Items) == 0 || !slices.Contains(proposals.Types, dr.Type) ||
		(dr.Target != proposals.TargetCollection && dr.Target != proposals.TargetPlaylist) {
		return nil, huma.Error422UnprocessableEntity("this draft is incomplete and cannot be staged")
	}
	if dr.OutputID != "" && dr.Target != proposals.TargetCollection {
		return nil, huma.Error422UnprocessableEntity("this draft is incomplete and cannot be staged")
	}
	if draft.ProposalID == "" {
		all, err := p.Tenant.ChatDrafts(ctx, draft.ConversationID)
		if err != nil {
			return nil, internalError(ctx, d, "list chat drafts", err)
		}
		if chat.Replaced(all)[draft.ID] {
			return nil, huma.Error409Conflict("a newer version of this draft replaced it; send that one to review")
		}
	}
	pr, created, err := p.Tenant.StageChatDraft(ctx, draft.ID, store.NewProposal{
		Type: string(dr.Type), Title: dr.Title, Explanation: dr.Explanation, Target: string(dr.Target), ItemIDs: dr.Items,
		OutputID: dr.OutputID,
	})
	switch {
	case errors.Is(err, store.ErrUnknownItem):
		return nil, huma.Error422UnprocessableEntity("an item of this draft is no longer in the library")
	case errors.Is(err, store.ErrUnknownOutput):
		return nil, huma.Error422UnprocessableEntity("the collection this draft adds to is no longer managed by Mithrandir")
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such draft")
	case err != nil:
		return nil, internalError(ctx, d, "stage chat draft", err)
	}
	detail, err := proposalDetailOutput(ctx, d, p.Tenant, pr, lib)
	if err != nil {
		return nil, err
	}
	out := &stageDraftOutput{Status: http.StatusOK, Body: detail.Body}
	if created {
		out.Status = http.StatusCreated
	}
	return out, nil
}
