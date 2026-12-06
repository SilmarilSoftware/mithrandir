package store

import (
	"bytes"
	"context"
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

// The clean-up deletes the unlinked details rows a batch at a time, and
// all of them, leaving the rows between them that are still linked.
func TestCleanUpDeletesUnlinkedDetailsInBatches(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, err := tn.SaveLibrary(ctx, mustConnection(t, tn, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	n := 2*unlinkedDetailsBatch + 10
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
	own := map[string]bool{"RatingKey": true, "Thumb": true, "Duration": true}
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

// The migration gives every item saved before it a details row of its own,
// and goes down and up again on a database two users filled.
func TestMigrationGivesEveryItemADetailsRow(t *testing.T) {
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

// sharedTables hold rows that belong to no user (ADR 0037).
var sharedTables = regexp.MustCompile(`\b(?:item_details|item_vectors)\b`)

// sharedRowWrites are the only queries that may touch a shared table
// without going through the user's own items.
var sharedRowWrites = map[string]string{
	"InsertItemDetails":         "adds rows for hashes of details the caller's own sync just read",
	"ListItemDetailsByHash":     "finds the rows of such hashes that are stored already, and returns only their IDs",
	"DeleteUnlinkedItemDetails": "clean-up: deletes rows no item links to or is searched by",
	"DeleteUnusedItemVectors":   "clean-up: deletes vectors of models no index of a library with those details is for",
}

// tenantItems matches a query that starts from library_items rows of one
// user.
var (
	fromItems = regexp.MustCompile(`\blibrary_items\b`)
	byUser    = regexp.MustCompile(`\buser_id = \?\d+`)
)

// A query reads shared rows only by joining from the user's own items
// (ADR 0037), so a user reaches a shared row only for details their own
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
			t.Errorf("%s reads a shared table without joining from library_items rows filtered by user_id (ADR 0037)", name)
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
