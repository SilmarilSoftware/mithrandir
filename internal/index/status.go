package index

import (
	"context"
	"errors"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// States of a library's semantic index, as the library page shows them.
const (
	StateNone     = "none"
	StateBuilding = "building"
	StateReady    = "ready"
	StateFailed   = "failed"
)

// ErrNoModel means no embed model is picked, so no library is indexed.
var ErrNoModel = errors.New("no embedding model is picked, so this library has no semantic index")

// Status is what a library's semantic index is doing.
type Status struct {
	// State is StateBuilding while an index job is queued or running,
	// StateFailed when the last job failed, StateReady once an index is
	// published, and StateNone otherwise.
	State string
	// ItemsEmbedded and ItemsTotal count the library's items with a current
	// embedding: of the index being built while building or after a failed
	// run that left one, of the ready index otherwise.
	ItemsEmbedded, ItemsTotal int
	// Model is the picked embed model's name, empty when none is picked.
	Model string
	// Unavailable is ErrNoModel when no embed model is picked, else nil.
	Unavailable error
	// Active is the queued or running index job, if any.
	Active *store.JobRun
	// Error is why the last job failed, when State is StateFailed.
	Error string
	// ReadyAt is when the ready index was published; zero when there is
	// none. A failed run leaves it in place.
	ReadyAt time.Time
}

// Status reports the state of one of the user's libraries' semantic index.
// A library the user does not have is store.ErrNotFound.
func (s *Service) Status(ctx context.Context, tn *store.Tenant, libraryID string) (Status, error) {
	var st Status
	if _, err := tn.Library(ctx, libraryID); err != nil {
		return st, err
	}
	_, model, err := s.Store.AIRoleProvider(ctx, ai.ModelRoleEmbed)
	switch {
	case errors.Is(err, store.ErrNotFound):
		st.Unavailable = ErrNoModel
	case err != nil:
		return st, err
	default:
		st.Model = model
	}
	ready, err := optional(tn.ReadyEmbeddingIndex(ctx, libraryID))
	if err != nil {
		return st, err
	}
	building, err := optional(tn.BuildingEmbeddingIndex(ctx, libraryID))
	if err != nil {
		return st, err
	}
	latest, err := optional(tn.LatestJobRun(ctx, JobType, []byte(libraryID)))
	if err != nil {
		return st, err
	}
	progress := Progress(ready, building, latest)
	st.State, st.ItemsEmbedded, st.ItemsTotal = progress.State, progress.ItemsEmbedded, progress.ItemsTotal
	st.Active, st.Error, st.ReadyAt = progress.Active, progress.Error, progress.ReadyAt
	return st, nil
}

// Progress works out an index's state from what the store holds: the
// library's ready and building indexes and its latest index job, each nil
// when there is none. It sets every field of Status but Model and
// Unavailable.
func Progress(ready, building *store.EmbeddingIndex, latest *store.JobRun) Status {
	var st Status
	if ready != nil {
		st.ReadyAt = ready.ReadyAt
	}
	counted := ready
	switch {
	case latest != nil && (latest.Status == store.JobQueued || latest.Status == store.JobRunning):
		st.State, st.Active = StateBuilding, latest
		if building != nil {
			counted = building
		}
	case latest != nil && latest.Status == store.JobFailed:
		st.State, st.Error = StateFailed, latest.Error
		if building != nil {
			counted = building
		}
	case ready != nil:
		st.State = StateReady
	default:
		st.State = StateNone
	}
	if counted != nil {
		st.ItemsEmbedded, st.ItemsTotal = counted.ItemsEmbedded, counted.ItemsTotal
	}
	return st
}

// optional turns ErrNotFound into a nil result.
func optional[T any](v T, err error) (*T, error) {
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}
