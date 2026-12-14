package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// ManagedOutput is a collection or playlist Mithrandir created in Plex from
// an applied proposal.
type ManagedOutput struct {
	ID, LibraryID, Kind, RatingKey, Title, LastProposalID string
	LastSyncedAt, CreatedAt, UpdatedAt                    time.Time
	// AutoApply is a collection's auto-apply rule: when it is on, single
	// new films that fit may be added to it without a proposal.
	AutoApply bool
	// AutoApplySetBy and AutoApplySetAt say who last turned the rule on, and
	// when; a person turning it off clears them.
	AutoApplySetBy string
	AutoApplySetAt time.Time
	// AutoApplyOffReason is one of the AutoApplyOff reasons when the rule
	// turned itself off, at AutoApplyOffAt.
	AutoApplyOffReason string
	AutoApplyOffAt     time.Time
}

// ProposalRatingKeys returns the Plex rating keys of a proposal's live items,
// in order. Items a sync no longer saw are left out.
func (t *Tenant) ProposalRatingKeys(ctx context.Context, proposalID string) ([]string, error) {
	keys, err := t.s.q.ListProposalRatingKeys(ctx, db.ListProposalRatingKeysParams{ProposalID: proposalID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list proposal rating keys: %w", err)
	}
	return keys, nil
}

// RecordApplyResult saves the durable remote result of an apply, the rating
// key Plex gave the new output, and moves the proposal from applying to
// apply_pending, in one transaction. A proposal that is no longer applying
// is ErrStateChanged.
func (t *Tenant) RecordApplyResult(ctx context.Context, proposalID, ratingKey string) error {
	return t.recordResult(ctx, proposalID, ratingKey, "applying")
}

// RecordReconciledResult is RecordApplyResult for an apply_uncertain
// proposal whose output a reconcile found in Plex.
func (t *Tenant) RecordReconciledResult(ctx context.Context, proposalID, ratingKey string) error {
	return t.recordResult(ctx, proposalID, ratingKey, "apply_uncertain")
}

func (t *Tenant) recordResult(ctx context.Context, proposalID, ratingKey, from string) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.InsertApplyResult(ctx, db.InsertApplyResultParams{
			RatingKey: ratingKey, Now: t.s.nowMillis(), ProposalID: proposalID, UserID: t.userID, FromState: from,
		})
		if err != nil {
			return fmt.Errorf("record apply result: %w", err)
		}
		if n == 0 {
			return ErrStateChanged
		}
		return setState(ctx, q, t, proposalID, from, "apply_pending")
	})
}

// ProposalRef names one user's proposal.
type ProposalRef struct{ UserID, ProposalID string }

// AbandonApplyClaims moves every proposal left applying to apply_uncertain
// and returns every apply_uncertain proposal, in one transaction. It spans
// all users, so call it only at startup, before the job runner starts.
func (s *Store) AbandonApplyClaims(ctx context.Context) ([]ProposalRef, error) {
	var refs []ProposalRef
	err := s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if err := q.AbandonApplyClaims(ctx, s.nowMillis()); err != nil {
			return fmt.Errorf("abandon apply claims: %w", err)
		}
		rows, err := q.ListUncertainProposals(ctx)
		if err != nil {
			return fmt.Errorf("list uncertain proposals: %w", err)
		}
		for _, r := range rows {
			refs = append(refs, ProposalRef{UserID: r.UserID, ProposalID: r.ID})
		}
		return nil
	})
	return refs, err
}

// ApplyResult returns the rating key recorded for a proposal's apply, or
// ErrNotFound if none was recorded.
func (t *Tenant) ApplyResult(ctx context.Context, proposalID string) (string, error) {
	row, err := t.s.q.GetApplyResult(ctx, db.GetApplyResultParams{ProposalID: proposalID, UserID: t.userID})
	if err != nil {
		return "", notFound("apply result", err)
	}
	return row.RatingKey, nil
}

// FinishApply records the managed output of an apply_pending proposal from
// its recorded result, and its creation as activity, and moves the proposal
// to applied, in one transaction.
// A proposal that is no longer apply_pending is ErrStateChanged.
func (t *Tenant) FinishApply(ctx context.Context, proposalID string) error {
	id := t.s.newID()
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.InsertManagedOutput(ctx, db.InsertManagedOutputParams{
			ID: id, Now: t.nullNow(), ProposalID: proposalID, UserID: t.userID,
		})
		if err != nil {
			return fmt.Errorf("record managed output: %w", err)
		}
		if n == 0 {
			return ErrStateChanged
		}
		err = t.recordFilms(ctx, q, id, change{kind: ActivityCreated}, func() error {
			err := q.InsertManagedOutputItemsFromProposal(ctx, db.InsertManagedOutputItemsFromProposalParams{ID: id, UserID: t.userID})
			if err != nil {
				return fmt.Errorf("record managed output items: %w", err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		return setState(ctx, q, t, proposalID, "apply_pending", "applied")
	})
}

// ManagedOutputs lists the user's managed outputs, oldest first.
func (t *Tenant) ManagedOutputs(ctx context.Context) ([]ManagedOutput, error) {
	rows, err := t.s.q.ListManagedOutputs(ctx, t.userID)
	if err != nil {
		return nil, fmt.Errorf("list managed outputs: %w", err)
	}
	out := make([]ManagedOutput, 0, len(rows))
	for _, r := range rows {
		out = append(out, managedOutputFromRow(r))
	}
	return out, nil
}

// LibraryManagedOutputs lists a library's managed outputs, newest first. A
// foreign library has none.
func (t *Tenant) LibraryManagedOutputs(ctx context.Context, libraryID string) ([]ManagedOutput, error) {
	rows, err := t.s.q.ListLibraryManagedOutputs(ctx, db.ListLibraryManagedOutputsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list library managed outputs: %w", err)
	}
	out := make([]ManagedOutput, 0, len(rows))
	for _, r := range rows {
		out = append(out, managedOutputFromRow(r))
	}
	return out, nil
}

// ManagedOutput returns one of the user's managed outputs, or ErrNotFound.
func (t *Tenant) ManagedOutput(ctx context.Context, id string) (ManagedOutput, error) {
	row, err := t.s.q.GetManagedOutput(ctx, db.GetManagedOutputParams{ID: id, UserID: t.userID})
	if err != nil {
		return ManagedOutput{}, notFound("managed output", err)
	}
	return managedOutputFromRow(row), nil
}

// ManagedOutputItems returns the live items Mithrandir recorded for one of
// the user's outputs, in order. A foreign output has none.
func (t *Tenant) ManagedOutputItems(ctx context.Context, id string) ([]ProposalItem, error) {
	rows, err := t.s.q.ListManagedOutputItems(ctx, db.ListManagedOutputItemsParams{ID: id, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list managed output items: %w", err)
	}
	out := make([]ProposalItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, ProposalItem{ID: r.ID, Title: r.Title, Year: int(r.Year)})
	}
	return out, nil
}

// OutputItem is a library item of a managed output, with its Plex rating key.
type OutputItem struct {
	ID, RatingKey, Title string
	Year                 int
}

// ErrJobActive means a job of the same type for the same thing is already
// queued or running.
var ErrJobActive = errors.New("store: a job for this is already queued or running")

// ErrJobBlocked means a job that rules this one out, such as a delete of the
// output an update would write, is queued or running for the same thing.
var ErrJobBlocked = errors.New("store: a conflicting job for this is queued or running")

// JobBlockedError is the ErrJobBlocked a check returns, with the type of
// the job that blocked it, for a caller that names more than one blocker.
type JobBlockedError struct{ Type string }

func (e *JobBlockedError) Error() string { return fmt.Sprintf("%v: %s", ErrJobBlocked, e.Type) }

// Unwrap makes errors.Is(err, ErrJobBlocked) hold.
func (e *JobBlockedError) Unwrap() error { return ErrJobBlocked }

// StartOutputEdit saves the items an edit of one of the user's outputs asks
// for, in order, and queues jobType with the output ID as its payload, in
// one write transaction. If such a job is already queued or running it
// saves nothing and returns ErrJobActive, so a running job's edit cannot
// change under it. While a job of one of the blocking types is queued or
// running for the output it saves nothing and returns ErrJobBlocked; that
// check shares the same transaction. It returns ErrUnknownItem if an item
// is not a live item of the output's library, and ErrNotFound for a foreign
// output.
func (t *Tenant) StartOutputEdit(ctx context.Context, id string, itemIDs []string, jobType string, blocking ...string) (JobRun, error) {
	if _, err := t.ManagedOutput(ctx, id); err != nil {
		return JobRun{}, err
	}
	active := t.activeJobRun(ctx, jobType, []byte(id), blocking)
	insertRun := t.insertJobRun(ctx, jobType, []byte(id), false)
	insert := func(q *db.Queries, runID, messageID string) error {
		if err := q.DeleteManagedOutputEdit(ctx, db.DeleteManagedOutputEditParams{OutputID: id, UserID: t.userID}); err != nil {
			return fmt.Errorf("clear output edit: %w", err)
		}
		for i, itemID := range itemIDs {
			n, err := q.InsertManagedOutputEditItem(ctx, db.InsertManagedOutputEditItemParams{
				Position: int64(i), OutputID: id, UserID: t.userID, ItemID: itemID,
			})
			if err != nil {
				return fmt.Errorf("save output edit item: %w", err)
			}
			if n == 0 {
				return ErrUnknownItem
			}
		}
		return insertRun(q, runID, messageID)
	}
	run, created, err := t.s.enqueueJob(ctx, jobType, active, insert)
	if err != nil {
		return JobRun{}, err
	}
	if !created {
		return JobRun{}, ErrJobActive
	}
	return run, nil
}

// OutputEdit returns the live items recorded for one of the user's outputs
// and those its saved edit asks for, each in order. Without a saved edit,
// edit is empty.
func (t *Tenant) OutputEdit(ctx context.Context, id string) (recorded, edit []OutputItem, err error) {
	rows, err := t.s.q.ListManagedOutputItems(ctx, db.ListManagedOutputItemsParams{ID: id, UserID: t.userID})
	if err != nil {
		return nil, nil, fmt.Errorf("list managed output items: %w", err)
	}
	for _, r := range rows {
		recorded = append(recorded, OutputItem{ID: r.ID, RatingKey: r.RatingKey, Title: r.Title, Year: int(r.Year)})
	}
	edits, err := t.s.q.ListManagedOutputEditItems(ctx, db.ListManagedOutputEditItemsParams{OutputID: id, UserID: t.userID})
	if err != nil {
		return nil, nil, fmt.Errorf("list managed output edit: %w", err)
	}
	for _, r := range edits {
		edit = append(edit, OutputItem{ID: r.ID, RatingKey: r.RatingKey})
	}
	return recorded, edit, nil
}

// FinishOutputEdit makes the saved edit of one of the user's outputs its
// recorded items, stamps it as written now and records the films it added
// and removed as activity, in one transaction.
func (t *Tenant) FinishOutputEdit(ctx context.Context, id string) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.MarkManagedOutputWritten(ctx, db.MarkManagedOutputWrittenParams{Now: t.nullNow(), ID: id, UserID: t.userID})
		if err := rowsOrNotFound("mark managed output written", n, err); err != nil {
			return err
		}
		err = t.recordFilms(ctx, q, id, change{kind: ActivityEdited}, func() error {
			if err := q.DeleteManagedOutputItems(ctx, db.DeleteManagedOutputItemsParams{OutputID: id, UserID: t.userID}); err != nil {
				return fmt.Errorf("clear managed output items: %w", err)
			}
			if err := q.MoveManagedOutputEdit(ctx, db.MoveManagedOutputEditParams{OutputID: id, UserID: t.userID}); err != nil {
				return fmt.Errorf("record managed output items: %w", err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if err := q.DeleteManagedOutputEdit(ctx, db.DeleteManagedOutputEditParams{OutputID: id, UserID: t.userID}); err != nil {
			return fmt.Errorf("clear output edit: %w", err)
		}
		return nil
	})
}

// MarkOutputDeleted records that one of the user's outputs was deleted from
// Plex, and records it as activity. Reads leave it out from then on. A foreign or already deleted
// output is ErrNotFound.
// Its auto-apply rule turns off, for AutoApplyOffDeleted.
func (t *Tenant) MarkOutputDeleted(ctx context.Context, id string) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if err := turnOffAutoApply(ctx, q, t, id, AutoApplyOffDeleted); err != nil {
			return err
		}
		n, err := q.MarkManagedOutputDeleted(ctx, db.MarkManagedOutputDeletedParams{Now: t.nullNow(), ID: id, UserID: t.userID})
		if err := rowsOrNotFound("mark managed output deleted", n, err); err != nil {
			return err
		}
		return t.record(ctx, q, id, change{kind: ActivityDeleted})
	})
}

// FinishOutputResync drops the recorded items of one of the user's outputs
// that left the library and, if the re-sync wrote to Plex, stamps the
// output as written now, in one transaction. The films PlanOutputResync
// has waiting no longer wait, and those that still hold are recorded as
// one entry, unless there are none. A foreign output is ErrNotFound.
func (t *Tenant) FinishOutputResync(ctx context.Context, id string, wrote bool) error {
	if _, err := t.ManagedOutput(ctx, id); err != nil {
		return err
	}
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if wrote {
			n, err := q.MarkManagedOutputWritten(ctx, db.MarkManagedOutputWrittenParams{Now: t.nullNow(), ID: id, UserID: t.userID})
			if err := rowsOrNotFound("mark managed output written", n, err); err != nil {
				return err
			}
		}
		if err := q.DeleteGoneManagedOutputItems(ctx, db.DeleteGoneManagedOutputItemsParams{OutputID: id, UserID: t.userID}); err != nil {
			return fmt.Errorf("drop gone managed output items: %w", err)
		}
		put, err := resyncFilms(ctx, q, t, id)
		if err != nil || put.Empty() {
			return err
		}
		if err := setResyncFilms(ctx, q, t, id, FilmChange{}); err != nil {
			return err
		}
		items, err := outputFilms(ctx, q, t, id)
		if err != nil {
			return err
		}
		if put = settled(put, items); put.Empty() {
			return nil
		}
		return t.record(ctx, q, id, change{kind: ActivitySyncedToPlex, films: put})
	})
}

// ReplaceOutputItems records the films with ratingKeys, in order and once
// each, as one of the user's outputs' items, in one transaction: what Plex
// holds in it now, read by Sync from Plex. changed reports whether they
// differ from the recorded items; a change is recorded as activity. Films
// an unfinished Sync to Plex has waiting no longer wait: Plex's films are
// now the record. It returns ErrUnknownItem, and records nothing, if a key
// is not a live item of the output's library, and ErrNotFound for a
// foreign output.
func (t *Tenant) ReplaceOutputItems(ctx context.Context, id string, ratingKeys []string) (changed bool, err error) {
	if _, err := t.ManagedOutput(ctx, id); err != nil {
		return false, err
	}
	keys := make([]string, 0, len(ratingKeys))
	for _, k := range ratingKeys {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	err = t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if err := setResyncFilms(ctx, q, t, id, FilmChange{}); err != nil {
			return err
		}
		rows, err := q.ListManagedOutputItems(ctx, db.ListManagedOutputItemsParams{ID: id, UserID: t.userID})
		if err != nil {
			return fmt.Errorf("list managed output items: %w", err)
		}
		recorded := make([]string, 0, len(rows))
		for _, r := range rows {
			recorded = append(recorded, r.RatingKey)
		}
		if slices.Equal(recorded, keys) {
			return nil
		}
		changed = true
		return t.recordFilms(ctx, q, id, change{kind: ActivitySyncedFromPlex}, func() error {
			if err := q.DeleteManagedOutputItems(ctx, db.DeleteManagedOutputItemsParams{OutputID: id, UserID: t.userID}); err != nil {
				return fmt.Errorf("clear managed output items: %w", err)
			}
			for i, key := range keys {
				n, err := q.InsertManagedOutputItemByKey(ctx, db.InsertManagedOutputItemByKeyParams{
					Position: int64(i), OutputID: id, UserID: t.userID, RatingKey: key,
				})
				if err != nil {
					return fmt.Errorf("record managed output item: %w", err)
				}
				if n == 0 {
					return ErrUnknownItem
				}
			}
			return nil
		})
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// MirroredCollectionItems returns the live items the last sync saw in the
// library's Plex collection with ratingKey, in Plex's order. found is false
// when the last sync did not see that collection.
func (t *Tenant) MirroredCollectionItems(ctx context.Context, libraryID, ratingKey string) (items []ProposalItem, found bool, err error) {
	id, err := t.s.q.GetMirroredCollectionID(ctx, db.GetMirroredCollectionIDParams{LibraryID: libraryID, RatingKey: ratingKey, UserID: t.userID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get mirrored collection: %w", err)
	}
	rows, err := t.s.q.ListMirroredCollectionItems(ctx, db.ListMirroredCollectionItemsParams{CollectionID: id, UserID: t.userID})
	if err != nil {
		return nil, false, fmt.Errorf("list mirrored collection items: %w", err)
	}
	items = make([]ProposalItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, ProposalItem{ID: r.ID, Title: r.Title, Year: int(r.Year)})
	}
	return items, true, nil
}

// MirroredPlaylistItems returns the live items the library's last sync saw
// in the user's own playlist with ratingKey, in Plex's order and once each,
// and whether it saw that playlist under the library at all.
func (t *Tenant) MirroredPlaylistItems(ctx context.Context, libraryID, ratingKey string) (items []ProposalItem, found bool, err error) {
	id, err := t.s.q.GetMirroredPlaylistID(ctx, db.GetMirroredPlaylistIDParams{LibraryID: libraryID, RatingKey: ratingKey, UserID: t.userID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get mirrored playlist: %w", err)
	}
	rows, err := t.s.q.ListMirroredPlaylistItems(ctx, db.ListMirroredPlaylistItemsParams{PlaylistID: id, UserID: t.userID})
	if err != nil {
		return nil, false, fmt.Errorf("list mirrored playlist items: %w", err)
	}
	items = make([]ProposalItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, ProposalItem{ID: r.ID, Title: r.Title, Year: int(r.Year)})
	}
	return items, true, nil
}

func managedOutputFromRow(r db.ManagedOutput) ManagedOutput {
	o := ManagedOutput{
		ID: r.ID, LibraryID: r.LibraryID, Kind: r.Kind, RatingKey: r.RatingKey, Title: r.Title,
		LastProposalID: r.LastProposalID.String,
		CreatedAt:      fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
	if r.LastSyncedAt.Valid {
		o.LastSyncedAt = fromMillis(r.LastSyncedAt.Int64)
	}
	o.AutoApply, o.AutoApplySetBy, o.AutoApplyOffReason = r.AutoApply == 1, r.AutoApplySetBy.String, r.AutoApplyOffReason.String
	if r.AutoApplySetAt.Valid {
		o.AutoApplySetAt = fromMillis(r.AutoApplySetAt.Int64)
	}
	if r.AutoApplyOffAt.Valid {
		o.AutoApplyOffAt = fromMillis(r.AutoApplyOffAt.Int64)
	}
	return o
}

// setState is SetProposalState inside a transaction.
func setState(ctx context.Context, q *db.Queries, t *Tenant, id, from, to string) error {
	n, err := q.SetProposalState(ctx, db.SetProposalStateParams{
		ToState: to, Now: t.s.nowMillis(), ID: id, UserID: t.userID, FromState: from,
	})
	if err != nil {
		return fmt.Errorf("set proposal state: %w", err)
	}
	if n == 0 {
		return ErrStateChanged
	}
	return nil
}

// ErrAlreadyManaged means Mithrandir already manages, or once managed, the
// collection or playlist, so it cannot be adopted.
var ErrAlreadyManaged = errors.New("store: this collection or playlist is already managed")

// Adoptable is a Plex collection, or one of the user's own playlists, that
// the last sync saw in a library and Mithrandir does not manage.
type Adoptable struct {
	Kind, RatingKey, Title string
	// Items are its live items as the sync saw them, in Plex's order,
	// once each.
	Items []ProposalItem
}

// AdoptableOutputs lists what the user could adopt in a library: its Plex
// collections when collections is true, then the user's own playlists that
// the last sync saw under this library and no other, each by title. A
// foreign library has none.
func (t *Tenant) AdoptableOutputs(ctx context.Context, libraryID string, collections bool) ([]Adoptable, error) {
	out := []Adoptable{}
	if collections {
		rows, err := t.s.q.ListAdoptableCollections(ctx, db.ListAdoptableCollectionsParams{LibraryID: libraryID, UserID: t.userID})
		if err != nil {
			return nil, fmt.Errorf("list adoptable collections: %w", err)
		}
		for _, r := range rows {
			items, err := t.s.q.ListMirroredCollectionItems(ctx, db.ListMirroredCollectionItemsParams{CollectionID: r.ID, UserID: t.userID})
			if err != nil {
				return nil, fmt.Errorf("list mirrored collection items: %w", err)
			}
			a := Adoptable{Kind: "collection", RatingKey: r.RatingKey, Title: r.Title, Items: []ProposalItem{}}
			for _, it := range items {
				a.Items = append(a.Items, ProposalItem{ID: it.ID, Title: it.Title, Year: int(it.Year)})
			}
			out = append(out, a)
		}
	}
	rows, err := t.s.q.ListAdoptablePlaylists(ctx, db.ListAdoptablePlaylistsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list adoptable playlists: %w", err)
	}
	for _, r := range rows {
		items, err := t.s.q.ListMirroredPlaylistItems(ctx, db.ListMirroredPlaylistItemsParams{PlaylistID: r.ID, UserID: t.userID})
		if err != nil {
			return nil, fmt.Errorf("list mirrored playlist items: %w", err)
		}
		a := Adoptable{Kind: "playlist", RatingKey: r.RatingKey, Title: r.Title, Items: []ProposalItem{}}
		for _, it := range items {
			a.Items = append(a.Items, ProposalItem{ID: it.ID, Title: it.Title, Year: int(it.Year)})
		}
		out = append(out, a)
	}
	return out, nil
}

// Adoption is an existing Plex collection or playlist to record as a
// managed output, with the rating keys of the films Plex holds in it now.
type Adoption struct {
	LibraryID, Kind, RatingKey, Title string
	ItemRatingKeys                    []string
}

// AdoptOutput records an existing Plex collection or playlist as one of
// the user's managed outputs, with its films in order (repeats once), and
// records the adoption as activity, in one transaction. Nothing was written to Plex, so it has no lastSyncedAt
// and no proposal. It returns ErrAlreadyManaged if Mithrandir manages, or
// once managed, it (a playlist in any library), ErrUnknownItem if a film is
// not a live item of the library, and ErrNotFound for a foreign or gone
// library.
func (t *Tenant) AdoptOutput(ctx context.Context, a Adoption) (ManagedOutput, error) {
	if _, err := t.Library(ctx, a.LibraryID); err != nil {
		return ManagedOutput{}, err
	}
	id := t.s.newID()
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.InsertAdoptedOutput(ctx, db.InsertAdoptedOutputParams{
			ID: id, Kind: a.Kind, RatingKey: a.RatingKey, Title: a.Title, Now: t.s.nowMillis(),
			LibraryID: a.LibraryID, UserID: t.userID,
		})
		if err != nil {
			return fmt.Errorf("record adopted output: %w", err)
		}
		if n == 0 {
			return ErrAlreadyManaged
		}
		return t.recordFilms(ctx, q, id, change{kind: ActivityAdopted}, func() error {
			for i, key := range a.ItemRatingKeys {
				n, err := q.InsertManagedOutputItemByKey(ctx, db.InsertManagedOutputItemByKeyParams{
					Position: int64(i), OutputID: id, UserID: t.userID, RatingKey: key,
				})
				if err != nil {
					return fmt.Errorf("record adopted output item: %w", err)
				}
				if n == 0 && !slices.Contains(a.ItemRatingKeys[:i], key) {
					return ErrUnknownItem
				}
			}
			return nil
		})
	})
	if err != nil {
		return ManagedOutput{}, err
	}
	return t.ManagedOutput(ctx, id)
}
