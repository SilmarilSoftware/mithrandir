package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type applyOutput struct {
	Body struct {
		Job     events.Job `json:"job"`
		Started bool       `json:"started" doc:"False when an apply of this proposal was already queued or running"`
	}
}

// registerApply adds applying an approved proposal, and adding a proposal to
// Plex in one step. The routes only queue the output.apply job; the job
// writes to Plex.
func registerApply(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID:   "applyProposal",
		Method:        http.MethodPost,
		Path:          "/api/v1/proposals/{id}/apply",
		Summary:       "Apply an approved collection proposal: queue the job that creates the collection in Plex",
		Tags:          []string{"proposals"},
		DefaultStatus: http.StatusAccepted,
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict,
			http.StatusUnprocessableEntity, http.StatusBadGateway,
		},
	}, func(ctx context.Context, in *proposalIDInput) (*applyOutput, error) {
		// proposalAccess checks fresh access to the server, and that Plex
		// reports a collection proposal's user as the server owner.
		p, pr, _, err := proposalAccess(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		run, started, err := d.Outputs.StartApply(ctx, p.Tenant, pr.ID)
		if err := applyError(ctx, d, err, ""); err != nil {
			return nil, err
		}
		out := &applyOutput{}
		out.Body.Job, out.Body.Started = jobJSON(run), started
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "addProposalToPlex",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/add-to-plex",
		Summary:     "Add a collection proposal to Plex in one step: approve it if it is staged, then queue its apply",
		Description: "A refused step is named in the error: an entry of `errors` with location `step` and value `approve` or `apply`. " +
			"If the apply step is refused after the approve step ran, the proposal stays approved.",
		Tags:          []string{"proposals"},
		DefaultStatus: http.StatusAccepted,
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict,
			http.StatusUnprocessableEntity, http.StatusBadGateway,
		},
	}, func(ctx context.Context, in *proposalIDInput) (*addToPlexOutput, error) {
		p, pr, _, err := proposalAccess(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		// Refuse a target that cannot be applied before approving anything.
		if pr.Target != string(proposals.TargetCollection) {
			return nil, applyError(ctx, d, outputs.ErrUnsupportedTarget, stepApply)
		}
		out := &addToPlexOutput{}
		if pr.State == string(proposals.Staged) {
			err := p.Tenant.SetProposalState(ctx, pr.ID, pr.State, string(proposals.Approved))
			switch {
			case errors.Is(err, store.ErrStateChanged):
				return nil, stepError(http.StatusConflict, stepApprove, "the proposal changed; reload it and try again")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("no such proposal")
			case err != nil:
				d.Logger.ErrorContext(ctx, "approve proposal", "err", err)
				return nil, huma.Error500InternalServerError("")
			}
			out.Body.Approved = true
		} else if pr.State == string(proposals.Rejected) {
			return nil, stepError(http.StatusConflict, stepApprove, "a rejected proposal cannot be added to Plex; stage or approve it first")
		}
		run, started, err := d.Outputs.StartApply(ctx, p.Tenant, pr.ID)
		if err := applyError(ctx, d, err, stepApply); err != nil {
			return nil, err
		}
		out.Body.Job, out.Body.Started = jobJSON(run), started
		return out, nil
	})
}

type addToPlexOutput struct {
	Body struct {
		Job      events.Job `json:"job"`
		Started  bool       `json:"started" doc:"False when an apply of this proposal was already queued or running"`
		Approved bool       `json:"approved" doc:"True when this request approved the proposal first"`
	}
}

// The steps of adding a proposal to Plex, as a refusal names them.
const (
	stepApprove = "approve"
	stepApply   = "apply"
)

// stepError is a refusal that names the step that refused, in an error
// detail with location "step". An empty step names none.
func stepError(status int, step, msg string) error {
	if step == "" {
		return huma.NewError(status, msg)
	}
	return huma.NewError(status, msg, &huma.ErrorDetail{Message: step + " refused", Location: "step", Value: step})
}

// applyError maps an error from StartApply to the API's answer, or nil.
func applyError(ctx context.Context, d Deps, err error, step string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, outputs.ErrUnsupportedTarget):
		return stepError(http.StatusUnprocessableEntity, step, "only collection proposals can be applied for now")
	case errors.Is(err, outputs.ErrNotApproved):
		return stepError(http.StatusConflict, step, "only an approved proposal can be applied")
	case errors.Is(err, store.ErrNotFound):
		return huma.Error404NotFound("no such proposal")
	default:
		d.Logger.ErrorContext(ctx, "start apply", "err", err)
		return huma.Error500InternalServerError("")
	}
}
