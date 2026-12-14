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

// UpdateJobType is the job type that writes an edit of a managed output's
// items to Plex. Its payload is the output ID.
const UpdateJobType = "output.update"

// ErrUpdateRunning means an update of the output is already queued or
// running, so a new edit has to wait for it.
var ErrUpdateRunning = errors.New("an update of this collection or playlist is already running")

// StartUpdate saves the items an edit of one of the user's outputs asks for
// and queues the update that writes the difference to Plex. The caller has
// checked that the user may see the output; the job checks again before it
// writes. It returns ErrUpdateRunning if an update is already queued or
// running, ErrDeleteRunning while the output is being deleted, and
// store.ErrUnknownItem if an item is not in the library.
func (s *Service) StartUpdate(ctx context.Context, tn *store.Tenant, outputID string, itemIDs []string) (store.JobRun, error) {
	// The delete check, the saved edit and the enqueue share one
	// transaction, so a delete queued at the same moment cannot slip in
	// between them.
	run, err := tn.StartOutputEdit(ctx, outputID, itemIDs, UpdateJobType, DeleteJobType)
	if errors.Is(err, store.ErrJobBlocked) {
		return store.JobRun{}, ErrDeleteRunning
	}
	if errors.Is(err, store.ErrJobActive) {
		return store.JobRun{}, ErrUpdateRunning
	}
	if err != nil {
		return store.JobRun{}, fmt.Errorf("start update: %w", err)
	}
	if s.Wake != nil {
		s.Wake()
	}
	return run, nil
}

// itemWriter adds and removes items on one Plex collection or playlist.
type itemWriter struct {
	// live is the rating keys of the items Plex holds now, and films their
	// titles as Plex gives them.
	live   map[string]bool
	films  map[string]store.Film
	add    func(ctx context.Context, keys []string) error
	remove func(ctx context.Context, key string) error
}

// Update is the job handler for UpdateJobType. It compares the saved edit
// with the recorded items, writes only the added and removed items to Plex,
// and then records the edit. Plex is read first, so an item Plex already
// has is not added again and one it lacks is not removed: a retry after a
// partial write picks up where it stopped. If the job fails, the recorded
// items stay as they were.
func (s *Service) Update(ctx context.Context, j *jobs.Job) error {
	release, err := s.writes.take(ctx)
	if err != nil {
		return err
	}
	defer release()
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("update owner", err)
	}
	o, err := tn.ManagedOutput(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("managed output", err)
	}
	recorded, edit, err := tn.OutputEdit(ctx, o.ID)
	if err != nil {
		return err
	}
	if len(edit) == 0 {
		return jobs.Permanent(ErrNoItems)
	}
	_, conn, pms, err := s.libraryClient(ctx, tn, o.LibraryID)
	if err != nil {
		return err
	}
	w, err := s.writer(ctx, o, conn, pms)
	if err != nil {
		return err
	}

	var adds []string
	want := map[string]bool{}
	for _, it := range edit {
		want[it.RatingKey] = true
		if !contains(recorded, it.RatingKey) && !w.live[it.RatingKey] {
			adds = append(adds, it.RatingKey)
		}
	}
	var removes []string
	for _, it := range recorded {
		if !want[it.RatingKey] && w.live[it.RatingKey] {
			removes = append(removes, it.RatingKey)
		}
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
	if err := tn.FinishOutputEdit(ctx, o.ID); err != nil {
		return fmt.Errorf("record update: %w", err)
	}
	return nil
}

// writer reads what Plex holds now for an output and returns how to change
// it, counting the films it adds and removes. A collection needs Plex to
// report the user as the server owner; a playlist is changed with the
// user's own token.
func (s *Service) writer(ctx context.Context, o store.ManagedOutput, conn store.PlexConnection, pms *plex.PMSClient) (itemWriter, error) {
	w, err := plexWriter(ctx, o, conn, pms)
	if err != nil {
		return w, err
	}
	add, remove := w.add, w.remove
	w.add = func(ctx context.Context, keys []string) error {
		err := add(ctx, keys)
		if err == nil {
			s.countWrites(ctx, len(keys), 0)
		}
		return err
	}
	w.remove = func(ctx context.Context, key string) error {
		err := remove(ctx, key)
		if err == nil {
			s.countWrites(ctx, 0, 1)
		}
		return err
	}
	return w, nil
}

// countWrites records films added to and removed from Plex for Settings ›
// Usage. A failure is logged, never returned: the write already happened.
func (s *Service) countWrites(ctx context.Context, added, removed int) {
	if err := s.Store.CountPlexWrites(ctx, added, removed); err != nil {
		s.warn(ctx, "count plex writes", "error", err)
	}
}

// plexWriter is writer without the counting.
func plexWriter(ctx context.Context, o store.ManagedOutput, conn store.PlexConnection, pms *plex.PMSClient) (itemWriter, error) {
	w := itemWriter{live: map[string]bool{}, films: map[string]store.Film{}}
	if o.Kind == string(proposals.TargetCollection) {
		if conn.Role != store.PlexRoleOwner {
			return w, jobs.Permanent(ErrServerOwnerRequired)
		}
		items, err := pms.CollectionItems(ctx, o.RatingKey)
		if err != nil {
			return w, readError(o, err)
		}
		for _, m := range items {
			w.live[m.RatingKey] = true
			w.films[m.RatingKey] = store.Film{Title: m.Title, Year: m.Year}
		}
		w.add = func(ctx context.Context, keys []string) error { return pms.AddToCollection(ctx, o.RatingKey, keys) }
		w.remove = func(ctx context.Context, key string) error {
			err := pms.RemoveFromCollection(ctx, o.RatingKey, key)
			if errors.Is(err, plex.ErrNotFound) {
				return nil // Already gone.
			}
			return err
		}
		return w, nil
	}
	entries, err := pms.PlaylistItems(ctx, o.RatingKey)
	if err != nil {
		return w, readError(o, err)
	}
	// A playlist can hold a movie more than once: removing it removes
	// every entry.
	byKey := map[string][]string{}
	for _, e := range entries {
		w.live[e.Movie.RatingKey] = true
		w.films[e.Movie.RatingKey] = store.Film{Title: e.Movie.Title, Year: e.Movie.Year}
		byKey[e.Movie.RatingKey] = append(byKey[e.Movie.RatingKey], e.PlaylistItemID)
	}
	w.add = func(ctx context.Context, keys []string) error { return pms.AddToPlaylist(ctx, o.RatingKey, keys) }
	w.remove = func(ctx context.Context, key string) error {
		for _, id := range byKey[key] {
			if err := pms.RemoveFromPlaylist(ctx, o.RatingKey, id); err != nil && !errors.Is(err, plex.ErrNotFound) {
				return err
			}
		}
		return nil
	}
	return w, nil
}

func contains(items []store.OutputItem, ratingKey string) bool {
	for _, it := range items {
		if it.RatingKey == ratingKey {
			return true
		}
	}
	return false
}

// readError explains a failed read of an output in Plex. An output Plex no
// longer has cannot be updated, so that is permanent.
func readError(o store.ManagedOutput, err error) error {
	if errors.Is(err, plex.ErrNotFound) {
		return jobs.Permanent(fmt.Errorf("the %s %q is no longer in Plex: %w", o.Kind, o.Title, err))
	}
	return fmt.Errorf("read the %s %q in Plex: %w", o.Kind, o.Title, err)
}

// writeError explains a failed write. Plex refusing a collection write
// means the user is not the server owner, which a retry does not change.
func writeError(o store.ManagedOutput, err error) error {
	if errors.Is(err, plex.ErrServerOwnerRequired) {
		return jobs.Permanent(fmt.Errorf("%w: %w", ErrServerOwnerRequired, err))
	}
	return fmt.Errorf("change the %s %q in Plex: %w", o.Kind, o.Title, err)
}
