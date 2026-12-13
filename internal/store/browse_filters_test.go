package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// filterFixture saves films under syncID, without finishing the sync.
func filterFixture(t *testing.T, tn *Tenant, libraryID, syncID string, items []CatalogItem) {
	t.Helper()
	if _, err := tn.SaveLibraryItems(context.Background(), libraryID, syncID, items); err != nil {
		t.Fatal(err)
	}
}

// browseAll returns every title q matches, a page of three at a time, and
// checks each page's total.
func browseAll(t *testing.T, tn *Tenant, libraryID string, q ItemQuery) []string {
	t.Helper()
	var titles []string
	var total int64 = -1
	for off := 0; ; off += 3 {
		page, err := tn.BrowseItems(context.Background(), libraryID, q, off, 3)
		if err != nil {
			t.Fatal(err)
		}
		if total >= 0 && page.Total != total {
			t.Errorf("%+v: total moved from %d to %d between pages", q, total, page.Total)
		}
		total = page.Total
		if len(page.Items) == 0 {
			break
		}
		for _, it := range page.Items {
			titles = append(titles, fmt.Sprintf("%s/%d", it.Title, it.Year))
		}
	}
	if int64(len(titles)) != total {
		t.Errorf("%+v: pages hold %d items, total says %d", q, len(titles), total)
	}
	return titles
}

// The decades and genres browse offers, and the counts it reads for a
// single filter, are saved when a sync ends: a sync in progress leaves the
// last ones in place, and every saved count matches a count of the items.
func TestLibraryFiltersAreSavedWhenASyncEnds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, a, "conn-a")
	lib, err := a.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	first := []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha", Year: 1924, Genres: []string{"Comedy"}},
		{RatingKey: "b", MediaType: "movie", Title: "Beta", Year: 1927, Genres: []string{"Drama", "Comedy"}},
		{RatingKey: "c", MediaType: "movie", Title: "Gamma", Year: 1945, Genres: []string{"Crime"}},
		{RatingKey: "d", MediaType: "movie", Title: "Delta"},
	}
	filterFixture(t, a, lib.ID, "sync-1", first)
	// Before the first sync ends there is nothing saved: browse offers no
	// filters but still counts what it finds.
	if f, err := a.LibraryFilters(ctx, lib.ID); err != nil || len(f.Decades) != 0 || len(f.Genres) != 0 {
		t.Errorf("filters mid-sync = %+v, %v, want none yet", f, err)
	}
	if got := browseAll(t, a, lib.ID, ItemQuery{Genre: "comedy"}); !slices.Equal(got, []string{"Alpha/1924", "Beta/1927"}) {
		t.Errorf("comedies mid-sync = %v", got)
	}
	if _, err := a.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, []CatalogCollection{
		{RatingKey: "col-1", Title: "Keaton", ItemRatingKeys: []string{"a"}},
	}); err != nil {
		t.Fatal(err)
	}
	f, err := a.LibraryFilters(ctx, lib.ID)
	if err != nil || !slices.Equal(f.Decades, []int{1920, 1940}) || !slices.Equal(f.Genres, []string{"Comedy", "Crime", "Drama"}) {
		t.Errorf("filters after the sync = %+v, %v", f, err)
	}

	// The next sync drops Gamma, moves Beta to Crime and adds a 1960s film.
	filterFixture(t, a, lib.ID, "sync-2", []CatalogItem{
		first[0],
		{RatingKey: "b", MediaType: "movie", Title: "Beta", Year: 1927, Genres: []string{"Crime"}},
		first[3],
		{RatingKey: "e", MediaType: "movie", Title: "Epsilon", Year: 1961, Genres: []string{"Crime", "Western"}},
	})
	if got, err := a.LibraryFilters(ctx, lib.ID); err != nil || !slices.Equal(got.Genres, f.Genres) || !slices.Equal(got.Decades, f.Decades) {
		t.Errorf("filters during the next sync = %+v, %v, want the last sync's", got, err)
	}
	if _, err := a.FinishLibrarySync(ctx, lib.ID, "sync-2", time.Time{}, []CatalogCollection{
		{RatingKey: "col-1", Title: "Keaton", ItemRatingKeys: []string{"a", "e"}},
	}); err != nil {
		t.Fatal(err)
	}
	f, err = a.LibraryFilters(ctx, lib.ID)
	if err != nil || !slices.Equal(f.Decades, []int{1920, 1960}) || !slices.Equal(f.Genres, []string{"Crime", "Comedy", "Western"}) {
		t.Errorf("filters after the next sync = %+v, %v, want 1920, 1960 and Crime, Comedy, Western", f, err)
	}

	// Each single filter's saved total matches what browsing finds, and so
	// do the combinations it counts.
	for _, tt := range []struct {
		q    ItemQuery
		want []string
	}{
		{ItemQuery{}, []string{"Alpha/1924", "Beta/1927", "Delta/0", "Epsilon/1961"}},
		{ItemQuery{Decade: 1920}, []string{"Alpha/1924", "Beta/1927"}},
		{ItemQuery{Decade: 1940}, nil},
		{ItemQuery{Genre: "CRIME"}, []string{"Beta/1927", "Epsilon/1961"}},
		{ItemQuery{Genre: "Drama"}, nil},
		{ItemQuery{Collection: InCollection}, []string{"Alpha/1924", "Epsilon/1961"}},
		{ItemQuery{Collection: NotInCollection}, []string{"Beta/1927", "Delta/0"}},
		{ItemQuery{Genre: "crime", Collection: InCollection}, []string{"Epsilon/1961"}},
		{ItemQuery{Text: "ta", Decade: 1920}, []string{"Beta/1927"}},
	} {
		if got := browseAll(t, a, lib.ID, tt.q); !slices.Equal(got, tt.want) {
			t.Errorf("%+v = %v, want %v", tt.q, got, tt.want)
		}
	}
}

func TestBrowseGenreSpacing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	lib, _ := mustLibraryItems(t, a, "conn-a", "Film A")
	const genre = "Action & Adventure"
	filterFixture(t, a, lib.ID, "sync-2", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Film A", Genres: []string{"Action &Adventure"}},
		{RatingKey: "b", MediaType: "movie", Title: "Film B", Genres: []string{"action& Adventure"}},
		{RatingKey: "c", MediaType: "movie", Title: "Film C", Genres: []string{"Action&Adventure", genre}},
		{RatingKey: "d", MediaType: "movie", Title: "Film D", Genres: []string{"Act ion & Adventure"}},
	})
	if _, err := a.FinishLibrarySync(ctx, lib.ID, "sync-2", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	if f, err := a.LibraryFilters(ctx, lib.ID); err != nil || len(f.Genres) != 2 || !slices.Contains(f.Genres, genre) {
		t.Errorf("genre filters = %v, %v", f.Genres, err)
	}
	for _, q := range []ItemQuery{{Genre: genre}, {Genre: "action&adventure", Text: "film"}} {
		if got := browseAll(t, a, lib.ID, q); !slices.Equal(got, []string{"Film A/0", "Film B/0", "Film C/0"}) {
			t.Errorf("%+v matched %v", q, got)
		}
	}
}

// Paging through a library, its search or a filter visits every match once,
// in order, however many share a title.
func TestBrowsePagesHaveNoGapsOrRepeats(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, a, "conn-a")
	lib, err := a.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	var items []CatalogItem
	for i := range 20 {
		// Four films share each title; the search key "harbor" starts five
		// titles and is inside five more.
		title := []string{"Harbor", "The Harbor", "Night", "Arbor Day", "Zed"}[i%5]
		g := []string{"Drama"}
		if i%2 == 0 {
			g = append(g, "Western")
		}
		items = append(items, CatalogItem{RatingKey: fmt.Sprint("rk", i), MediaType: "movie", Title: title, Year: 1950 + i, Genres: g})
	}
	filterFixture(t, a, lib.ID, "sync-1", items)
	if _, err := a.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	for _, q := range []ItemQuery{{}, {Text: "harbor"}, {Genre: "Western"}, {Text: "arbor", Genre: "western"}} {
		got := browseAll(t, a, lib.ID, q)
		all, err := a.BrowseItems(ctx, lib.ID, q, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, it := range all.Items {
			want = append(want, fmt.Sprintf("%s/%d", it.Title, it.Year))
		}
		if !slices.Equal(got, want) || len(want) == 0 {
			t.Errorf("%+v paged = %v, want %v in one page", q, got, want)
		}
	}
	if got := browseAll(t, a, lib.ID, ItemQuery{Text: "harbor"}); len(got) != 8 || got[0][:6] != "Harbor" || got[4][:10] != "The Harbor" {
		t.Errorf("search = %v, want the four Harbors first, then The Harbor", got)
	}
}

// The migration counts the filters of libraries that have finished a sync,
// as a sync would, and leaves others to their first sync.
func TestMigrationCountsFiltersOfSyncedLibraries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, a, "conn-a")
	synced, err := a.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	filterFixture(t, a, synced.ID, "sync-1", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha", Year: 1924, Genres: []string{"Comedy"}},
		{RatingKey: "b", MediaType: "movie", Title: "Beta", Year: 1927, Genres: []string{"Drama", "Comedy"}},
		{RatingKey: "c", MediaType: "movie", Title: "Gamma", Year: 1945, Genres: []string{"Crime"}},
	})
	if _, err := a.FinishLibrarySync(ctx, synced.ID, "sync-1", time.Time{}, []CatalogCollection{
		{RatingKey: "col-1", Title: "Keaton", ItemRatingKeys: []string{"a"}},
	}); err != nil {
		t.Fatal(err)
	}
	unsynced, err := a.SaveLibrary(ctx, conn.ID, "2", "Shorts", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	filterFixture(t, a, unsynced.ID, "sync-2", []CatalogItem{{RatingKey: "z", MediaType: "movie", Title: "Zeta", Year: 1999, Genres: []string{"Short"}}})
	saved := func(libraryID string) []string {
		t.Helper()
		rows, err := s.db.QueryContext(ctx, `SELECT kind, value, items FROM library_filters WHERE library_id = ? ORDER BY kind, value`, libraryID)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var kind, value string
			var n int
			if err := rows.Scan(&kind, &value, &n); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s:%s=%d", kind, value, n))
		}
		return out
	}
	want := saved(synced.ID)
	if len(want) != 8 {
		t.Fatalf("filters a sync saved = %v, want all, two collection, two decade and three genre counts", want)
	}

	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 47); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if got := saved(synced.ID); !slices.Equal(got, want) {
		t.Errorf("filters the migration counted = %v, want what the sync saved, %v", got, want)
	}
	if got := saved(unsynced.ID); len(got) != 0 {
		t.Errorf("filters of a library mid-way through its first sync = %v, want none", got)
	}
}

func TestGenreKeysFoldOnlyASCII(t *testing.T) {
	t.Parallel()
	if got, want := genreKeys([]string{"Sci-Fi", "", "ÉPOQUE Drama"}), "\x1fsci-fi\x1fÉpoque drama\x1f"; got != want {
		t.Errorf("genreKeys = %q, want %q", got, want)
	}
	if got := genreKeys(nil); got != "" {
		t.Errorf("genreKeys(nil) = %q, want empty", got)
	}
	if got, want := genreKey("WESTERN"), "\x1fwestern\x1f"; got != want || genreKey("") != "" {
		t.Errorf("genreKey = %q, want %q and none for an empty genre", got, want)
	}
}

// The migration fills genre_keys from the genre rows of items saved before
// it, so a counted genre filter finds them.
func TestMigrationFillsGenreKeys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, a, "conn-a")
	lib, err := a.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	filterFixture(t, a, lib.ID, "sync-1", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha", Year: 1924, Genres: []string{"Comedy"}},
		{RatingKey: "b", MediaType: "movie", Title: "Beta", Year: 1927, Genres: []string{"Drama", "Comedy"}},
		{RatingKey: "c", MediaType: "movie", Title: "Gamma", Year: 1945},
	})
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 48); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT title, genre_keys FROM library_items ORDER BY title`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]string{}
	for rows.Next() {
		var title, keys string
		if err := rows.Scan(&title, &keys); err != nil {
			t.Fatal(err)
		}
		got[title] = keys
	}
	if got["Alpha"] != "\x1fcomedy\x1f" || (got["Beta"] != "\x1fdrama\x1fcomedy\x1f" && got["Beta"] != "\x1fcomedy\x1fdrama\x1f") || got["Gamma"] != "" {
		t.Errorf("genre_keys after migrating = %q", got)
	}
	// The sync has not finished, so the genre filter is counted.
	if titles := browseAll(t, a, lib.ID, ItemQuery{Genre: "COMEDY", Decade: 1920}); !slices.Equal(titles, []string{"Alpha/1924", "Beta/1927"}) {
		t.Errorf("comedies of the 1920s = %v", titles)
	}
}
