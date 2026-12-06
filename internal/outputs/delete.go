package outputs

import (
	"context"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// DeleteJobType is the job type that deletes a managed output from Plex.
// Its payload is the output ID.
const DeleteJobType = "output.delete"

// ErrDeleteRunning means a delete of the output is queued or running, so it
// cannot be edited.
var ErrDeleteRunning = errors.New("this collection or playlist is being deleted")

// StartDelete queues the delete of one of the user's outputs. If a delete of
// it is already queued or running, it returns that run and started is
// false. It returns ErrUpdateRunning while an update of the output is queued
// or running. The caller has checked that the user may see the output; the
// job checks again before it deletes anything.
func (s *Service) StartDelete(ctx context.Context, tn *store.Tenant, outputID string) (run store.JobRun, started bool, err error) {
	// The update check and the enqueue share one transaction, so an update
	// queued at the same moment cannot slip in between them.
	run, started, err = tn.EnqueueJobOnceUnless(ctx, DeleteJobType, []byte(outputID), UpdateJobType)
	if errors.Is(err, store.ErrJobBlocked) {
		return store.JobRun{}, false, ErrUpdateRunning
	}
	if err != nil {
		return store.JobRun{}, false, fmt.Errorf("start delete: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// Delete is the job handler for DeleteJobType. The Plex client reads the
// target back first and refuses anything that is not a collection (or, for
// a playlist, not a playlist) with the recorded rating key, so a key that
// came to name a movie never deletes it. A collection needs Plex to report
// the user as the server owner; a playlist is deleted with the user's own
// token. Once Plex no longer has the output, it is marked deleted; an output
// Plex had already lost is marked deleted without a write.
func (s *Service) Delete(ctx context.Context, j *jobs.Job) error {
	release, err := s.writes.take(ctx)
	if err != nil {
		return err
	}
	defer release()
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("delete owner", err)
	}
	o, err := tn.ManagedOutput(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("managed output", err)
	}
	_, conn, pms, err := s.libraryClient(ctx, tn, o.LibraryID)
	if err != nil {
		return err
	}
	del, err := deleter(o, conn, pms)
	if err != nil {
		return err
	}
	err = del(ctx)
	switch {
	case err == nil, errors.Is(err, plex.ErrNotFound):
	case errors.Is(err, plex.ErrNotCollection), errors.Is(err, plex.ErrNotPlaylist):
		return jobs.Permanent(fmt.Errorf("refused: rating key %s in Plex is no longer the %s %q, so nothing was deleted: %w", o.RatingKey, o.Kind, o.Title, err))
	case errors.Is(err, plex.ErrServerOwnerRequired):
		return jobs.Permanent(fmt.Errorf("%w: %w", ErrServerOwnerRequired, err))
	default:
		return fmt.Errorf("delete the %s %q in Plex: %w", o.Kind, o.Title, err)
	}
	if err := tn.MarkOutputDeleted(ctx, o.ID); err != nil {
		return fmt.Errorf("record delete: %w", err)
	}
	return nil
}

// deleter checks that the user may delete an output and returns the Plex
// call that does it.
func deleter(o store.ManagedOutput, conn store.PlexConnection, pms plex.PMS) (func(context.Context) error, error) {
	if o.Kind == string(proposals.TargetCollection) {
		if conn.Role != store.PlexRoleOwner {
			return nil, jobs.Permanent(ErrServerOwnerRequired)
		}
		cw, ok := pms.(plex.CollectionWriter)
		if !ok {
			return nil, jobs.Permanent(errors.New("plex client cannot write collections"))
		}
		return func(ctx context.Context) error { return cw.DeleteCollection(ctx, o.RatingKey) }, nil
	}
	pw, ok := pms.(plex.UserPlaylists)
	if !ok {
		return nil, jobs.Permanent(errors.New("plex client cannot write playlists"))
	}
	return func(ctx context.Context) error { return pw.DeletePlaylist(ctx, o.RatingKey) }, nil
}
