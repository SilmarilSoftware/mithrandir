package store

import (
	"bytes"
	"context"
	"encoding/hex"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"time"
)

// detailsOf returns the details row each of the library's items links to,
// by title.
func detailsOf(t *testing.T, s *Store, libraryID string) map[string]int64 {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), `SELECT title, details_id FROM library_items WHERE library_id = ?`, libraryID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var title string
		var id int64
		if err := rows.Scan(&title, &id); err != nil {
			t.Fatalf("an item with no details row: %v", err)
		}
		out[title] = id
	}
	return out
}

// detailsRows counts the shared details rows of every user together.
func detailsRows(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(context.Background(), `SELECT count(*) FROM item_details`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// twoUsersOneServer gives two users a library each, as two users of one
// Plex server have.
func twoUsersOneServer(t *testing.T, s *Store) (a, b *Tenant, libA, libB Library) {
	t.Helper()
	ctx := context.Background()
	_, a = mustUser(t, s, "plex-a", RoleAdmin)
	_, b = mustUser(t, s, "plex-b", RoleMember)
	var err error
	if libA, err = a.SaveLibrary(ctx, mustConnection(t, a, "conn-a").ID, "1", "Movies", "movie", true); err != nil {
		t.Fatal(err)
	}
	if libB, err = b.SaveLibrary(ctx, mustConnection(t, b, "conn-b").ID, "1", "Movies", "movie", true); err != nil {
		t.Fatal(err)
	}
	return a, b, libA, libB
}

func syncAll(t *testing.T, tn *Tenant, libraryID, syncID string, items ...CatalogItem) {
	t.Helper()
	ctx := context.Background()
	if _, err := tn.SyncLibraryItems(ctx, libraryID, syncID, items); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.FinishLibrarySync(ctx, libraryID, syncID, time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
}

// Two users who read the same film from Plex link their own items to one
// details row. A user whose film changes moves to a new row at their own
// sync, and the row the other user still links to stays as it was.
func TestSyncLinksItemsToSharedDetails(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", PlexGUID: "plex://movie/a", Title: "Alpha", Year: 1950, Summary: "One.",
		GUIDs: []string{"imdb://tt1"}, Directors: []string{"Ada"}, Genres: []string{"Drama"}, Cast: []string{"Fay"}, Thumb: "/thumb/1"}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	hidden := CatalogItem{RatingKey: "12", MediaType: "movie", Title: "Hidden"}

	// Plex shows b two of a's three films.
	syncAll(t, a, libA.ID, "sync-a1", alpha, beta, hidden)
	syncAll(t, b, libB.ID, "sync-b1", alpha, beta)
	da, db := detailsOf(t, s, libA.ID), detailsOf(t, s, libB.ID)
	if da["Alpha"] != db["Alpha"] || da["Beta"] != db["Beta"] || da["Alpha"] == da["Beta"] {
		t.Fatalf("details of a = %v, of b = %v, want the same row for the same film", da, db)
	}
	if _, ok := db["Hidden"]; ok || len(db) != 2 {
		t.Fatalf("b's items = %v, want only the two films Plex shows b", db)
	}
	if n := detailsRows(t, s); n != 3 {
		t.Fatalf("details rows = %d, want one for each film", n)
	}

	// A new poster or runtime is not a shared detail: the item keeps its row.
	poster := alpha
	poster.Thumb, poster.Duration = "/thumb/2", time.Hour
	syncAll(t, a, libA.ID, "sync-a2", poster, beta, hidden)
	if got := detailsOf(t, s, libA.ID); !reflect.DeepEqual(got, da) {
		t.Errorf("details after a poster change = %v, want %v", got, da)
	}

	// A changed summary is: a moves to a new row, and b keeps the old one.
	changed := poster
	changed.Summary = "Two."
	syncAll(t, a, libA.ID, "sync-a3", changed, beta, hidden)
	if got := detailsOf(t, s, libA.ID); got["Alpha"] == da["Alpha"] || got["Beta"] != da["Beta"] {
		t.Errorf("details after a summary change = %v, want a new row for Alpha only (was %v)", got, da)
	}
	if got := detailsOf(t, s, libB.ID); !reflect.DeepEqual(got, db) {
		t.Errorf("b's details after a's sync = %v, want them untouched, %v", got, db)
	}
	if n := detailsRows(t, s); n != 4 {
		t.Errorf("details rows = %d, want the old Alpha row kept while b links to it", n)
	}

	// Once b's sync sees the change too, nothing links to the old row.
	syncAll(t, b, libB.ID, "sync-b2", changed, beta)
	if got, want := detailsOf(t, s, libB.ID)["Alpha"], detailsOf(t, s, libA.ID)["Alpha"]; got != want {
		t.Errorf("b's Alpha links to %d, want a's row %d", got, want)
	}
	if n := detailsRows(t, s); n != 3 {
		t.Errorf("details rows = %d, want the unlinked row deleted", n)
	}
}

// facetRows counts the facet and GUID rows stored for all users.
func facetRows(t *testing.T, s *Store) (n int) {
	t.Helper()
	if err := s.db.QueryRowContext(context.Background(),
		`SELECT (SELECT count(*) FROM item_facets) + (SELECT count(*) FROM item_guids)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// itemsByTitle returns a library's items by title, without the fields that
// differ between two users' rows of one film.
func itemsByTitle(t *testing.T, tn *Tenant, libraryID string) map[string]LibraryItem {
	t.Helper()
	items, err := tn.LibraryItems(context.Background(), libraryID)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]LibraryItem, len(items))
	for _, it := range items {
		it.ID, it.LibraryID, it.RatingKey, it.Thumb = "", "", "", ""
		out[it.Title] = it
	}
	return out
}

// The cast, crew, genres, studio, labels and external IDs of a film are
// stored once: the sync of a second user of the server writes none, and
// both read the same ones through their own items.
func TestFacetsAndGUIDsAreStoredOncePerDetails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Year: 1950, Studio: "Harbor", Thumb: "/thumb/1",
		GUIDs: []string{"imdb://tt1", "tmdb://1"}, Directors: []string{"Ada"}, Genres: []string{"Drama", "Crime"}, Cast: []string{"Fay", "Gil"}, Labels: []string{"Kids"}}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta", Genres: []string{"Comedy"}}
	// The same film twice in one library, as Plex lists a duplicate.
	twin := alpha
	twin.RatingKey = "13"

	syncAll(t, a, libA.ID, "sync-a1", alpha, beta, twin)
	const rows = 9 + 1 // Alpha: 2 GUIDs, 1 director, 2 genres, 2 cast, 1 studio, 1 label; Beta: 1 genre
	if n := facetRows(t, s); n != rows {
		t.Fatalf("facet and GUID rows after a's sync = %d, want %d", n, rows)
	}
	// b's server lists the film under another key and poster path.
	mine := alpha
	mine.RatingKey, mine.Thumb = "910", "/thumb/9"
	syncAll(t, b, libB.ID, "sync-b1", mine, beta)
	if n := facetRows(t, s); n != rows {
		t.Errorf("facet and GUID rows after b's sync = %d, want still %d", n, rows)
	}
	ia, ib := itemsByTitle(t, a, libA.ID), itemsByTitle(t, b, libB.ID)
	if !reflect.DeepEqual(ia, ib) {
		t.Errorf("b's items = %+v\nwant a's, %+v", ib, ia)
	}
	if got := ib["Alpha"]; !slices.Equal(got.Cast, alpha.Cast) || !slices.Equal(got.Genres, alpha.Genres) || !slices.Equal(got.GUIDs, alpha.GUIDs) || got.Studio != "Harbor" {
		t.Errorf("b's Alpha = %+v, want the cast, genres, GUIDs and studio of %+v", got, alpha)
	}
	for _, f := range []ItemFilter{{Actor: "Gil"}, {Director: "Ada"}, {Genre: "Crime"}, {Label: "Kids"}, {Studio: "Harbor"}} {
		page, err := b.FilterItems(ctx, libB.ID, f, 0, 10)
		if err != nil || len(page.Items) != 1 || page.Items[0].Title != "Alpha" {
			t.Errorf("b's items for %+v = %+v, %v; want Alpha", f, page.Items, err)
		}
	}

	// a's Plex has a new genre for Beta. b still reads the old details.
	beta2 := beta
	beta2.Genres = []string{"Comedy", "Romance"}
	syncAll(t, a, libA.ID, "sync-a2", alpha, beta2, twin)
	if got := itemsByTitle(t, a, libA.ID)["Beta"].Genres; !slices.Equal(got, beta2.Genres) {
		t.Errorf("a's Beta genres = %q, want %q", got, beta2.Genres)
	}
	if got := itemsByTitle(t, b, libB.ID)["Beta"].Genres; !slices.Equal(got, beta.Genres) {
		t.Errorf("b's Beta genres = %q, want %q until b's own sync", got, beta.Genres)
	}
	if page, err := b.FilterItems(ctx, libB.ID, ItemFilter{Genre: "Romance"}, 0, 10); err != nil || len(page.Items) != 0 {
		t.Errorf("b's Romance items = %+v, %v; want none", page.Items, err)
	}
	// Once b's sync reads it too, the old details go, with their rows.
	syncAll(t, b, libB.ID, "sync-b2", mine, beta2)
	if n := facetRows(t, s); n != rows+1 {
		t.Errorf("facet and GUID rows = %d, want %d: the old Beta's deleted", n, rows+1)
	}
}

// Migration 0052 moves every user's facets and GUIDs under the details
// rows, once for items that share one, and back down to a copy for each.
func TestMigrationMovesFacetsToDetails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Studio: "Harbor",
		GUIDs: []string{"imdb://tt1"}, Directors: []string{"Ada"}, Genres: []string{"Drama", "Crime"}, Cast: []string{"Fay", "Gil"}}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta", Genres: []string{"Comedy"}}
	syncAll(t, a, libA.ID, "sync-a1", alpha, beta)
	syncAll(t, b, libB.ID, "sync-b1", alpha)
	// Beta is indexed and then changes, so search still reads the vector
	// of its earlier details, which no item links to any more.
	buildIndex(t, a, libA.ID, "fp", 1)
	beta2 := beta
	beta2.Genres = []string{"Comedy", "Romance"}
	syncAll(t, a, libA.ID, "sync-a2", alpha, beta2)
	wantA, wantB := itemsByTitle(t, a, libA.ID), itemsByTitle(t, b, libB.ID)
	rows := facetRows(t, s) - 1 // without the earlier Beta's genre

	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 51); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT (SELECT count(*) FROM library_item_facets) + (SELECT count(*) FROM library_item_guids)`).Scan(&n); err != nil || n != 7+2+7 {
		t.Fatalf("facet and GUID rows after migrating down = %d, %v; want a copy for each of the three items", n, err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if got := itemsByTitle(t, a, libA.ID); !reflect.DeepEqual(got, wantA) {
		t.Errorf("a's items after migrating = %+v\nwant %+v", got, wantA)
	}
	if got := itemsByTitle(t, b, libB.ID); !reflect.DeepEqual(got, wantB) {
		t.Errorf("b's items after migrating = %+v\nwant %+v", got, wantB)
	}
	if got := facetRows(t, s); got != rows {
		t.Errorf("facet and GUID rows after migrating = %d, want %d", got, rows)
	}
	// Beta's earlier details kept no facets, as no item had them. When Plex
	// has the film as it was again, it gets a details row with its genre.
	syncAll(t, a, libA.ID, "sync-a3", alpha, beta)
	if got := itemsByTitle(t, a, libA.ID)["Beta"].Genres; !slices.Equal(got, beta.Genres) {
		t.Errorf("Beta's genres after it changed back = %q, want %q", got, beta.Genres)
	}
}

// The clean-up deletes the unlinked details rows a batch at a time, and
// all of them, leaving the rows between them that are still linked.
func TestCleanUpDeletesUnlinkedDetailsInBatches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	// A small batch walks the same steps as the real one, with films a
	// test can sync quickly.
	s.unlinkedBatch = 20
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, err := tn.SaveLibrary(ctx, mustConnection(t, tn, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	n := 2*s.unlinkedBatch + 10
	items := make([]CatalogItem, n)
	for i := range items {
		items[i] = CatalogItem{RatingKey: strconv.Itoa(i), MediaType: "movie", Title: "Film " + strconv.Itoa(i)}
	}
	syncAll(t, tn, lib.ID, "sync-1", items...)
	before := detailsOf(t, s, lib.ID)
	// Every film changes but one in ten.
	for i := range items {
		if i%10 != 0 {
			items[i].Summary = "Changed."
		}
	}
	syncAll(t, tn, lib.ID, "sync-2", items...)
	after := detailsOf(t, s, lib.ID)
	if rows := detailsRows(t, s); rows != n || len(after) != n {
		t.Fatalf("%d details rows for %d items, want one each: the earlier rows deleted", rows, len(after))
	}
	for i, it := range items {
		if same := after[it.Title] == before[it.Title]; same != (i%10 == 0) {
			t.Fatalf("%s: details %d, were %d; want new details only for a changed film", it.Title, after[it.Title], before[it.Title])
		}
	}
}

// Every field of an item is a shared detail unless it is listed here as the
// user's own: a field added later has to be put on one side.
func TestSharedHashCoversEveryFieldButTheUsersOwn(t *testing.T) {
	t.Parallel()
	own := map[string]bool{"RatingKey": true, "Thumb": true, "Duration": true, "Seasons": true, "Episodes": true}
	base := CatalogItem{}
	typ := reflect.TypeOf(base)
	for i := range typ.NumField() {
		f := typ.Field(i)
		it := CatalogItem{}
		v := reflect.ValueOf(&it).Elem().Field(i)
		switch v.Kind() {
		case reflect.String:
			v.SetString("x")
		case reflect.Int, reflect.Int64:
			v.SetInt(7)
		case reflect.Slice:
			v.Set(reflect.ValueOf([]string{"x"}))
		default:
			t.Fatalf("field %s has kind %s; teach this test to change it", f.Name, v.Kind())
		}
		if it.detailsHash() == base.detailsHash() {
			t.Errorf("changing %s does not change the details hash", f.Name)
		}
		if changes := !bytes.Equal(it.sharedHash(), base.sharedHash()); changes == own[f.Name] {
			t.Errorf("changing %s changes the shared hash: %v, want %v", f.Name, changes, !own[f.Name])
		}
	}
}

// A show's season and episode counts are its user's own: a new episode
// rewrites the item but keeps it on the details it shares.
func TestAShowsCountsStayOnItsOwnRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	show := CatalogItem{RatingKey: "30", MediaType: "show", Title: "Harbor Patrol", Studio: "Fixture Network", Seasons: 2, Episodes: 20}
	syncAll(t, a, libA.ID, "sync-a1", show)
	before := detailsOf(t, s, libA.ID)["Harbor Patrol"]
	show.Episodes = 21
	syncAll(t, a, libA.ID, "sync-a2", show)
	syncAll(t, b, libB.ID, "sync-b1", CatalogItem{RatingKey: "30", MediaType: "show", Title: "Harbor Patrol", Studio: "Fixture Network", Seasons: 3, Episodes: 30})
	if after := detailsOf(t, s, libA.ID)["Harbor Patrol"]; after != before || detailsOf(t, s, libB.ID)["Harbor Patrol"] != before {
		t.Errorf("details rows %d, %d after new episodes; want both still on %d", after, detailsOf(t, s, libB.ID)["Harbor Patrol"], before)
	}
	items, err := a.LibraryItems(ctx, libA.ID)
	if err != nil || len(items) != 1 || items[0].Seasons != 2 || items[0].Episodes != 21 || items[0].MediaType != "show" {
		t.Errorf("LibraryItems = %+v, %v; want the show with 2 seasons, 21 episodes", items, err)
	}
}

// A film's hashes are the ones it had before shows came: a new field left
// out of a film's encoding rewrites no item and re-embeds nothing.
func TestAFilmsHashesStayAsTheyWere(t *testing.T) {
	t.Parallel()
	it := CatalogItem{RatingKey: "2000", MediaType: "movie", PlexGUID: "plex://movie/fake-2000", Title: "The Silent Harbor", Year: 1950,
		Studio: "Stubworks", GUIDs: []string{"imdb://tt9002000"}, Directors: []string{"Ada Fixture"}, Genres: []string{"Drama"}, Thumb: "/t", Duration: 88 * time.Minute}
	if got, want := it.detailsHash(), "7a3748b9e17662364ea78459aa3b641d89ab908381a9d489ff03018893bce8bb"; got != want {
		t.Errorf("details hash = %s; want %s", got, want)
	}
	if got, want := hex.EncodeToString(it.sharedHash()), "0c305c92795252649e514735e0d46feaeee0000b3ecf3ce9cae80d3b1a669f40"; got != want {
		t.Errorf("shared hash = %s; want %s", got, want)
	}
}

// The migration gives every item saved before it a details row of its own,
// and goes down and up again on a database two users filled.
func TestMigrationGivesEveryItemADetailsRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Genres: []string{"Drama"}}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	syncAll(t, a, libA.ID, "sync-a1", alpha, beta)
	syncAll(t, b, libB.ID, "sync-b1", alpha)

	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 49); err != nil {
		t.Fatal(err)
	}
	// The version before this one hashed an item's details differently.
	if _, err := s.db.ExecContext(ctx, `UPDATE library_items SET details_hash = 'item-details-v1 ' || id`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	da, db := detailsOf(t, s, libA.ID), detailsOf(t, s, libB.ID)
	ids := []int64{da["Alpha"], da["Beta"], db["Alpha"]}
	slices.Sort(ids)
	if len(da) != 2 || len(db) != 1 || len(slices.Compact(ids)) != 3 || detailsRows(t, s) != 3 {
		t.Fatalf("details after migrating: a = %v, b = %v, want a row for each item", da, db)
	}

	// The next sync of each user links the film they share to one row and
	// the migration's rows go.
	syncAll(t, a, libA.ID, "sync-a2", alpha, beta)
	syncAll(t, b, libB.ID, "sync-b2", alpha)
	if got, want := detailsOf(t, s, libB.ID)["Alpha"], detailsOf(t, s, libA.ID)["Alpha"]; got != want || got == db["Alpha"] {
		t.Errorf("b's Alpha links to %d, want a's row %d", got, want)
	}
	if n := detailsRows(t, s); n != 2 {
		t.Errorf("details rows = %d, want one for each film", n)
	}
}

// sharedTables hold rows that belong to no user.
var sharedTables = regexp.MustCompile(`\b(?:item_details|item_vectors|item_facets|item_guids)\b`)

// sharedRowWrites are the only queries that may touch a shared table
// without going through the user's own items.
var sharedRowWrites = map[string]string{
	"InsertItemDetails":         "adds rows for hashes of details the caller's own sync just read",
	"ListItemDetailsByHash":     "finds the rows of such hashes that are stored already, and returns only their IDs",
	"InsertItemFacets":          "writes the facets of rows the caller's own sync just added",
	"InsertItemGUIDs":           "writes the GUIDs of rows the caller's own sync just added",
	"DeleteUnlinkedItemDetails": "clean-up: deletes rows no item links to or is searched by",
	"DeleteUnusedItemVectors":   "clean-up: deletes vectors of models no index of a library with those details is for",
	"AdminUsageVectors":         "admin-only usage report: counts vectors per model and reads no vector or film",
}

// tenantItems matches a query that starts from library_items rows of one
// user.
var (
	fromItems = regexp.MustCompile(`\blibrary_items\b`)
	byUser    = regexp.MustCompile(`\buser_id = \?\d+`)
)

// A query reads shared rows only by joining from the user's own items,
// so a user reaches a shared row only for details their own
// sync read from Plex.
func TestSharedRowsAreReadOnlyThroughTheUsersItems(t *testing.T) {
	t.Parallel()
	queries := generatedQueries(t)
	seen := 0
	for name, sql := range queries {
		if !sharedTables.MatchString(sql) {
			continue
		}
		seen++
		if _, ok := sharedRowWrites[name]; ok {
			continue
		}
		if !fromItems.MatchString(sql) || !byUser.MatchString(sql) {
			t.Errorf("%s reads a shared table without joining from library_items rows filtered by user_id", name)
		}
	}
	if seen < len(sharedRowWrites) {
		t.Errorf("found %d queries on shared tables, want at least the %d listed", seen, len(sharedRowWrites))
	}
	for name := range sharedRowWrites {
		if _, ok := queries[name]; !ok {
			t.Errorf("sharedRowWrites lists %s, which is no query", name)
		}
	}
}
