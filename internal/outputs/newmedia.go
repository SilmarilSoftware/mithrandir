package outputs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// NewMediaJobType is the job type that places films a sync added in the
// library's existing managed collections. Its payload is newMediaPayload as
// JSON.
const NewMediaJobType = "outputs.new_media"

type newMediaPayload struct {
	LibraryID string   `json:"libraryId"`
	ItemIDs   []string `json:"itemIds"`
}

// QueueNewMedia queues the new-media step for items a sync first saw in one
// of the user's libraries. It is catalog.Service's AfterNewItems. It queues
// nothing for a library that is off, on a server Plex does not report the
// user owns, or with no managed collections, and it skips the step, logging
// why, when no categorize model is picked.
func (s *Service) QueueNewMedia(ctx context.Context, tn *store.Tenant, libraryID string, itemIDs []string) error {
	if len(itemIDs) == 0 {
		return nil
	}
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return err
	}
	conn, err := tn.PlexConnection(ctx, lib.ConnectionID)
	if err != nil {
		return err
	}
	if !lib.Enabled || conn.Role != store.PlexRoleOwner {
		return nil
	}
	cols, err := libraryCollections(ctx, tn, libraryID)
	if err != nil || len(cols) == 0 {
		return err
	}
	if _, _, err := s.Store.AIRoleProvider(ctx, ai.ModelRoleCategorize); errors.Is(err, store.ErrNotFound) {
		s.log(ctx, "new films were not placed in collections: no categorize model is picked", "library", libraryID, "items", len(itemIDs))
		return nil
	} else if err != nil {
		return err
	}
	payload, err := json.Marshal(newMediaPayload{LibraryID: libraryID, ItemIDs: itemIDs})
	if err != nil {
		return err
	}
	if _, err := tn.EnqueueJob(ctx, NewMediaJobType, payload); err != nil {
		return fmt.Errorf("queue new media: %w", err)
	}
	if s.Wake != nil {
		s.Wake()
	}
	return nil
}

// NewMedia is the job handler for NewMediaJobType. For each new film still
// in the library it asks the categorize model which of the library's
// managed collections it belongs in. A collection whose auto-apply rule is
// on gets the film at once, through the same write an update makes; any
// other match is staged as a proposal to add the film, unless one already
// waits for review. No match does nothing. Progress counts films judged.
func (s *Service) NewMedia(ctx context.Context, j *jobs.Job) error {
	var p newMediaPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("new media payload: %w", err))
	}
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("new media owner", err)
	}
	lib, conn, pms, err := s.libraryClient(ctx, tn, p.LibraryID)
	if err != nil {
		return err
	}
	if !lib.Enabled || conn.Role != store.PlexRoleOwner {
		return nil // Turned off, or no longer theirs to organise, since it was queued.
	}
	cols, err := libraryCollections(ctx, tn, lib.ID)
	if err != nil || len(cols) == 0 {
		return err
	}
	items, err := newItems(ctx, tn, lib.ID, p.ItemIDs)
	if err != nil || len(items) == 0 {
		return err
	}
	model, err := s.categorizeModel(ctx)
	if errors.Is(err, store.ErrNotFound) {
		s.log(ctx, "new films were not placed in collections: no categorize model is picked", "library", lib.ID, "items", len(items))
		return nil
	}
	if err != nil {
		return err
	}
	cards := make([]collectionCard, len(cols))
	for i, c := range cols {
		cards[i] = c.card
	}
	total := int64(len(items))
	_ = j.Progress(ctx, 0, total)
	pl := placer{s: s, tn: tn, userID: j.UserID, libraryID: lib.ID, conn: conn, pms: pms}
	for n, it := range items {
		picked, err := judgeNewItem(ctx, model, media.Of(lib.MediaType), it.card, cards)
		if err != nil {
			return err
		}
		for _, i := range picked {
			if cols[i].has[it.ID] {
				continue
			}
			if err := pl.place(ctx, cols[i].output.ID, it); err != nil {
				return err
			}
		}
		_ = j.Progress(ctx, int64(n+1), total)
	}
	return nil
}

// newMediaCollection is a managed collection as the new-media step sees it.
type newMediaCollection struct {
	output store.ManagedOutput
	card   collectionCard
	has    map[string]bool // its recorded item IDs
}

// libraryCollections returns the library's managed collections with their
// recorded films.
func libraryCollections(ctx context.Context, tn *store.Tenant, libraryID string) ([]newMediaCollection, error) {
	outs, err := tn.LibraryManagedOutputs(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	var cols []newMediaCollection
	for _, o := range outs {
		if o.Kind != string(proposals.TargetCollection) {
			continue
		}
		items, err := tn.ManagedOutputItems(ctx, o.ID)
		if err != nil {
			return nil, err
		}
		c := newMediaCollection{output: o, card: collectionCard{Title: o.Title}, has: map[string]bool{}}
		for _, it := range items {
			c.has[it.ID] = true
			if len(c.card.Members) < sampleMembers {
				c.card.Members = append(c.card.Members, candidates.TitleLine(it.Title, it.Year, 0))
			}
		}
		cols = append(cols, c)
	}
	return cols, nil
}

// newItem is a new film with its card for the model.
type newItem struct {
	ID, Title, RatingKey string
	card                 candidates.Item
}

// newItems returns the items of ids still live in the library, in order.
func newItems(ctx context.Context, tn *store.Tenant, libraryID string, ids []string) ([]newItem, error) {
	all, err := tn.LibraryItems(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]store.LibraryItem, len(all))
	for _, it := range all {
		if it.DeletedAt.IsZero() {
			byID[it.ID] = it
		}
	}
	var out []newItem
	for _, id := range ids {
		it, ok := byID[id]
		if !ok {
			continue
		}
		out = append(out, newItem{ID: it.ID, Title: it.Title, RatingKey: it.RatingKey, card: candidates.Item{
			ID: it.ID, Title: it.Title, Year: it.Year, Genres: it.Genres, Directors: it.Directors, Actors: it.Cast,
			Studio: it.Studio, Labels: it.Labels, Summary: it.Summary, Minutes: int(it.Duration.Minutes()), Seasons: it.Seasons,
		}})
	}
	return out, nil
}

func (s *Service) categorizeModel(ctx context.Context) (ai.Model, error) {
	if s.Model == nil {
		return nil, store.ErrNotFound
	}
	m, err := s.Model(ctx)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, err
	case errors.Is(err, ai.ErrInvalidSettings), errors.Is(err, ai.ErrTypeUnsupported):
		return nil, jobs.Permanent(fmt.Errorf("categorize model: %w", err))
	case err != nil:
		return nil, fmt.Errorf("categorize model: %w", err)
	}
	return m, nil
}

// placer adds new films to one library's collections, or stages proposals
// to, for one run of the new-media step.
type placer struct {
	s         *Service
	tn        *store.Tenant
	userID    string
	libraryID string
	conn      store.PlexConnection
	pms       *plex.PMSClient
	runID     string // the proposal run staged proposals join, made on first use
}

// place adds the film to the output if its auto-apply rule is on, and
// otherwise stages a proposal to add it. The output is read again first, so
// a rule turned off or a collection deleted since the job started counts.
func (pl *placer) place(ctx context.Context, outputID string, it newItem) error {
	done, err := pl.autoAdd(ctx, outputID, it)
	if err != nil || done {
		return err
	}
	o, err := pl.tn.ManagedOutput(ctx, outputID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return pl.stage(ctx, o, it)
}

// autoAdd adds the film to the collection in Plex and records the addition,
// if the collection's auto-apply rule is on. It waits for its turn and reads
// the collection only then, so an update or delete that was running has
// finished. The connection's access was checked when the job started, and
// writer refuses a user Plex does not report as the server owner. done is
// false, so a proposal is staged instead, when the rule is off and while an
// update or delete of the collection is queued. A collection that is gone,
// here or in Plex, is skipped.
func (pl *placer) autoAdd(ctx context.Context, outputID string, it newItem) (done bool, err error) {
	release, err := pl.s.writes.take(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	o, err := pl.tn.ManagedOutput(ctx, outputID)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	}
	if err != nil || !o.AutoApply {
		return false, err
	}
	if err := pl.s.idle(ctx, pl.tn, o.ID); errors.Is(err, ErrUpdateRunning) || errors.Is(err, ErrDeleteRunning) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	w, err := pl.s.writer(ctx, o, pl.conn, pl.pms)
	if errors.Is(err, plex.ErrNotFound) {
		return true, nil // The next sync finds it missing and turns the rule off.
	}
	if err != nil {
		return false, err
	}
	if !w.live[it.RatingKey] {
		if err := w.add(ctx, []string{it.RatingKey}); err != nil {
			return false, writeError(o, err)
		}
	}
	a, err := pl.tn.RecordAutoAddition(ctx, o.ID, it.ID)
	if err != nil {
		return false, fmt.Errorf("record the addition to %q: %w", o.Title, err)
	}
	if pl.s.Publish != nil {
		pl.s.Publish(pl.userID, events.AutoAdded{
			ID: a.ID, OutputID: o.ID, OutputTitle: o.Title, LibraryID: o.LibraryID, ItemID: it.ID, ItemTitle: it.Title,
		})
	}
	return true, nil
}

// stage stages a proposal to add the film to the collection, unless one
// already waits for review.
func (pl *placer) stage(ctx context.Context, o store.ManagedOutput, it newItem) error {
	waiting, err := pl.tn.AddProposalWaiting(ctx, o.ID, it.ID)
	if err != nil || waiting {
		return err
	}
	if pl.runID == "" {
		run, err := pl.tn.CreateProposalRun(ctx, pl.libraryID, "auto")
		if err != nil {
			return err
		}
		pl.runID = run.ID
	}
	title := fmt.Sprintf("Add %s to %s", it.Title, o.Title)
	if len([]rune(title)) > candidates.MaxTitle {
		title = string([]rune(title)[:candidates.MaxTitle-3]) + "..."
	}
	explanation := fmt.Sprintf("%s is new in Plex and looks like it belongs in the collection %s.", it.Title, o.Title)
	_, err = pl.tn.StageAddProposal(ctx, pl.runID, o.ID, it.ID, title, explanation)
	return err
}

func (s *Service) log(ctx context.Context, msg string, args ...any) {
	if s.Logger != nil {
		s.Logger.InfoContext(ctx, msg, args...)
	}
}

func (s *Service) warn(ctx context.Context, msg string, args ...any) {
	if s.Logger != nil {
		s.Logger.WarnContext(ctx, msg, args...)
	}
}

// UndoAutoAddition takes a film an auto-apply rule added back out of the
// collection through the normal update: it queues an update whose edit is
// the collection's recorded films without it, and marks the addition
// undone. A foreign, undone or deleted one is store.ErrNotFound; it returns
// ErrNoItems if the film is the collection's only one, and ErrUpdateRunning
// or ErrDeleteRunning as StartUpdate does. The
// caller has checked that the user may see the collection; the update job
// checks again before it writes.
func (s *Service) UndoAutoAddition(ctx context.Context, tn *store.Tenant, additionID string) (store.JobRun, error) {
	a, err := tn.AutoAddition(ctx, additionID)
	if err != nil {
		return store.JobRun{}, err
	}
	recorded, _, err := tn.OutputEdit(ctx, a.OutputID)
	if err != nil {
		return store.JobRun{}, err
	}
	keep := make([]string, 0, len(recorded))
	for _, it := range recorded {
		if it.ID != a.ItemID {
			keep = append(keep, it.ID)
		}
	}
	if len(keep) == 0 {
		return store.JobRun{}, ErrNoItems // A collection cannot be emptied this way.
	}
	run, err := s.StartUpdate(ctx, tn, a.OutputID, keep)
	if err != nil {
		return store.JobRun{}, err
	}
	if err := tn.MarkAutoAdditionUndone(ctx, a.ID); err != nil {
		return store.JobRun{}, err
	}
	return run, nil
}
