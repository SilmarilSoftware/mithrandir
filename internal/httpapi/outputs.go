package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type applyOutput struct {
	Body struct {
		Job     events.Job `json:"job"`
		Started bool       `json:"started" doc:"False when an apply of this proposal was already queued or running"`
	}
}

// registerApply adds applying an approved proposal. The route only queues
// the output.apply job; the job writes to Plex.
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
		switch {
		case errors.Is(err, outputs.ErrUnsupportedTarget):
			return nil, huma.Error422UnprocessableEntity("only collection proposals can be applied for now")
		case errors.Is(err, outputs.ErrNotApproved):
			return nil, huma.Error409Conflict("only an approved proposal can be applied")
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such proposal")
		case err != nil:
			d.Logger.ErrorContext(ctx, "start apply", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		out := &applyOutput{}
		out.Body.Job, out.Body.Started = jobJSON(run), started
		return out, nil
	})
}
