package store

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
)

// A whole-library read takes the library a chunk at a time, each chunk in
// its own short read, and still returns every item with its details.
func TestLibraryItemsReadsInChunks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	s.itemChunk = 3
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	other, err := tn.SaveLibrary(ctx, conn.ID, "2", "Other", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	var items []CatalogItem
	for i := range 8 {
		items = append(items, CatalogItem{
			RatingKey: fmt.Sprint(100 + i), MediaType: "movie", Title: fmt.Sprintf("Film %c", 'H'-i), Year: 1950 + i,
			GUIDs: []string{fmt.Sprintf("imdb://tt%d", i)}, Genres: []string{"Drama", fmt.Sprint("G", i)}, Cast: []string{"Fay"}, Studio: "Harbor",
		})
	}
	if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", items); err != nil {
		t.Fatal(err)
	}
	// One is soft-deleted; another library's items stay out.
	if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-2", items[1:]); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-2", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.SaveLibraryItems(ctx, other.ID, "sync-1", []CatalogItem{{RatingKey: "100", MediaType: "movie", Title: "Elsewhere"}}); err != nil {
		t.Fatal(err)
	}

	got, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 8 {
		t.Fatalf("LibraryItems = %d items, want 8", len(got))
	}
	for i, it := range got {
		want := items[7-i] // by title: Film A is the last saved
		if it.Title != want.Title || !slices.Equal(it.GUIDs, want.GUIDs) || !slices.Equal(it.Genres, want.Genres) ||
			!slices.Equal(it.Cast, want.Cast) || it.Studio != want.Studio || it.Year != want.Year {
			t.Errorf("item %d = %+v, want %+v", i, it, want)
		}
		if deleted := !it.DeletedAt.IsZero(); deleted != (want.RatingKey == "100") {
			t.Errorf("item %s deleted = %v", it.RatingKey, deleted)
		}
	}

	// Writes between chunks neither fail the read nor break an item's rows.
	n := 0
	err = tn.EachLibraryItemChunk(ctx, lib.ID, func(chunk []LibraryItem) error {
		n++
		if len(chunk) > 3 {
			t.Errorf("chunk of %d items, want at most 3", len(chunk))
		}
		changed := slices.Clone(items)
		for i := range changed {
			changed[i].Genres = []string{"Changed", fmt.Sprint(n)}
		}
		_, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-3", changed)
		return err
	})
	if err != nil || n != 3 {
		t.Fatalf("EachLibraryItemChunk = %d chunks, %v; want 3", n, err)
	}
}

// Items read by ID come with their details, and only from the library.
func TestLibraryItemsByID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, otherUser := mustUser(t, s, "plex-b", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	a := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", GUIDs: []string{"imdb://tt1"}, Directors: []string{"Ada"}, Labels: []string{"Kids"}}
	b := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta", Genres: []string{"Comedy"}}
	added, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{a, b})
	if err != nil {
		t.Fatal(err)
	}
	got, err := tn.LibraryItemsByID(ctx, lib.ID, []string{added[1], added[0], "nope"})
	if err != nil || len(got) != 2 {
		t.Fatalf("LibraryItemsByID = %+v, %v; want Alpha and Beta", got, err)
	}
	if got[0].Title != "Alpha" || !reflect.DeepEqual(got[0].CatalogItem, a) || got[1].Title != "Beta" || !slices.Equal(got[1].Genres, b.Genres) {
		t.Errorf("LibraryItemsByID = %+v", got)
	}
	if got, err := otherUser.LibraryItemsByID(ctx, lib.ID, added); err != nil || len(got) != 0 {
		t.Errorf("another user's LibraryItemsByID = %+v, %v; want none", got, err)
	}
}
