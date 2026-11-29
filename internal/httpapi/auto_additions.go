package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// autoAddition is a film a collection's auto-apply rule added.
type autoAddition struct {
	ID          string    `json:"id" doc:"The addition's ID, for undoing it"`
	OutputID    string    `json:"outputId" doc:"The managed collection the film joined"`
	OutputTitle string    `json:"outputTitle"`
	LibraryID   string    `json:"libraryId"`
	ItemID      string    `json:"itemId" doc:"The film"`
	ItemTitle   string    `json:"itemTitle"`
	ItemYear    int       `json:"itemYear,omitempty"`
	AddedAt     time.Time `json:"addedAt"`
}

func toAutoAddition(a store.AutoAddition) autoAddition {
	return autoAddition{
		ID: a.ID, OutputID: a.OutputID, OutputTitle: a.OutputTitle, LibraryID: a.LibraryID,
		ItemID: a.ItemID, ItemTitle: a.ItemTitle, ItemYear: a.ItemYear, AddedAt: a.CreatedAt,
	}
}

type autoAdditionInput struct {
	ID string `path:"id"`
}

type undoAutoAdditionOutput struct {
	Body struct {
		Job events.Job `json:"job" doc:"The output.update job that takes the film out of the collection"`
	}
}

// registerAutoAdditionUndo adds undoing a film an auto-apply rule added: the
// route queues the normal update of the collection without the film.
func registerAutoAdditionUndo(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID:   "undoAutoAddition",
		Method:        http.MethodPost,
		Path:          "/api/v1/auto-additions/{id}/undo",
		Summary:       "Take a film an auto-apply rule added back out of its collection: queue the update that removes it in Plex",
		Description:   "Access is checked as for updating the collection. The addition leaves Home's list at once; the film leaves Plex when the job succeeds. 409 while an update or delete of the collection is queued or running, or when the film is its only one.",
		Tags:          []string{"outputs"},
		DefaultStatus: http.StatusAccepted,
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusBadGateway,
		},
	}, func(ctx context.Context, in *autoAdditionInput) (*undoAutoAdditionOutput, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in to continue")
		}
		a, err := p.Tenant.AutoAddition(ctx, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("no such addition")
		}
		if err != nil {
			d.Logger.ErrorContext(ctx, "get auto addition", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		if _, _, _, err := outputAccess(ctx, d, a.OutputID); err != nil {
			return nil, err
		}
		run, err := d.Outputs.UndoAutoAddition(ctx, p.Tenant, a.ID)
		switch {
		case errors.Is(err, outputs.ErrUpdateRunning):
			return nil, huma.Error409Conflict("an update of this collection is already running; wait for it to finish")
		case errors.Is(err, outputs.ErrDeleteRunning):
			return nil, huma.Error409Conflict("this collection is being deleted")
		case errors.Is(err, outputs.ErrNoItems):
			return nil, huma.Error409Conflict("this film is the collection's only one; delete the collection instead")
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such addition")
		case err != nil:
			d.Logger.ErrorContext(ctx, "undo auto addition", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		out := &undoAutoAdditionOutput{}
		out.Body.Job = jobJSON(run)
		return out, nil
	})
}
