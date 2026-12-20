package outputs

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// ResyncJobType is the job type that puts a managed output in Plex back in
// line with its recorded items. Its payload is the output ID.
const ResyncJobType = "output.resync"

// StartResync queues a re-sync (Sync to Plex) of one of the user's
// outputs. If one is already queued or running, it returns that run and
// started is false. It returns ErrUpdateRunning, ErrDeleteRunning or
// ErrPullRunning while an update, delete or sync from Plex of the output is
// queued or running. The caller has checked that the user may see the
// output; the job checks again before it writes.
func (s *Service) StartResync(ctx context.Context, tn *store.Tenant, outputID string) (run store.JobRun, started bool, err error) {
	// The update, delete and pull checks and the enqueue share one
	// transaction, so a delete queued at the same moment cannot slip in
	// between them and leave a re-sync queued behind it.
	run, started, err = tn.EnqueueJobOnceUnless(ctx, ResyncJobType, []byte(outputID), UpdateJobType, DeleteJobType, PullJobType)
	if err != nil {
		return store.JobRun{}, false, startError("start re-sync", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// idle returns ErrUpdateRunning or ErrDeleteRunning while an update or
// delete of the output is queued or running.
func (s *Service) idle(ctx context.Context, tn *store.Tenant, outputID string) error {
	for _, b := range []struct {
		jobType string
		err     error
	}{{UpdateJobType, ErrUpdateRunning}, {DeleteJobType, ErrDeleteRunning}} {
		if _, err := tn.ActiveJobRun(ctx, b.jobType, []byte(outputID)); err == nil {
			return b.err
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return nil
}

// Resync is the job handler for ResyncJobType. It reads the output in Plex,
// adds recorded items Plex lacks and removes items Plex holds that were not
// recorded, then drops recorded items that left the library. With nothing
// to change it writes nothing. A collection needs Plex to report the user as
// the server owner; a playlist is changed with the user's own token.
func (s *Service) Resync(ctx context.Context, j *jobs.Job) error {
	release, err := s.writes.take(ctx)
	if err != nil {
		return err
	}
	defer release()
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("re-sync owner", err)
	}
	o, err := tn.ManagedOutput(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("managed output", err)
	}
	recorded, _, err := tn.OutputEdit(ctx, o.ID)
	if err != nil {
		return err
	}
	if len(recorded) == 0 {
		return jobs.Permanent(fmt.Errorf("none of the titles recorded for the %s %q are in the library, so nothing was changed", o.Kind, o.Title))
	}
	_, conn, pms, err := s.libraryClient(ctx, tn, o.LibraryID)
	if err != nil {
		return err
	}
	w, err := s.writer(ctx, o, conn, pms)
	if err != nil {
		return err
	}

	want := map[string]bool{}
	var adds []string
	var put store.FilmChange
	for _, it := range recorded {
		want[it.RatingKey] = true
		if !w.live[it.RatingKey] {
			adds = append(adds, it.RatingKey)
			put.Added = append(put.Added, store.Film{Title: it.Title, Year: it.Year, Key: it.RatingKey})
		}
	}
	var removes []string
	for key := range w.live {
		if !want[key] {
			removes = append(removes, key)
			f := w.films[key]
			f.Key = key
			put.Removed = append(put.Removed, f)
		}
	}

	// Saved before writing, so a retry after a partial or unrecorded write
	// still records what this attempt wrote.
	if err := tn.PlanOutputResync(ctx, o.ID, put); err != nil {
		return fmt.Errorf("plan re-sync: %w", err)
	}
	total, done := int64(len(removes)+min(len(adds), 1)), int64(0)
	for _, key := range removes {
		if err := w.remove(ctx, key); err != nil {
			return writeError(o, err)
		}
		done++
		_ = j.Progress(ctx, done, total)
	}
	if len(adds) > 0 {
		if err := w.add(ctx, adds); err != nil {
			return writeError(o, err)
		}
		_ = j.Progress(ctx, total, total)
	}
	if err := tn.FinishOutputResync(ctx, o.ID, total > 0); err != nil {
		return fmt.Errorf("record re-sync: %w", err)
	}
	return nil
}

// AfterSync checks each managed output of the libraries libraryIDs that a
// sync of the connection just read. A collection the sync found changed or
// missing in Plex has its auto-apply rule turned off. Nothing is written to
// Plex: the output's page shows what changed, and the user picks Sync from
// Plex (keep Plex's films) or Sync to Plex (put Mithrandir's back).
// Collections of a user Plex does not report as the server owner are left
// alone. An output or library whose check fails is logged and skipped, so
// it does not hold up the rest or the sync's other after-sync steps.
func (s *Service) AfterSync(ctx context.Context, tn *store.Tenant, connectionID string, libraryIDs []string) error {
	conn, err := tn.PlexConnection(ctx, connectionID)
	if err != nil {
		return err
	}
	libs, err := tn.Libraries(ctx)
	if err != nil {
		return err
	}
	for _, lib := range libs {
		if !slices.Contains(libraryIDs, lib.ID) || lib.SyncedAt.IsZero() || !lib.Enabled {
			continue
		}
		outs, err := tn.LibraryManagedOutputs(ctx, lib.ID)
		if err != nil {
			s.warn(ctx, "list managed outputs after sync", "library", lib.ID, "err", err)
			continue
		}
		s.eachOutput(ctx, outs, func(o store.ManagedOutput) error {
			if o.Kind == string(proposals.TargetCollection) && conn.Role != store.PlexRoleOwner {
				return nil
			}
			return s.afterSyncOutput(ctx, tn, lib, o.ID)
		})
	}
	return nil
}

// eachOutput runs step on each output. A failure is logged and the loop
// goes on, so one output that cannot be checked holds up neither the other
// outputs nor the sync's later after-sync steps; the next sync checks it
// again.
func (s *Service) eachOutput(ctx context.Context, outs []store.ManagedOutput, step func(store.ManagedOutput) error) {
	for _, o := range outs {
		if err := step(o); err != nil {
			s.warn(ctx, "check managed output after sync", "output", o.ID, "err", err)
		}
	}
}

// afterSyncOutput compares one output with what the sync saw and turns its
// auto-apply rule off if it drifted or went missing. It waits for its turn
// and reads the output only then, so a write that was under way has
// finished and stamped the output: drift then knows the sync may not have
// seen it. An output deleted meanwhile is left.
func (s *Service) afterSyncOutput(ctx context.Context, tn *store.Tenant, lib store.Library, outputID string) error {
	release, err := s.writes.take(ctx)
	if err != nil {
		return err
	}
	defer release()
	o, err := tn.ManagedOutput(ctx, outputID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !o.AutoApply {
		return nil
	}
	status, err := driftAfterSync(ctx, tn, lib, o)
	if err != nil {
		return err
	}
	if reason := autoApplyOff[status]; reason != "" {
		return tn.TurnOffAutoApply(ctx, o.ID, reason)
	}
	return nil
}

// autoApplyOff is why a sync's drift turns a collection's auto-apply rule
// off.
var autoApplyOff = map[DriftStatus]string{DriftChanged: store.AutoApplyOffDrifted, DriftMissing: store.AutoApplyOffMissing}

// driftAfterSync compares the output's recorded items with what the
// library's last sync saw in Plex. The collection mirror names items by ID,
// the playlist mirror by rating key.
func driftAfterSync(ctx context.Context, tn *store.Tenant, lib store.Library, o store.ManagedOutput) (DriftStatus, error) {
	recorded, _, err := tn.OutputEdit(ctx, o.ID)
	if err != nil {
		return "", err
	}
	m := Mirror{SyncStarted: lib.SyncStartedAt}
	keys := make([]string, 0, len(recorded))
	if o.Kind == string(proposals.TargetCollection) {
		items, found, err := tn.MirroredCollectionItems(ctx, lib.ID, o.RatingKey)
		if err != nil {
			return "", err
		}
		m.Found = found
		for _, it := range items {
			m.ItemIDs = append(m.ItemIDs, it.ID)
		}
		for _, it := range recorded {
			keys = append(keys, it.ID)
		}
	} else {
		pls, err := tn.PlexPlaylists(ctx, lib.ID)
		if err != nil {
			return "", err
		}
		for _, p := range pls {
			if p.RatingKey != o.RatingKey {
				continue
			}
			m.Found = true
			for _, e := range p.Entries {
				m.ItemIDs = append(m.ItemIDs, e.RatingKey)
			}
		}
		for _, it := range recorded {
			keys = append(keys, it.RatingKey)
		}
	}
	return ComputeDrift(keys, o.LastSyncedAt, m).Status, nil
}
