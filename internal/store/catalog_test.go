package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"
)

func mustConnection(t *testing.T, tn *Tenant, id string) PlexConnection {
	t.Helper()
	c, err := tn.SavePlexConnection(context.Background(), PlexConnection{
		ID: id, MachineIdentifier: "pms-" + id, Role: PlexRoleOwner, BaseURL: "https://pms.example",
		EndpointKind: EndpointLocal, ServerTokenSealed: []byte("sealed"), VerifiedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCatalogSyncSoftDeletesAndRestores(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")

	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := tn.SaveLibrary(ctx, conn.ID, "1", "Films", "movie", true); err != nil || again.ID != lib.ID || again.Title != "Films" {
		t.Fatalf("SaveLibrary again = %+v, %v, want the same library renamed", again, err)
	}
	a := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Year: 1950,
		GUIDs: []string{"imdb://tt1"}, Directors: []string{"Ada"}, Genres: []string{"Drama", "Crime"}, Cast: []string{"Fay"}}
	b := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	if n, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{a, b}); err != nil || len(n) != 2 {
		t.Fatalf("SaveLibraryItems = %v, %v, want 2 added", n, err)
	}
	cols := []CatalogCollection{{RatingKey: "90", Title: "Both", ItemRatingKeys: []string{"11", "10", "404"}}}
	if n, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, cols); err != nil || n != 0 {
		t.Fatalf("FinishLibrarySync = %d, %v, want 0 removed", n, err)
	}

	// The second sync no longer sees Beta or the collection.
	if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-2", []CatalogItem{a}); err != nil {
		t.Fatal(err)
	}
	if n, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-2", time.Time{}, nil); err != nil || n != 1 {
		t.Fatalf("FinishLibrarySync = %d, %v, want 1 removed", n, err)
	}
	items, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("LibraryItems = %v, %v", items, err)
	}
	if got := items[0]; got.Title != "Alpha" || !got.DeletedAt.IsZero() || !slices.Equal(got.Genres, a.Genres) ||
		!slices.Equal(got.GUIDs, a.GUIDs) || !slices.Equal(got.Cast, a.Cast) || !slices.Equal(got.Directors, a.Directors) {
		t.Errorf("Alpha = %+v", got)
	}
	if items[1].Title != "Beta" || items[1].DeletedAt.IsZero() {
		t.Errorf("Beta = %+v, want soft-deleted", items[1])
	}
	if got, err := tn.PlexCollections(ctx, lib.ID); err != nil || len(got) != 0 {
		t.Errorf("PlexCollections = %v, %v, want none", got, err)
	}

	// Seen again, Beta comes back, as an update rather than an addition.
	if n, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-3", []CatalogItem{a, b}); err != nil || len(n) != 0 {
		t.Fatalf("SaveLibraryItems = %v, %v, want none added", n, err)
	}
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-3", time.Time{}, cols); err != nil {
		t.Fatal(err)
	}
	items, _ = tn.LibraryItems(ctx, lib.ID)
	if !items[1].DeletedAt.IsZero() {
		t.Errorf("Beta after resync = %+v, want live", items[1])
	}
	got, err := tn.PlexCollections(ctx, lib.ID)
	if err != nil || len(got) != 1 || !slices.Equal(got[0].ItemRatingKeys, []string{"11", "10"}) {
		t.Errorf("PlexCollections = %+v, %v, want Both with live members in order", got, err)
	}
}

// The end of a sync works through a big library in steps: more collections
// than one transaction saves and more unseen items than one statement
// soft-deletes. A collection member the sync did not see is left out,
// though it is still a live item while the collections are saved.
func TestFinishLibrarySyncWorksInSteps(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	const films = unseenItemsPerStatement + 250
	items := make([]CatalogItem, films)
	for i := range items {
		items[i] = CatalogItem{RatingKey: strconv.Itoa(1000 + i), MediaType: "movie", Title: fmt.Sprintf("Film %04d", i)}
	}
	if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", items); err != nil {
		t.Fatal(err)
	}
	if n, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, nil); err != nil || n != 0 {
		t.Fatalf("FinishLibrarySync = %d, %v, want 0 removed", n, err)
	}

	// The second sync sees the first two films only.
	if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-2", items[:2]); err != nil {
		t.Fatal(err)
	}
	cols := make([]CatalogCollection, 2*collectionsPerTx+1)
	for i := range cols {
		cols[i] = CatalogCollection{RatingKey: strconv.Itoa(5000 + i), Title: fmt.Sprintf("Collection %03d", i), ItemRatingKeys: []string{"1001", "1002", "1000"}}
	}
	if n, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-2", time.Time{}, cols); err != nil || n != films-2 {
		t.Fatalf("FinishLibrarySync = %d, %v, want %d removed", n, err, films-2)
	}
	got, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil || len(got) != films {
		t.Fatalf("LibraryItems = %d items, %v, want %d", len(got), err, films)
	}
	live := 0
	for _, it := range got {
		if it.DeletedAt.IsZero() {
			live++
		}
	}
	if live != 2 {
		t.Errorf("live items = %d, want the 2 the second sync saw", live)
	}
	saved, err := tn.PlexCollections(ctx, lib.ID)
	if err != nil || len(saved) != len(cols) {
		t.Fatalf("PlexCollections = %d, %v, want %d", len(saved), err, len(cols))
	}
	for _, c := range saved {
		if !slices.Equal(c.ItemRatingKeys, []string{"1001", "1000"}) {
			t.Fatalf("collection %s members = %q, want the two seen films in Plex's order", c.Title, c.ItemRatingKeys)
		}
	}
}

func TestCatalogIsScopedToItsOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	conn := mustConnection(t, a, "conn-a")
	lib, err := a.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{{RatingKey: "10", MediaType: "movie", Title: "Alpha"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := b.SaveLibrary(ctx, conn.ID, "2", "Mine", "movie", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveLibrary on a foreign connection = %v, want ErrNotFound", err)
	}
	if _, err := b.SaveLibraryItems(ctx, lib.ID, "sync-x", []CatalogItem{{RatingKey: "12", MediaType: "movie"}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveLibraryItems into a foreign library = %v, want ErrNotFound", err)
	}
	if _, err := b.FinishLibrarySync(ctx, lib.ID, "sync-x", time.Time{}, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("FinishLibrarySync of a foreign library = %v, want ErrNotFound", err)
	}
	if libs, _ := b.Libraries(ctx); len(libs) != 0 {
		t.Errorf("other user's libraries = %v, want none", libs)
	}
	if items, _ := b.LibraryItems(ctx, lib.ID); len(items) != 0 {
		t.Errorf("other user's view of a foreign library = %v, want no items", items)
	}
	if items, _ := a.LibraryItems(ctx, lib.ID); len(items) != 1 || !items[0].DeletedAt.IsZero() {
		t.Errorf("owner's items after the other user's attempts = %v", items)
	}
}

func TestEnqueueJobOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)

	first, created, err := a.EnqueueJobOnce(ctx, "plex.sync", []byte("conn-1"))
	if err != nil || !created {
		t.Fatalf("first EnqueueJobOnce = %v, %v", created, err)
	}
	again, created, err := a.EnqueueJobOnce(ctx, "plex.sync", []byte("conn-1"))
	if err != nil || created || again.ID != first.ID {
		t.Errorf("second EnqueueJobOnce = %s, %v, %v, want the queued run %s", again.ID, created, err, first.ID)
	}
	if _, created, _ := a.EnqueueJobOnce(ctx, "plex.sync", []byte("conn-2")); !created {
		t.Error("another payload was not queued")
	}
	if _, created, _ := b.EnqueueJobOnce(ctx, "plex.sync", []byte("conn-1")); !created {
		t.Error("another user's job was not queued")
	}
	if n := countMessages(t, s); n != 3 {
		t.Errorf("queue holds %d messages, want 3", n)
	}

	// Once the run is final, a new one is queued.
	if err := s.FinishJob(ctx, first.ID, ""); err != nil {
		t.Fatal(err)
	}
	if next, created, err := a.EnqueueJobOnce(ctx, "plex.sync", []byte("conn-1")); err != nil || !created || next.ID == first.ID {
		t.Errorf("EnqueueJobOnce after finish = %s, %v, %v, want a new run", next.ID, created, err)
	}
}

func TestCatalogKeepsStudioLabelsAndSummary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, err := a.SaveLibrary(ctx, mustConnection(t, a, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Studio: "Harbor Pictures",
		Labels: []string{"Favorites", "Restored"}, Summary: "A harbor at night.", Genres: []string{"Drama"}}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	if _, err := a.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{alpha, beta}); err != nil {
		t.Fatal(err)
	}
	items, err := a.LibraryItems(ctx, lib.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("LibraryItems = %v, %v", items, err)
	}
	if got := items[0]; got.Studio != alpha.Studio || got.Summary != alpha.Summary ||
		!slices.Equal(got.Labels, alpha.Labels) || !slices.Equal(got.Genres, alpha.Genres) {
		t.Errorf("Alpha = %+v", got)
	}
	if got := items[1]; got.Studio != "" || got.Summary != "" || got.Labels != nil {
		t.Errorf("Beta = %+v, want no studio, labels or summary", got)
	}
	detail, err := a.Item(ctx, lib.ID, items[0].ID)
	if err != nil || detail.Studio != alpha.Studio || detail.Summary != alpha.Summary || !slices.Equal(detail.Labels, alpha.Labels) {
		t.Errorf("Item = %+v, %v", detail, err)
	}

	// A re-sync changes the studio and summary, drops a label and gives
	// Beta a studio.
	alpha.Studio, alpha.Summary, alpha.Labels = "Northlight Films", "", []string{"Restored"}
	beta.Studio = "Stubworks"
	if _, err := a.SaveLibraryItems(ctx, lib.ID, "sync-2", []CatalogItem{alpha, beta}); err != nil {
		t.Fatal(err)
	}
	items, _ = a.LibraryItems(ctx, lib.ID)
	if got := items[0]; got.Studio != "Northlight Films" || got.Summary != "" || !slices.Equal(got.Labels, []string{"Restored"}) {
		t.Errorf("Alpha after re-sync = %+v", got)
	}
	if items[1].Studio != "Stubworks" {
		t.Errorf("Beta after re-sync = %+v, want studio Stubworks", items[1])
	}

	// Another user sees none of it.
	if got, _ := b.LibraryItems(ctx, lib.ID); len(got) != 0 {
		t.Errorf("other user's LibraryItems = %v, want none", got)
	}
	if _, err := b.Item(ctx, lib.ID, items[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("other user's Item = %v, want ErrNotFound", err)
	}
}

func TestCatalogGoneLibrariesAreHiddenUntilSeenAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	conn := mustConnection(t, tn, "conn-a")
	movies, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	silents, err := tn.SaveLibrary(ctx, conn.ID, "2", "Silents", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, lib := range []Library{movies, silents} {
		if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{{RatingKey: "10" + lib.SectionKey, MediaType: "movie", Title: "Alpha"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, nil); err != nil {
			t.Fatal(err)
		}
	}

	// Another user cannot mark the owner's libraries gone.
	if n, err := other.MarkGoneLibraries(ctx, conn.ID, nil); err != nil || n != 0 {
		t.Fatalf("MarkGoneLibraries by another user = %d, %v, want 0 marked", n, err)
	}
	// The next sync of the connection no longer sees section 2.
	if n, err := tn.MarkGoneLibraries(ctx, conn.ID, []string{"1"}); err != nil || n != 1 {
		t.Fatalf("MarkGoneLibraries = %d, %v, want 1 marked", n, err)
	}
	if n, err := tn.MarkGoneLibraries(ctx, conn.ID, []string{"1"}); err != nil || n != 0 {
		t.Errorf("MarkGoneLibraries again = %d, %v, want 0 newly marked", n, err)
	}
	if _, err := tn.Library(ctx, silents.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Library of a gone section = %v, want ErrNotFound", err)
	}
	if libs, err := tn.Libraries(ctx); err != nil || len(libs) != 1 || libs[0].ID != movies.ID {
		t.Errorf("Libraries = %v, %v, want only Movies", libs, err)
	}
	if sums, err := tn.LibrarySummaries(ctx); err != nil || len(sums) != 1 || sums[0].ID != movies.ID {
		t.Errorf("LibrarySummaries = %v, %v, want only Movies", sums, err)
	}
	if items, err := tn.LibraryItems(ctx, silents.ID); err != nil || len(items) != 1 || !items[0].DeletedAt.IsZero() {
		t.Errorf("items of a gone library = %v, %v, want kept and live", items, err)
	}

	// The section comes back: its next finished sync clears the mark.
	again, err := tn.SaveLibrary(ctx, conn.ID, "2", "Silents", "movie", true)
	if err != nil || again.ID != silents.ID {
		t.Fatalf("SaveLibrary of the returning section = %+v, %v, want the same library", again, err)
	}
	if _, err := tn.Library(ctx, silents.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Library before the returning section finished syncing = %v, want ErrNotFound", err)
	}
	if _, err := tn.FinishLibrarySync(ctx, silents.ID, "sync-2", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.Library(ctx, silents.ID); err != nil {
		t.Errorf("Library after the section came back = %v", err)
	}
	if libs, _ := tn.Libraries(ctx); len(libs) != 2 {
		t.Errorf("Libraries after the section came back = %v, want both", libs)
	}
}

func TestLibraryEnabledFlag(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, admin := mustUser(t, s, "plex-a", RoleAdmin)
	_, member := mustUser(t, s, "plex-b", RoleMember)
	_, otherAdmin := mustUser(t, s, "plex-c", RoleAdmin)
	conn := mustConnection(t, admin, "conn-a")

	off, err := admin.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", false)
	if err != nil || off.Enabled {
		t.Fatalf("SaveLibrary off = %+v, %v, want a library that is off", off, err)
	}
	on, err := admin.SaveLibrary(ctx, conn.ID, "2", "Silents", "movie", true)
	if err != nil || !on.Enabled {
		t.Fatalf("SaveLibrary on = %+v, %v, want a library that is on", on, err)
	}
	// Saving an existing library again keeps its flag.
	if again, err := admin.SaveLibrary(ctx, conn.ID, "1", "Films", "movie", true); err != nil || again.Enabled {
		t.Errorf("SaveLibrary again = %+v, %v, want it still off", again, err)
	}

	// Turning on a member's libraries turns on only a member's own: an
	// admin's stay as the admin left them, whoever asks.
	memberConn := mustConnection(t, member, "conn-m")
	memberOff, err := member.SaveLibrary(ctx, memberConn.ID, "1", "Movies", "movie", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tn := range []*Tenant{admin, member} {
		if err := tn.TurnOnMemberLibraries(ctx, conn.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := admin.Library(ctx, off.ID); got.Enabled {
		t.Errorf("admin's library after TurnOnMemberLibraries = %+v, want still off", got)
	}
	if err := member.TurnOnMemberLibraries(ctx, memberConn.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := member.Library(ctx, memberOff.ID); err != nil || !got.Enabled {
		t.Errorf("member's library after TurnOnMemberLibraries = %+v, %v, want on", got, err)
	}

	a, err := admin.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, off.ID, true); err != nil {
		t.Fatal(err)
	}
	if got, err := admin.Library(ctx, off.ID); err != nil || !got.Enabled {
		t.Errorf("Library after turning it on = %+v, %v", got, err)
	}
	if err := a.SetLibraryEnabled(ctx, "no-such-library", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetLibraryEnabled unknown = %v, want ErrNotFound", err)
	}

	// Another admin cannot reach this admin's library.
	b, err := otherAdmin.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SetLibraryEnabled(ctx, on.ID, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("another admin SetLibraryEnabled = %v, want ErrNotFound", err)
	}
	if got, _ := admin.Library(ctx, on.ID); !got.Enabled {
		t.Errorf("library after another admin's attempt = %+v, want still on", got)
	}

	// A gone library is not found.
	if _, err := admin.MarkGoneLibraries(ctx, conn.ID, []string{"1"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, on.ID, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetLibraryEnabled on a gone library = %v, want ErrNotFound", err)
	}
}

func TestLibraryEnabledMigrationKeepsLibrariesWithFilms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 17); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO libraries (id, user_id, connection_id, section_key, title, media_type, created_at, updated_at)
		 VALUES ('lib-films', ?1, ?2, '1', 'Movies', 'movie', 0, 0),
		        ('lib-empty', ?1, ?2, '2', 'Empty', 'movie', 0, 0),
		        ('lib-deleted', ?1, ?2, '3', 'Gone films', 'movie', 0, 0)`,
		`INSERT INTO library_items (id, user_id, library_id, rating_key, media_type, last_sync_id, deleted_at, created_at, updated_at)
		 VALUES ('it-1', ?1, 'lib-films', '10', 'movie', 's', NULL, 0, 0),
		        ('it-2', ?1, 'lib-deleted', '11', 'movie', 's', 5, 0, 0)`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt, tn.UserID(), conn.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"lib-films": true, "lib-empty": false, "lib-deleted": false} {
		if got, err := tn.Library(ctx, id); err != nil || got.Enabled != want {
			t.Errorf("%s after migrating = %+v, %v, want enabled %v", id, got, err, want)
		}
	}
}

func TestFinishLibrarySyncRecordsWhenTheSyncStarted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, err := tn.SaveLibrary(ctx, mustConnection(t, tn, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	if !lib.SyncStartedAt.IsZero() {
		t.Errorf("SyncStartedAt before any sync = %v, want zero", lib.SyncStartedAt)
	}

	started := *now
	*now = now.Add(5 * time.Minute)
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", started, nil); err != nil {
		t.Fatal(err)
	}
	got, err := tn.Library(ctx, lib.ID)
	if err != nil || !got.SyncStartedAt.Equal(started) || !got.SyncedAt.Equal(*now) {
		t.Errorf("after a sync from %v to %v: started %v, synced %v (%v)", started, *now, got.SyncStartedAt, got.SyncedAt, err)
	}
	all, err := tn.Libraries(ctx)
	if err != nil || len(all) != 1 || !all[0].SyncStartedAt.Equal(started) {
		t.Errorf("Libraries = %+v, %v, want the same start time", all, err)
	}

	// A caller with no start time gets the time the sync finished.
	*now = now.Add(time.Hour)
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-2", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := tn.Library(ctx, lib.ID); err != nil || !got.SyncStartedAt.Equal(*now) || !got.SyncedAt.Equal(*now) {
		t.Errorf("with no start time: started %v, synced %v (%v), want both %v", got.SyncStartedAt, got.SyncedAt, err, *now)
	}
}

// A resync leaves an item whose details did not change alone and only marks
// it seen; a changed item links to a new details row with its own facets
// and GUIDs.
func TestSyncLibraryItemsRewritesOnlyChangedItems(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	a := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Year: 1950, Studio: "Harbor",
		GUIDs: []string{"imdb://tt1", "tmdb://1"}, Directors: []string{"Ada"}, Genres: []string{"Drama", "Crime"}, Cast: []string{"Fay", "Gil"}, Labels: []string{"Kids"}}
	b := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta", Genres: []string{"Comedy"}}
	c := CatalogItem{RatingKey: "12", MediaType: "movie", Title: "Gamma", GUIDs: []string{"imdb://tt3"}}
	sync := func(syncID string, items ...CatalogItem) SavedItems {
		t.Helper()
		saved, err := tn.SyncLibraryItems(ctx, lib.ID, syncID, items)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tn.FinishLibrarySync(ctx, lib.ID, syncID, time.Time{}, nil); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	// details returns the details row an item links to, which a rewrite of
	// changed details replaces, how many facet and GUID rows hang under it,
	// and the sync that last saw the item.
	details := func(rk string) (id int64, rows int, lastSync string) {
		t.Helper()
		if err := s.db.QueryRowContext(ctx, `
			SELECT i.details_id, i.last_sync_id,
				(SELECT COUNT(*) FROM item_facets f WHERE f.details_id = i.details_id)
				+ (SELECT COUNT(*) FROM item_guids g WHERE g.details_id = i.details_id)
			FROM library_items i WHERE i.rating_key = ?`, rk).Scan(&id, &lastSync, &rows); err != nil {
			t.Fatal(err)
		}
		return id, rows, lastSync
	}

	if saved := sync("sync-1", a, b, c); len(saved.Added) != 3 || saved.Changed != 0 {
		t.Fatalf("first sync = %+v, want 3 added", saved)
	}
	aDetails, aRows, _ := details("10")
	if aRows != 9 { // 2 GUIDs, 1 director, 2 genres, 2 cast, 1 studio, 1 label
		t.Fatalf("Alpha has %d facet and GUID rows, want 9", aRows)
	}
	bDetails, _, _ := details("11")
	before, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Beta changes genre and Gamma is not seen.
	b2 := b
	b2.Genres = []string{"Comedy", "Romance"}
	if saved := sync("sync-2", a, b2); len(saved.Added) != 0 || saved.Changed != 1 {
		t.Fatalf("second sync = %+v, want only Beta changed", saved)
	}
	if got, rows, last := details("10"); got != aDetails || rows != aRows || last != "sync-2" {
		t.Errorf("Alpha links to details %d with %d rows, marked %q, want %d with %d untouched and marked sync-2", got, rows, last, aDetails, aRows)
	}
	if got, rows, _ := details("11"); got == bDetails || rows != 2 {
		t.Errorf("Beta links to details %d with %d rows, want new details (not %d) with its 2 genres", got, rows, bDetails)
	}
	after, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after[0], before[0]) {
		t.Errorf("Alpha = %+v, want %+v", after[0], before[0])
	}
	if !slices.Equal(after[1].Genres, b2.Genres) {
		t.Errorf("Beta genres = %q, want %q", after[1].Genres, b2.Genres)
	}
	if after[2].DeletedAt.IsZero() {
		t.Errorf("Gamma = %+v, want soft-deleted", after[2])
	}

	// Gamma comes back unchanged: it is live again, as an update.
	if saved := sync("sync-3", a, b2, c); len(saved.Added) != 0 || saved.Changed != 1 {
		t.Fatalf("third sync = %+v, want Gamma back as a change", saved)
	}
	after, _ = tn.LibraryItems(ctx, lib.ID)
	if !after[2].DeletedAt.IsZero() || !slices.Equal(after[2].GUIDs, c.GUIDs) {
		t.Errorf("Gamma after it came back = %+v", after[2])
	}
}
