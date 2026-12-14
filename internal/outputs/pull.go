package outputs

import (
	"context"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// PullJobType is the job type behind Sync from Plex: it records the films a
// managed output holds in Plex now as its items, so edits made in Plex stay.
// It never writes to Plex. Its payload is the output ID.
const PullJobType = "output.pull"

// ErrResyncRunning means a sync to Plex of the output is queued or running.
var ErrResyncRunning = errors.New("a sync to Plex of this collection or playlist is running")

// ErrPullRunning means a sync from Plex of the output is queued or running.
var ErrPullRunning = errors.New("a sync from Plex of this collection or playlist is running")

// ErrNotSyncedYet means Plex holds a film the library's last sync did not
// see, so Mithrandir cannot record it yet.
var ErrNotSyncedYet = errors.New("some films in it in Plex are not in Mithrandir yet; sync the library, then try again")

// StartPull queues a sync from Plex of one of the user's outputs. If one is
// already queued or running, it returns that run and started is false. It
// returns ErrUpdateRunning, ErrDeleteRunning or ErrResyncRunning while an
// update, delete or sync to Plex of the output is queued or running, so the
// two directions never wait on each other. The caller has checked that the
// user may see the output; the job checks again before it reads Plex.
func (s *Service) StartPull(ctx context.Context, tn *store.Tenant, outputID string) (run store.JobRun, started bool, err error) {
	run, started, err = tn.EnqueueJobOnceUnless(ctx, PullJobType, []byte(outputID), UpdateJobType, DeleteJobType, ResyncJobType)
	if err != nil {
		return store.JobRun{}, false, startError("start sync from Plex", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// startError names the job that blocked a start, or wraps err.
func startError(what string, err error) error {
	var blocked *store.JobBlockedError
	if errors.As(err, &blocked) {
		switch blocked.Type {
		case DeleteJobType:
			return ErrDeleteRunning
		case UpdateJobType:
			return ErrUpdateRunning
		case ResyncJobType:
			return ErrResyncRunning
		case PullJobType:
			return ErrPullRunning
		}
	}
	return fmt.Errorf("%s: %w", what, err)
}

// Pull is the job handler for PullJobType. It reads the output in Plex and
// records the films it holds, in Plex's order, as the output's items. It
// waits its turn with every other write of an output, so it never reads
// Plex halfway through an update or a sync to Plex. A collection needs Plex
// to report the user as the server owner; a playlist is read with the
// user's own token.
func (s *Service) Pull(ctx context.Context, j *jobs.Job) error {
	release, err := s.writes.take(ctx)
	if err != nil {
		return err
	}
	defer release()
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("sync from Plex owner", err)
	}
	o, err := tn.ManagedOutput(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("managed output", err)
	}
	lib, conn, pms, err := s.libraryClient(ctx, tn, o.LibraryID)
	if err != nil {
		return err
	}
	collection := o.Kind == string(proposals.TargetCollection)
	if collection && conn.Role != store.PlexRoleOwner {
		return jobs.Permanent(ErrServerOwnerRequired)
	}
	keys, err := liveKeys(ctx, pms, collection, o.RatingKey)
	if err != nil {
		return readError(o, err)
	}
	if len(keys) == 0 {
		return jobs.Permanent(fmt.Errorf("the %s %q is empty in Plex, so nothing was changed", o.Kind, o.Title))
	}
	changed, err := tn.ReplaceOutputItems(ctx, o.ID, keys)
	if errors.Is(err, store.ErrUnknownItem) {
		return jobs.Permanent(ErrNotSyncedYet)
	}
	if err != nil {
		return fmt.Errorf("record sync from Plex: %w", err)
	}
	_ = j.Progress(ctx, 1, 1)
	if !changed {
		return nil
	}
	return s.stampIfStale(ctx, tn, lib, o)
}

// stampIfStale stamps an output whose items Sync from Plex just recorded,
// when the library's last sync read Plex before the change it kept: that
// sync no longer says anything about the output, so drift waits for the
// next one. When the last sync saw the change, the output is left as it is
// and shows in step with Plex.
func (s *Service) stampIfStale(ctx context.Context, tn *store.Tenant, lib store.Library, o store.ManagedOutput) error {
	status, err := driftAfterSync(ctx, tn, lib, o)
	if err != nil {
		return fmt.Errorf("check sync from Plex: %w", err)
	}
	if status != DriftChanged {
		return nil
	}
	if err := tn.FinishOutputResync(ctx, o.ID, true, store.FilmChange{}); err != nil {
		return fmt.Errorf("record sync from Plex: %w", err)
	}
	return nil
}
