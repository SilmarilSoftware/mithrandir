package store

import (
	"context"
	"errors"
	"slices"
	"testing"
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
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")

	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := tn.SaveLibrary(ctx, conn.ID, "1", "Films", "movie"); err != nil || again.ID != lib.ID || again.Title != "Films" {
		t.Fatalf("SaveLibrary again = %+v, %v, want the same library renamed", again, err)
	}
	a := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Year: 1950,
		GUIDs: []string{"imdb://tt1"}, Directors: []string{"Ada"}, Genres: []string{"Drama", "Crime"}, Cast: []string{"Fay"}}
	b := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	if err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{a, b}); err != nil {
		t.Fatal(err)
	}
	cols := []CatalogCollection{{RatingKey: "90", Title: "Both", ItemRatingKeys: []string{"11", "10", "404"}}}
	if n, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", cols); err != nil || n != 0 {
		t.Fatalf("FinishLibrarySync = %d, %v, want 0 removed", n, err)
	}

	// The second sync no longer sees Beta or the collection.
	if err := tn.SaveLibraryItems(ctx, lib.ID, "sync-2", []CatalogItem{a}); err != nil {
		t.Fatal(err)
	}
	if n, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-2", nil); err != nil || n != 1 {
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

	// Seen again, Beta comes back.
	if err := tn.SaveLibraryItems(ctx, lib.ID, "sync-3", []CatalogItem{a, b}); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-3", cols); err != nil {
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

func TestCatalogIsScopedToItsOwner(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	conn := mustConnection(t, a, "conn-a")
	lib, err := a.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{{RatingKey: "10", MediaType: "movie", Title: "Alpha"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := b.SaveLibrary(ctx, conn.ID, "2", "Mine", "movie"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveLibrary on a foreign connection = %v, want ErrNotFound", err)
	}
	if err := b.SaveLibraryItems(ctx, lib.ID, "sync-x", []CatalogItem{{RatingKey: "12", MediaType: "movie"}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveLibraryItems into a foreign library = %v, want ErrNotFound", err)
	}
	if _, err := b.FinishLibrarySync(ctx, lib.ID, "sync-x", nil); !errors.Is(err, ErrNotFound) {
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
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, err := a.SaveLibrary(ctx, mustConnection(t, a, "conn-a").ID, "1", "Movies", "movie")
	if err != nil {
		t.Fatal(err)
	}
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Studio: "Harbor Pictures",
		Labels: []string{"Favorites", "Restored"}, Summary: "A harbor at night.", Genres: []string{"Drama"}}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	if err := a.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{alpha, beta}); err != nil {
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
	if err := a.SaveLibraryItems(ctx, lib.ID, "sync-2", []CatalogItem{alpha, beta}); err != nil {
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
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	conn := mustConnection(t, tn, "conn-a")
	movies, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie")
	if err != nil {
		t.Fatal(err)
	}
	silents, err := tn.SaveLibrary(ctx, conn.ID, "2", "Silents", "movie")
	if err != nil {
		t.Fatal(err)
	}
	for _, lib := range []Library{movies, silents} {
		if err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{{RatingKey: "10" + lib.SectionKey, MediaType: "movie", Title: "Alpha"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", nil); err != nil {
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
	again, err := tn.SaveLibrary(ctx, conn.ID, "2", "Silents", "movie")
	if err != nil || again.ID != silents.ID {
		t.Fatalf("SaveLibrary of the returning section = %+v, %v, want the same library", again, err)
	}
	if _, err := tn.Library(ctx, silents.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Library before the returning section finished syncing = %v, want ErrNotFound", err)
	}
	if _, err := tn.FinishLibrarySync(ctx, silents.ID, "sync-2", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.Library(ctx, silents.ID); err != nil {
		t.Errorf("Library after the section came back = %v", err)
	}
	if libs, _ := tn.Libraries(ctx); len(libs) != 2 {
		t.Errorf("Libraries after the section came back = %v, want both", libs)
	}
}
