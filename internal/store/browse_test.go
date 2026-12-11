package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestLiveItemsKeepsOrderAndLeavesOutGoneItems(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, _ := mustLibraryItems(t, a, "conn-a", "Alpha", "Beta", "Gamma")
	items, err := a.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := map[string]string{}
	for _, it := range items {
		id[it.Title] = it.ID
	}
	// A second sync no longer sees Beta.
	if _, err := a.SaveLibraryItems(ctx, lib.ID, "sync-2", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha"}, {RatingKey: "c", MediaType: "movie", Title: "Gamma"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.FinishLibrarySync(ctx, lib.ID, "sync-2", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}

	got, err := a.LiveItems(ctx, lib.ID, []string{id["Gamma"], "unknown", id["Beta"], id["Alpha"], id["Gamma"]})
	if err != nil || len(got) != 2 || got[0].Title != "Gamma" || got[1].Title != "Alpha" {
		t.Errorf("LiveItems = %+v, %v, want Gamma then Alpha once each", got, err)
	}
	if got, err := a.LiveItems(ctx, lib.ID, nil); err != nil || got == nil || len(got) != 0 {
		t.Errorf("LiveItems of no IDs = %#v, %v, want an empty list", got, err)
	}
	if got, _ := b.LiveItems(ctx, lib.ID, []string{id["Alpha"]}); len(got) != 0 {
		t.Errorf("other user's LiveItems of a foreign library = %+v, want none", got)
	}
}

func TestBrowseItemsFiltersAndMarksProposals(t *testing.T) {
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
	if _, err := a.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha", Year: 1924, Directors: []string{"Keaton"}, Genres: []string{"Comedy"}},
		{RatingKey: "b", MediaType: "movie", Title: "Beta", Year: 1927, Directors: []string{"Lang", "Pabst"}, Genres: []string{"Drama", "Comedy"}},
		{RatingKey: "c", MediaType: "movie", Title: "Gamma", Year: 1945, Genres: []string{"Crime"}},
		{RatingKey: "d", MediaType: "movie", Title: "Delta"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, []CatalogCollection{
		{RatingKey: "col-1", Title: "Keaton", ItemRatingKeys: []string{"a"}},
	}); err != nil {
		t.Fatal(err)
	}
	id := map[string]string{}
	all, err := a.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range all {
		id[it.Title] = it.ID
	}
	run, err := a.CreateProposalRun(ctx, lib.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	staged, err := a.CreateProposal(ctx, NewProposal{RunID: run.ID, Type: "director", Title: "Lang", Target: "collection", ItemIDs: []string{id["Beta"]}})
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := a.CreateProposal(ctx, NewProposal{RunID: run.ID, Type: "genre", Title: "Crime", Target: "collection", ItemIDs: []string{id["Gamma"]}})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetProposalState(ctx, rejected.ID, "staged", "rejected"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		q    ItemQuery
		want []string
	}{
		{"everything by title", ItemQuery{}, []string{"Alpha", "Beta", "Delta", "Gamma"}},
		{"title", ItemQuery{Text: "ET"}, []string{"Beta"}},
		{"decade", ItemQuery{Decade: 1920}, []string{"Alpha", "Beta"}},
		{"genre ignoring case", ItemQuery{Genre: "comedy"}, []string{"Alpha", "Beta"}},
		{"in a collection", ItemQuery{Collection: InCollection}, []string{"Alpha"}},
		{"not in a collection", ItemQuery{Collection: NotInCollection}, []string{"Beta", "Delta", "Gamma"}},
		{"several at once", ItemQuery{Genre: "Comedy", Collection: NotInCollection}, []string{"Beta"}},
	}
	for _, tt := range tests {
		page, err := a.BrowseItems(ctx, lib.ID, tt.q, 0, 10)
		got := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			got = append(got, it.Title)
		}
		if err != nil || !slices.Equal(got, tt.want) || page.Total != int64(len(tt.want)) {
			t.Errorf("%s: BrowseItems = %v total %d, %v, want %v", tt.name, got, page.Total, err, tt.want)
		}
	}

	page, err := a.BrowseItems(ctx, lib.ID, ItemQuery{}, 1, 2)
	if err != nil || page.Total != 4 || len(page.Items) != 2 {
		t.Fatalf("BrowseItems page 2 = %+v, %v", page, err)
	}
	beta := page.Items[0]
	if beta.Title != "Beta" || !slices.Equal(beta.Directors, []string{"Lang", "Pabst"}) || !beta.InProposal {
		t.Errorf("Beta = %+v, want its directors and in a staged proposal", beta)
	}
	if delta := page.Items[1]; delta.InProposal || len(delta.Directors) != 0 {
		t.Errorf("Delta = %+v, want no directors and in no proposal", delta)
	}
	if page, _ := a.BrowseItems(ctx, lib.ID, ItemQuery{Text: "Gamma"}, 0, 10); len(page.Items) != 1 || page.Items[0].InProposal {
		t.Errorf("Gamma = %+v, want not in a proposal: its only one is rejected", page.Items)
	}

	f, err := a.LibraryFilters(ctx, lib.ID)
	if err != nil || !slices.Equal(f.Decades, []int{1920, 1940}) || !slices.Equal(f.Genres, []string{"Comedy", "Crime", "Drama"}) {
		t.Errorf("LibraryFilters = %+v, %v, want decades 1920, 1940 and genres by count", f, err)
	}

	d, err := a.Item(ctx, lib.ID, id["Beta"])
	if err != nil || len(d.Proposals) != 1 || d.Proposals[0].ID != staged.ID || d.Proposals[0].State != "staged" || d.Proposals[0].Title != "Lang" {
		t.Errorf("Item(Beta).Proposals = %+v, %v, want the staged one", d.Proposals, err)
	}
	if d, err := a.Item(ctx, lib.ID, id["Gamma"]); err != nil || len(d.Proposals) != 0 {
		t.Errorf("Item(Gamma).Proposals = %+v, %v, want none: rejected ones are left out", d.Proposals, err)
	}

	// Another user sees nothing of a foreign library.
	if page, err := b.BrowseItems(ctx, lib.ID, ItemQuery{}, 0, 10); err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("other user's BrowseItems = %+v, %v, want nothing", page, err)
	}
	if f, err := b.LibraryFilters(ctx, lib.ID); err != nil || len(f.Decades) != 0 || len(f.Genres) != 0 {
		t.Errorf("other user's LibraryFilters = %+v, %v, want nothing", f, err)
	}
}

func TestBrowseItemsMatchesTitlesForgivingly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, _ := mustLibraryItems(t, a, "conn-a", "Amélie", "Berserk: The Golden Age Arc I", "Pokémon: The First Movie", "Detective Pikachu", "Pokémon Detective Pikachu")

	tests := []struct {
		name, text string
		want       []string
	}{
		{"upper case accented", "AMÉLIE", []string{"Amélie"}},
		{"no accent", "amelie", []string{"Amélie"}},
		{"exact", "Amélie", []string{"Amélie"}},
		{"punctuation ignored", "berserk the golden", []string{"Berserk: The Golden Age Arc I"}},
		{"accent folded both ways", "POKEMON", []string{"Pokémon Detective Pikachu", "Pokémon: The First Movie"}},
		{"prefix first", "detective", []string{"Detective Pikachu", "Pokémon Detective Pikachu"}},
		{"query punctuation only matches all", "...", []string{"Amélie", "Berserk: The Golden Age Arc I", "Detective Pikachu", "Pokémon Detective Pikachu", "Pokémon: The First Movie"}},
	}
	for _, tt := range tests {
		page, err := a.BrowseItems(ctx, lib.ID, ItemQuery{Text: tt.text}, 0, 10)
		got := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			got = append(got, it.Title)
		}
		if err != nil || !slices.Equal(got, tt.want) || page.Total != int64(len(tt.want)) {
			t.Errorf("%s: BrowseItems(%q) = %v total %d, %v, want %v", tt.name, tt.text, got, page.Total, err, tt.want)
		}
	}

	// A synced title change is searchable under its new name.
	if _, err := a.SaveLibraryItems(ctx, lib.ID, "sync-2", []CatalogItem{{RatingKey: "a", MediaType: "movie", Title: "Le Fabuleux Destin d'Amélie Poulain"}}); err != nil {
		t.Fatal(err)
	}
	if page, err := a.BrowseItems(ctx, lib.ID, ItemQuery{Text: "destin d amelie"}, 0, 10); err != nil || len(page.Items) != 1 {
		t.Errorf("BrowseItems after a rename = %+v, %v, want the renamed film", page.Items, err)
	}

	// Another user still sees nothing of a foreign library.
	if page, err := b.BrowseItems(ctx, lib.ID, ItemQuery{Text: "amelie"}, 0, 10); err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("other user's BrowseItems = %+v, %v, want nothing", page, err)
	}
}

func TestMigrateFillsMissingSearchTitles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	lib, _ := mustLibraryItems(t, a, "conn-a", "Amélie", "Brazil")
	// Rows from before the column existed have no search title.
	if _, err := s.db.ExecContext(ctx, `UPDATE library_items SET search_title = NULL`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := a.BrowseItems(ctx, lib.ID, ItemQuery{Text: "AMELIE"}, 0, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].Title != "Amélie" {
		t.Errorf("BrowseItems after Migrate = %+v, %v, want Amélie", page.Items, err)
	}
}

func TestFilterItemsByRuntime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, a, "conn-a")
	lib, err := a.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Short", Year: 1990, Duration: 89*time.Minute + 29*time.Second},
		{RatingKey: "b", MediaType: "movie", Title: "Rounds up", Year: 1991, Duration: 89*time.Minute + 30*time.Second},
		{RatingKey: "c", MediaType: "movie", Title: "Long", Year: 1992, Duration: 2 * time.Hour},
		{RatingKey: "d", MediaType: "movie", Title: "Unknown", Year: 1993},
	}); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		f    ItemFilter
		want []string
	}{
		{"no bound", ItemFilter{}, []string{"Short", "Rounds up", "Long", "Unknown"}},
		{"max on the rounded minute", ItemFilter{MaxMinutes: 89}, []string{"Short"}},
		{"max inclusive", ItemFilter{MaxMinutes: 90}, []string{"Short", "Rounds up"}},
		{"min", ItemFilter{MinMinutes: 90}, []string{"Rounds up", "Long"}},
		{"range", ItemFilter{MinMinutes: 90, MaxMinutes: 119}, []string{"Rounds up"}},
	}
	for _, tt := range tests {
		page, err := a.FilterItems(ctx, lib.ID, tt.f, 0, 10)
		got := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			got = append(got, it.Title)
		}
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("%s: FilterItems = %v, %v, want %v", tt.name, got, err, tt.want)
		}
	}
	page, err := a.FilterItems(ctx, lib.ID, ItemFilter{MinMinutes: 120}, 0, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].Duration != 2*time.Hour {
		t.Errorf("FilterItems min 120 = %+v, %v, want Long with its runtime", page.Items, err)
	}
}
