package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type indexStatusOutput struct {
	Body struct {
		State         string      `json:"state" enum:"none,building,ready,failed" doc:"building while an index job is queued or running, failed when the last one failed, ready once an index is published, none otherwise"`
		ItemsEmbedded int         `json:"itemsEmbedded" doc:"Items with a current embedding: of the index being built while building or after a failed run, of the ready index otherwise"`
		ItemsTotal    int         `json:"itemsTotal" doc:"Items in that index"`
		Model         string      `json:"model,omitempty" doc:"The picked embed model, absent when none is picked"`
		Unavailable   string      `json:"unavailable,omitempty" doc:"Why the library is not indexed, when no embed model is picked"`
		Job           *events.Job `json:"job,omitempty" doc:"The queued or running index job, absent when there is none"`
		Error         string      `json:"error,omitempty" doc:"Why the last index job failed, when state is failed"`
		ReadyAt       *time.Time  `json:"readyAt,omitempty" doc:"When the ready index was published; a failed run leaves it in place"`
		Remaining     int         `json:"remainingSeconds,omitempty" doc:"About how many seconds the running index job needs to finish, at the pace it has kept; absent until it can tell"`
	}
}

// registerIndex adds the state of a library's semantic index.
func registerIndex(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getLibraryIndex",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/index",
		Summary:     "The state of a library's semantic index",
		Tags:        []string{"libraries"},
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, d.getLibraryIndex)
}

// getLibraryIndex serves GET /api/v1/libraries/{id}/index.
func (d Deps) getLibraryIndex(ctx context.Context, in *libraryIDInput) (*indexStatusOutput, error) {
	p, _, err := libraryAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	st, err := d.Index.Status(ctx, p.Tenant, in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("no such library")
	}
	if err != nil {
		return nil, internalError(ctx, d, "index status", err)
	}
	out := &indexStatusOutput{}
	b := &out.Body
	b.State, b.ItemsEmbedded, b.ItemsTotal, b.Model, b.Error = st.State, st.ItemsEmbedded, st.ItemsTotal, st.Model, st.Error
	b.Remaining = int(st.Remaining / time.Second)
	if st.Unavailable != nil {
		b.Unavailable = st.Unavailable.Error()
	}
	if st.Active != nil {
		job := jobJSON(*st.Active)
		b.Job = &job
	}
	if !st.ReadyAt.IsZero() {
		at := st.ReadyAt.UTC()
		b.ReadyAt = &at
	}
	return out, nil
}
