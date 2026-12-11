package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type deleteRejectedProposalsInput struct {
	State   string `query:"state" required:"true" enum:"rejected" doc:"Must be rejected: only rejected proposals can be deleted"`
	Library string `query:"library" maxLength:"64" doc:"Only proposals of this library"`
}

type deleteRejectedProposalsOutput struct {
	Body struct {
		Deleted int `json:"deleted" doc:"How many rejected proposals were deleted"`
	}
}

// registerProposalDelete adds deleting rejected proposals, one or all that
// the Rejected tab lists. Nothing in Plex changes. Auto-categorize keeps
// its verdicts in categorize_verdicts, so a deleted proposal's group is not
// suggested again.
func registerProposalDelete(api huma.API, d Deps) {
	tags := []string{"proposals"}
	errs := []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway}

	huma.Register(api, huma.Operation{
		OperationID: "deleteProposal", Method: http.MethodDelete, Path: "/api/v1/proposals/{id}",
		Summary: "Delete a rejected proposal with its items; nothing in Plex changes", Tags: tags,
		Errors: append(errs, http.StatusConflict), DefaultStatus: http.StatusNoContent,
	}, d.deleteProposal)

	huma.Register(api, huma.Operation{
		OperationID: "deleteRejectedProposals", Method: http.MethodDelete, Path: "/api/v1/proposals",
		Summary: "Delete every rejected proposal the list across libraries shows, optionally of one library",
		Description: "Without library, collection proposals count only on a server Plex last reported the user " +
			"owns, as listAllProposals lists them; naming a library checks again with Plex.",
		Tags: tags, Errors: errs,
	}, d.deleteRejectedProposals)
}

// deleteProposal serves DELETE /api/v1/proposals/{id}.
func (d Deps) deleteProposal(ctx context.Context, in *proposalIDInput) (*struct{}, error) {
	p, pr, _, err := proposalAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	if pr.State != string(proposals.Rejected) {
		return nil, huma.Error409Conflict("only a rejected proposal can be deleted")
	}
	switch err := p.Tenant.DeleteRejectedProposal(ctx, pr.ID); {
	case errors.Is(err, store.ErrStateChanged):
		return nil, huma.Error409Conflict("the proposal changed; reload it and try again")
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such proposal")
	case err != nil:
		return nil, internalError(ctx, d, "delete proposal", err)
	}
	return nil, nil
}

// deleteRejectedProposals serves DELETE /api/v1/proposals.
func (d Deps) deleteRejectedProposals(ctx context.Context, in *deleteRejectedProposalsInput) (*deleteRejectedProposalsOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	target := ""
	if in.Library != "" {
		_, conn, err := libraryAccess(ctx, d, in.Library)
		if err != nil {
			return nil, err
		}
		if conn.Role != store.PlexRoleOwner {
			target = string(proposals.TargetPlaylist)
		}
	}
	n, err := p.Tenant.DeleteRejectedProposals(ctx, in.Library, target)
	if err != nil {
		return nil, internalError(ctx, d, "delete rejected proposals", err)
	}
	out := &deleteRejectedProposalsOutput{}
	out.Body.Deleted = n
	return out, nil
}
