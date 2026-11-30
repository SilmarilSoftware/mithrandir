package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type jobIDInput struct {
	ID string `path:"id" maxLength:"64"`
}

type jobOutput struct {
	Body struct {
		Job events.Job `json:"job"`
	}
}

// registerJobs adds reading one of the user's jobs. The event stream holds
// no history, so a page following a job reads it here after reconnecting.
func registerJobs(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getJob",
		Method:      http.MethodGet,
		Path:        "/api/v1/jobs/{id}",
		Summary:     "One of the signed-in user's jobs, as its job event reports it",
		Description: "For catching up after the event stream reconnects. Another user's job, or an instance job, is 404.",
		Tags:        []string{"events"},
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *jobIDInput) (*jobOutput, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in to continue")
		}
		run, err := p.Tenant.JobRun(ctx, in.ID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such job")
		case err != nil:
			d.Logger.ErrorContext(ctx, "read job", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		out := &jobOutput{}
		out.Body.Job = jobJSON(run)
		return out, nil
	})
}
