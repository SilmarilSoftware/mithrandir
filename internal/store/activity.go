package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// What an activity entry says happened to a collection or playlist.
const (
	ActivityCreated        = "created"          // an approved proposal made it in Plex
	ActivityAdded          = "added"            // an approved proposal added films to it
	ActivityAutoAdded      = "auto_added"       // its auto-apply rule added a new film
	ActivityEdited         = "edited"           // the person changed its films
	ActivitySyncedToPlex   = "synced_to_plex"   // Sync to Plex put Mithrandir's films back in Plex
	ActivitySyncedFromPlex = "synced_from_plex" // Sync from Plex recorded the films Plex holds
	ActivityAdopted        = "adopted"          // Mithrandir started managing it
	ActivityDeleted        = "deleted"          // it was deleted from Plex
	ActivityAutoApplyOn    = "auto_apply_on"    // the person turned its auto-apply rule on
	ActivityAutoApplyOff   = "auto_apply_off"   // its auto-apply rule turned off
)

// MaxActivityFilms is how many of the films a change added, and of those it
// removed, an entry names. Its counts include the rest.
const MaxActivityFilms = 50

// Film names a film as it was when something changed.
type Film struct {
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
	// Key is the film's Plex rating key while a Sync to Plex has it
	// waiting, so two films with one title stay two. Entries leave it out.
	Key string `json:"key,omitempty"`
}

// FilmChange is the films a change added to a collection or playlist and
// those it removed.
type FilmChange struct {
	Added   []Film `json:"added,omitempty"`
	Removed []Film `json:"removed,omitempty"`
}

// Empty reports whether the change added and removed nothing.
func (c FilmChange) Empty() bool { return len(c.Added) == 0 && len(c.Removed) == 0 }

// Activity is one change Mithrandir made to one of the user's collections
// or playlists, in Plex or in its record of it, with the title it had then.
type Activity struct {
	ID, LibraryID, Kind, Target, Title string
	// Automatic is true when Mithrandir did it on its own, not at the
	// person's request.
	Automatic bool
	// Reason is one of the AutoApplyOff reasons when an auto-apply rule
	// turned itself off.
	Reason string
	// OutputID is the collection or playlist while Mithrandir still
	// manages it, and empty once it was deleted.
	OutputID string
	// Added and Removed count the films the change added and removed;
	// Films names up to MaxActivityFilms of each.
	Added, Removed int
	Films          FilmChange
	// AutoAdditionID is the addition an ActivityAutoAdded change made.
	// Undone says someone undid it; Undoable that it can still be undone.
	AutoAdditionID   string
	Undone, Undoable bool
	At               time.Time
}

// ActivityPage picks a page of the user's changes.
type ActivityPage struct {
	// Libraries are the libraries whose changes are listed, and
	// CollectionLibraries those of them whose collection changes are.
	Libraries, CollectionLibraries []string
	// The page starts after the entry at (BeforeAt, BeforeID); a zero
	// BeforeAt starts at the newest.
	BeforeAt time.Time
	BeforeID string
	Limit    int
}

// Activity lists a page of the user's changes, newest first. The filter
// runs before the limit, so a full page means there may be more.
func (t *Tenant) Activity(ctx context.Context, p ActivityPage) ([]Activity, error) {
	at := int64(math.MaxInt64)
	if !p.BeforeAt.IsZero() {
		at = p.BeforeAt.UnixMilli()
	}
	rows, err := t.s.q.ListActivity(ctx, db.ListActivityParams{
		UserID: t.userID, Libraries: jsonStrings(p.Libraries), CollectionLibraries: jsonStrings(p.CollectionLibraries),
		BeforeAt: at, BeforeID: p.BeforeID, Lim: int64(p.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list activity: %w", err)
	}
	out := make([]Activity, 0, len(rows))
	for _, r := range rows {
		a := Activity{
			ID: r.ID, LibraryID: r.LibraryID, Kind: r.Kind, Target: r.Target, Title: r.Title,
			Automatic: r.Automatic == 1, Reason: r.Reason, OutputID: r.LiveOutputID,
			Added: int(r.Added), Removed: int(r.Removed), AutoAdditionID: r.AutoAdditionID,
			Undone: r.Undone == 1, Undoable: r.Undoable == 1, At: fromMillis(r.CreatedAt),
		}
		if err := json.Unmarshal([]byte(r.Films), &a.Films); err != nil {
			return nil, fmt.Errorf("read activity films: %w", err)
		}
		out = append(out, a)
	}
	return out, nil
}

// PlanOutputResync adds put, the films a Sync to Plex of one of the
// user's outputs is about to put back in Plex or take out, to those it has
// waiting. FinishOutputResync records them all as one entry, so a sync
// that fails part way, or whose record fails, still records what it wrote
// once a later attempt finishes. A foreign output is ErrNotFound.
func (t *Tenant) PlanOutputResync(ctx context.Context, id string, put FilmChange) error {
	if put.Empty() {
		return nil
	}
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		waiting, err := resyncFilms(ctx, q, t, id)
		if err != nil {
			return err
		}
		waiting.Added = mergeFilms(waiting.Added, put.Added)
		waiting.Removed = mergeFilms(waiting.Removed, put.Removed)
		return setResyncFilms(ctx, q, t, id, waiting)
	})
}

// resyncFilms returns the films a Sync to Plex of one of the user's
// outputs has written or is writing, not yet recorded.
func resyncFilms(ctx context.Context, q *db.Queries, t *Tenant, id string) (FilmChange, error) {
	raw, err := q.GetManagedOutputResyncFilms(ctx, db.GetManagedOutputResyncFilmsParams{ID: id, UserID: t.userID})
	if err != nil {
		return FilmChange{}, notFound("read waiting re-sync films", err)
	}
	var c FilmChange
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return FilmChange{}, fmt.Errorf("read waiting re-sync films: %w", err)
	}
	return c, nil
}

func setResyncFilms(ctx context.Context, q *db.Queries, t *Tenant, id string, c FilmChange) error {
	raw, _ := json.Marshal(c) // A FilmChange always marshals.
	n, err := q.SetManagedOutputResyncFilms(ctx, db.SetManagedOutputResyncFilmsParams{Films: string(raw), ID: id, UserID: t.userID})
	return rowsOrNotFound("save waiting re-sync films", n, err)
}

// settled returns the waiting films of a Sync to Plex that has just
// finished that still hold, now Plex holds the recorded films: those it put
// back in that are recorded, and those it took out that are not. An edit or
// addition after an attempt failed may have taken a film out of the record
// or put one in, and has its own entry for that; a film it planned and never
// wrote is not recorded as written.
func settled(c FilmChange, items []db.ListManagedOutputItemsRow) FilmChange {
	recorded := make(map[string]bool, len(items))
	for _, it := range items {
		recorded[it.RatingKey] = true
	}
	keep := func(films []Film, want bool) []Film {
		return slices.DeleteFunc(films, func(f Film) bool { return recorded[f.Key] != want })
	}
	return FilmChange{Added: keep(c.Added, true), Removed: keep(c.Removed, false)}
}

// mergeFilms returns into with the films of add it lacks appended, by
// their Plex rating key: two films may share a title and year. It runs in
// linear time, since a sync can put back a whole large library.
func mergeFilms(into, add []Film) []Film {
	seen := make(map[string]bool, len(into)+len(add))
	for _, f := range into {
		seen[f.Key] = true
	}
	for _, f := range add {
		if !seen[f.Key] {
			seen[f.Key] = true
			into = append(into, f)
		}
	}
	return into
}

// jsonStrings is ids as a JSON array, for a query's json_each.
func jsonStrings(ids []string) string {
	b, _ := json.Marshal(emptyIfNil(ids)) // A []string always marshals.
	return string(b)
}

// change is an activity entry to record for one of the user's outputs.
type change struct {
	kind           string
	automatic      bool
	reason         string
	films          FilmChange
	autoAdditionID string
}

// record saves c for one of the user's outputs, with the output's library,
// kind and title as they are now.
func (t *Tenant) record(ctx context.Context, q *db.Queries, outputID string, c change) error {
	// A FilmChange always marshals.
	films, _ := json.Marshal(FilmChange{Added: firstFilms(c.films.Added), Removed: firstFilms(c.films.Removed)})
	automatic := int64(0)
	if c.automatic {
		automatic = 1
	}
	n, err := q.InsertActivity(ctx, db.InsertActivityParams{
		ID: t.s.newID(), AutoAdditionID: nullString(c.autoAdditionID), Kind: c.kind, Automatic: automatic,
		Reason: c.reason, Added: int64(len(c.films.Added)), Removed: int64(len(c.films.Removed)),
		Films: string(films), Now: t.s.nowMillis(), OutputID: outputID, UserID: t.userID,
	})
	return rowsOrNotFound("record activity", n, err)
}

// recordFilms runs edit, which changes the films recorded for one of the
// user's outputs, and records c with the films it added and removed. A
// change that added and removed none is not recorded, unless it made or
// adopted the output.
func (t *Tenant) recordFilms(ctx context.Context, q *db.Queries, outputID string, c change, edit func() error) error {
	before, err := outputFilms(ctx, q, t, outputID)
	if err != nil {
		return err
	}
	if err := edit(); err != nil {
		return err
	}
	after, err := outputFilms(ctx, q, t, outputID)
	if err != nil {
		return err
	}
	c.films = filmChange(before, after)
	if c.films.Empty() && c.kind != ActivityCreated && c.kind != ActivityAdopted {
		return nil
	}
	return t.record(ctx, q, outputID, c)
}

// outputFilms returns the live films recorded for one of the user's
// outputs, in order.
func outputFilms(ctx context.Context, q *db.Queries, t *Tenant, outputID string) ([]db.ListManagedOutputItemsRow, error) {
	rows, err := q.ListManagedOutputItems(ctx, db.ListManagedOutputItemsParams{ID: outputID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list managed output items: %w", err)
	}
	return rows, nil
}

// filmChange returns the films in after but not before, in after's order,
// and those in before but not after, in before's.
func filmChange(before, after []db.ListManagedOutputItemsRow) FilmChange {
	in := func(rows []db.ListManagedOutputItemsRow) map[string]bool {
		m := make(map[string]bool, len(rows))
		for _, r := range rows {
			m[r.ID] = true
		}
		return m
	}
	was, is := in(before), in(after)
	var c FilmChange
	for _, r := range after {
		if !was[r.ID] {
			c.Added = append(c.Added, Film{Title: r.Title, Year: int(r.Year)})
		}
	}
	for _, r := range before {
		if !is[r.ID] {
			c.Removed = append(c.Removed, Film{Title: r.Title, Year: int(r.Year)})
		}
	}
	return c
}

func firstFilms(films []Film) []Film {
	out := make([]Film, 0, min(len(films), MaxActivityFilms))
	for _, f := range films[:min(len(films), MaxActivityFilms)] {
		out = append(out, Film{Title: f.Title, Year: f.Year})
	}
	return out
}
