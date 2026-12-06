package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

var t0 = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

// tenantLibrary is one user's library saved from the fixture.
type tenantLibrary struct {
	tn  *store.Tenant
	lib store.Library
}

// shared is the fixture every test reads. The tools only read the store, so
// one copy serves them all; building it is the slow part of these tests.
var shared struct {
	a, b   tenantLibrary
	movies []fakeplex.Movie
	// llm serves fake-embed and other-embed. Library a has a ready index
	// made with fake-embed; library b has none.
	llm *httptest.Server
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "chat-test")
	if err != nil {
		panic(err)
	}
	st, err := saveFixture(dir)
	if err != nil {
		panic(err)
	}
	shared.llm = httptest.NewServer(fakellm.New(fakellm.Script{Models: []string{"fake-embed", "other-embed"}}))
	if err := indexFixture(shared.a); err != nil {
		panic(err)
	}
	code := m.Run()
	shared.llm.Close()
	_ = st.Close()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// fixture returns the fixture library as two users saved it, and its movies,
// for working out what each filter should match.
func fixture(*testing.T) (a, b tenantLibrary, movies []fakeplex.Movie) {
	return shared.a, shared.b, shared.movies
}

// saveFixture saves the fixture library for two users in one store in dir.
func saveFixture(dir string) (*store.Store, error) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(dir, "m.db"), store.Options{Clock: func() time.Time { return t0 }})
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(ctx); err != nil {
		return st, err
	}
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/library.json")
	if err != nil {
		return st, err
	}
	sec := fx.Sections[0]
	var items []store.CatalogItem
	for _, m := range sec.Movies {
		it := store.CatalogItem{RatingKey: m.RatingKey, MediaType: "movie", PlexGUID: m.GUID, Title: m.Title, Year: m.Year,
			Studio: m.Studio, Summary: m.Summary, GUIDs: m.GUIDs, Genres: m.Genres, Cast: m.Cast, Labels: m.Labels,
			Duration: time.Duration(m.Minutes) * time.Minute}
		if m.Director != "" {
			it.Directors = []string{m.Director}
		}
		items = append(items, it)
	}
	var cols []store.CatalogCollection
	for _, c := range sec.Collections {
		cols = append(cols, store.CatalogCollection{RatingKey: c.RatingKey, Title: c.Title, ItemRatingKeys: c.Items})
	}
	save := func(plexUUID string) (tenantLibrary, error) {
		u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: plexUUID, Role: store.RoleAdmin})
		if err != nil {
			return tenantLibrary{}, err
		}
		tn, err := st.Tenant(ctx, u.ID)
		if err != nil {
			return tenantLibrary{}, err
		}
		conn, err := tn.SavePlexConnection(ctx, store.PlexConnection{
			ID: "conn-" + plexUUID, MachineIdentifier: "pms-" + plexUUID, Role: store.PlexRoleOwner, BaseURL: "https://pms.example",
			EndpointKind: store.EndpointLocal, ServerTokenSealed: []byte("sealed"), VerifiedAt: t0,
		})
		if err != nil {
			return tenantLibrary{}, err
		}
		lib, err := tn.SaveLibrary(ctx, conn.ID, sec.Key, sec.Title, "movie", true)
		if err != nil {
			return tenantLibrary{}, err
		}
		if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", items); err != nil {
			return tenantLibrary{}, err
		}
		if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, cols); err != nil {
			return tenantLibrary{}, err
		}
		return tenantLibrary{tn: tn, lib: lib}, nil
	}
	if shared.a, err = save("plex-a"); err != nil {
		return st, err
	}
	if shared.b, err = save("plex-b"); err != nil {
		return st, err
	}
	shared.movies = sec.Movies
	return st, nil
}

// call runs a tool with JSON input and decodes its result.
func call[Out any](t *testing.T, tool Tool, s *Session, input string) (Out, string) {
	t.Helper()
	raw := tool.Call(context.Background(), s, json.RawMessage(input))
	var e errorResult
	if err := json.Unmarshal(raw, &e); err == nil && e.Error != "" {
		var zero Out
		return zero, e.Error
	}
	var out Out
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s result %s: %v", tool.Name, raw, err)
	}
	return out, ""
}

// cardTitles returns the titles of the items on cards, looked up by alias.
func cardTitles(t *testing.T, s *Session, tl tenantLibrary, cards string) []string {
	t.Helper()
	var titles []string
	for line := range strings.Lines(cards) {
		alias, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(line, "|", 2)[0]))
		if err != nil {
			t.Fatalf("card %q has no alias", line)
		}
		id, ok := s.Aliases.ID(alias)
		if !ok {
			t.Fatalf("card %q: alias %d was not handed out", line, alias)
		}
		d, err := tl.tn.Item(context.Background(), tl.lib.ID, id)
		if err != nil {
			t.Fatalf("card %q: %v", line, err)
		}
		titles = append(titles, d.Title)
	}
	return titles
}

// matching returns the titles of the movies keep accepts, by year, then title.
func matching(movies []fakeplex.Movie, keep func(fakeplex.Movie) bool) []string {
	var ms []fakeplex.Movie
	for _, m := range movies {
		if keep(m) {
			ms = append(ms, m)
		}
	}
	slices.SortFunc(ms, func(x, y fakeplex.Movie) int {
		return cmp.Or(cmp.Compare(x.Year, y.Year), cmp.Compare(x.Title, y.Title))
	})
	titles := make([]string, len(ms))
	for i, m := range ms {
		titles[i] = m.Title
	}
	return titles
}

func TestFilterLibrary(t *testing.T) {
	a, _, movies := fixture(t)
	westerns := map[string]bool{"2004": true, "2012": true, "2020": true, "2028": true, "2036": true}
	tests := []struct {
		name     string
		input    string
		keep     func(fakeplex.Movie) bool
		offset   int
		limit    int
		wantNext bool
		wantErr  string
	}{
		{name: "director, first page", input: `{"director":"Ada Fixture"}`,
			keep: func(m fakeplex.Movie) bool { return m.Director == "Ada Fixture" }, limit: 20, wantNext: true},
		{name: "director, ignoring case, second page", input: `{"director":"ada fixture","offset":20}`,
			keep: func(m fakeplex.Movie) bool { return m.Director == "Ada Fixture" }, offset: 20, limit: 20},
		{name: "actor", input: `{"actor":"Fay Actor","limit":50}`,
			keep: func(m fakeplex.Movie) bool { return slices.Contains(m.Cast, "Fay Actor") }, limit: 50},
		{name: "genre and year range", input: `{"genre":"Drama","yearFrom":1960,"yearTo":1979}`,
			keep: func(m fakeplex.Movie) bool {
				return slices.Contains(m.Genres, "Drama") && m.Year >= 1960 && m.Year <= 1979
			}, limit: 20},
		{name: "one year", input: `{"year":1950}`, keep: func(m fakeplex.Movie) bool { return m.Year == 1950 }, limit: 20},
		{name: "collection", input: `{"collection":"westerns"}`, keep: func(m fakeplex.Movie) bool { return westerns[m.RatingKey] }, limit: 20},
		{name: "studio", input: `{"studio":" Stubworks "}`, keep: func(m fakeplex.Movie) bool { return m.Studio == "Stubworks" }, limit: 20},
		{name: "label", input: `{"label":"Favorites"}`, keep: func(m fakeplex.Movie) bool { return slices.Contains(m.Labels, "Favorites") }, limit: 20},
		{name: "director and label", input: `{"director":"Ada Fixture","label":"Restored"}`,
			keep: func(m fakeplex.Movie) bool {
				return m.Director == "Ada Fixture" && slices.Contains(m.Labels, "Restored")
			}, limit: 20},
		{name: "a limit over the cap is cut to 50", input: `{"limit":500}`, keep: func(fakeplex.Movie) bool { return true }, limit: 50, wantNext: true},
		{name: "no match", input: `{"director":"Nobody"}`, keep: func(fakeplex.Movie) bool { return false }, limit: 20},
		{name: "films under 90 minutes", input: `{"maxMinutes":90}`,
			keep: func(m fakeplex.Movie) bool { return m.Minutes > 0 && m.Minutes <= 90 }, limit: 20},
		{name: "runtime range and genre", input: `{"genre":"Drama","minMinutes":85,"maxMinutes":100}`,
			keep: func(m fakeplex.Movie) bool {
				return slices.Contains(m.Genres, "Drama") && m.Minutes >= 85 && m.Minutes <= 100
			}, limit: 20},
		{name: "long films", input: `{"minMinutes":100}`, keep: func(m fakeplex.Movie) bool { return m.Minutes >= 100 }, limit: 20},
		{name: "backwards runtime range", input: `{"minMinutes":100,"maxMinutes":90}`, wantErr: "over maxMinutes"},
		{name: "negative minutes", input: `{"maxMinutes":-90}`, wantErr: "negative"},
		{name: "backwards year range", input: `{"yearFrom":1990,"yearTo":1980}`, wantErr: "after yearTo"},
		{name: "negative year", input: `{"year":-1}`, wantErr: "negative"},
		{name: "negative offset", input: `{"offset":-5}`, wantErr: "negative"},
		{name: "wrong type", input: `{"year":"1950"}`, wantErr: "invalid input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A large window, so the item budget is not what cuts the page.
			s := NewSession(a.tn, a.lib.ID, 200_000, nil)
			got, errMsg := call[FilterResult](t, FilterLibrary(), s, tt.input)
			if tt.wantErr != "" {
				if !strings.Contains(errMsg, tt.wantErr) {
					t.Fatalf("error = %q, want %q", errMsg, tt.wantErr)
				}
				return
			}
			if errMsg != "" {
				t.Fatal(errMsg)
			}
			all := matching(movies, tt.keep)
			want := all[min(tt.offset, len(all)):min(len(all), tt.offset+tt.limit)]
			if got.Total != int64(len(all)) {
				t.Errorf("total = %d, want %d", got.Total, len(all))
			}
			if titles := cardTitles(t, s, a, got.Cards); !slices.Equal(titles, want) {
				t.Errorf("titles = %v, want %v", titles, want)
			}
			if wantNext := tt.offset + len(want); tt.wantNext != (got.NextOffset != 0) || (tt.wantNext && got.NextOffset != wantNext) {
				t.Errorf("nextOffset = %d, want %v at %d", got.NextOffset, tt.wantNext, wantNext)
			}
		})
	}
}

func TestFilterLibraryFitsTheItemBudget(t *testing.T) {
	a, _, _ := fixture(t)
	s := NewSession(a.tn, a.lib.ID, 0, nil)
	if s.ItemTokens <= 0 || s.ItemTokens > maxResultTokens {
		t.Fatalf("item budget on an unknown window = %d", s.ItemTokens)
	}
	s.ItemTokens = 60 // about three basic cards
	got, errMsg := call[FilterResult](t, FilterLibrary(), s, `{"director":"Ada Fixture"}`)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	shown := strings.Count(got.Cards, "\n") + 1
	if shown < 1 || shown >= 20 {
		t.Fatalf("cards shown = %d, want the few that fit:\n%s", shown, got.Cards)
	}
	if got.NextOffset != shown {
		t.Errorf("nextOffset = %d, want %d so the model can page on", got.NextOffset, shown)
	}
	if n := len(s.Aliases.IDs()); n != shown {
		t.Errorf("aliases handed out = %d, want one for each of the %d cards shown", n, shown)
	}

	// The next page carries on from the last alias shown, with no gap.
	next, errMsg := call[FilterResult](t, FilterLibrary(), s,
		fmt.Sprintf(`{"director":"Ada Fixture","offset":%d}`, got.NextOffset))
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if first, _, _ := strings.Cut(next.Cards, " | "); first != strconv.Itoa(shown+1) {
		t.Errorf("next page starts at alias %s, want %d:\n%s", first, shown+1, next.Cards)
	}

	s = NewSession(a.tn, a.lib.ID, 0, nil)
	s.ItemTokens = 1
	if _, errMsg := call[FilterResult](t, FilterLibrary(), s, `{"director":"Ada Fixture"}`); !strings.Contains(errMsg, "budget") {
		t.Errorf("error = %q, want the budget is too small", errMsg)
	}
	if n := len(s.Aliases.IDs()); n != 0 {
		t.Errorf("aliases handed out for a card that did not fit = %d, want 0", n)
	}
}

func TestInspectItems(t *testing.T) {
	a, _, _ := fixture(t)
	s := NewSession(a.tn, a.lib.ID, 8192, nil)
	list, errMsg := call[FilterResult](t, FilterLibrary(), s, `{"collection":"Westerns","limit":2}`)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if strings.Contains(list.Cards, "Westerns") {
		t.Errorf("filter cards carry collections:\n%s", list.Cards)
	}

	got, errMsg := call[InspectResult](t, InspectItems(), s, `{"items":[2,1,2]}`)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	lines := strings.Split(got.Cards, "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "2 | ") || !strings.HasPrefix(lines[1], "1 | ") {
		t.Fatalf("cards = %q, want items 2 and 1 once each", got.Cards)
	}
	for _, l := range lines {
		for _, want := range []string{"collections: Westerns", "directors: ", "cast: ", "genres: "} {
			if !strings.Contains(l, want) {
				t.Errorf("card %q lacks %q", l, want)
			}
		}
		if strings.Contains(l, "imdb://") || strings.Contains(l, a.lib.ID) {
			t.Errorf("card %q carries raw IDs", l)
		}
	}

	tests := []struct{ name, input, wantErr string }{
		{"unknown alias", `{"items":[1,99]}`, "no item has the alias 99"},
		{"no items", `{"items":[]}`, "at least one"},
		{"too many items", `{"items":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21]}`, "at most 20"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, errMsg := call[InspectResult](t, InspectItems(), s, tt.input); !strings.Contains(errMsg, tt.wantErr) {
				t.Errorf("error = %q, want %q", errMsg, tt.wantErr)
			}
		})
	}

	s.ItemTokens = 120 // one detailed card
	got, errMsg = call[InspectResult](t, InspectItems(), s, `{"items":[1,2]}`)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if strings.Count(got.Cards, "\n") != 0 || !slices.Equal(got.Omitted, []int{2}) {
		t.Errorf("cards = %q, omitted = %v, want item 1 and item 2 omitted", got.Cards, got.Omitted)
	}
}

func TestToolsNeverReachAnotherUsersLibrary(t *testing.T) {
	a, b, _ := fixture(t)
	ctx := context.Background()
	itemsOf := func(tl tenantLibrary) []string {
		items, err := tl.tn.LibraryItems(ctx, tl.lib.ID)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, len(items))
		for i, it := range items {
			ids[i] = it.ID
		}
		return ids
	}
	aItems := itemsOf(a)

	// B's tools on A's library see nothing.
	s := NewSession(b.tn, a.lib.ID, 8192, nil)
	got, errMsg := call[FilterResult](t, FilterLibrary(), s, `{}`)
	if errMsg != "" || got.Total != 0 || got.Cards != "" {
		t.Errorf("B filtering A's library = %+v, %q, want nothing", got, errMsg)
	}

	// Aliases that stand for A's items, as if restored from a tampered
	// conversation, are not B's to inspect, in B's library or in A's.
	for _, libID := range []string{b.lib.ID, a.lib.ID} {
		s := NewSession(b.tn, libID, 8192, NewAliases(aItems[0]))
		if _, errMsg := call[InspectResult](t, InspectItems(), s, `{"items":[1]}`); !strings.Contains(errMsg, "not in this library") {
			t.Errorf("B inspecting A's item in library %s: error = %q, want not in this library", libID, errMsg)
		}
	}

	// A's own item, asked for through B's library, is refused too: the
	// library scopes the lookup.
	s = NewSession(a.tn, b.lib.ID, 8192, NewAliases(aItems[0]))
	if _, errMsg := call[InspectResult](t, InspectItems(), s, `{"items":[1]}`); !strings.Contains(errMsg, "not in this library") {
		t.Errorf("A inspecting through B's library: error = %q", errMsg)
	}
}

func TestCallCapsAndCatchesErrors(t *testing.T) {
	a, _, _ := fixture(t)
	s := NewSession(a.tn, a.lib.ID, 8192, nil)

	big := `{"director":"` + strings.Repeat("x", DefaultArgBytes) + `"}`
	if _, errMsg := call[FilterResult](t, FilterLibrary(), s, big); !strings.Contains(errMsg, "over the limit") {
		t.Errorf("large input: error = %q", errMsg)
	}
	s.Limits.Result = 100
	if _, errMsg := call[FilterResult](t, FilterLibrary(), s, `{"director":"Ada Fixture"}`); !strings.Contains(errMsg, "over the limit") {
		t.Errorf("large result: error = %q", errMsg)
	}
	panics := Define("boom", "Panics", func(context.Context, *Session, struct{}) (any, error) { panic("kaboom") })
	if _, errMsg := call[struct{}](t, panics, s, `{}`); !strings.Contains(errMsg, "kaboom") {
		t.Errorf("panic: error = %q", errMsg)
	}
}

func TestRegistry(t *testing.T) {
	if _, err := NewRegistry(FilterLibrary(), FilterLibrary()); err == nil {
		t.Error("NewRegistry with a duplicate name succeeded")
	}
	r, err := NewRegistry(LibraryTools()...)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range r.Tools() {
		names = append(names, tool.Name)
	}
	if !slices.Equal(names, []string{"search_library", "similar_items", "filter_library", "inspect_items", "suggest_candidates"}) {
		t.Errorf("tools = %v", names)
	}
	if tool, ok := r.Lookup("inspect_items"); !ok || tool.Input() == nil {
		t.Errorf("Lookup(inspect_items) = %+v, %v, want the tool with its input type", tool, ok)
	}
	if _, ok := r.Lookup("no_such_tool"); ok {
		t.Error("Lookup(no_such_tool) found a tool this registry does not hold")
	}
}

// TestRegistryToolsRunInAChat checks the registry's tools through the ai
// interface: the model sees generated schemas and gets the tool's cards.
func TestRegistryToolsRunInAChat(t *testing.T) {
	a, _, _ := fixture(t)
	r, err := NewRegistry(LibraryTools()...)
	if err != nil {
		t.Fatal(err)
	}
	llm := fakellm.New(fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Expect: fakellm.Expect{Model: "fake-chat"}, Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{
			{Name: "filter_library", Arguments: json.RawMessage(`{"collection":"Westerns"}`)},
		}}},
		{Expect: fakellm.Expect{Model: "fake-chat"}, Reply: fakellm.Reply{Text: "You have five westerns."}},
	}})
	srv := httptest.NewServer(llm)
	t.Cleanup(srv.Close)
	p, err := ai.NewOpenAICompatible(context.Background(), ai.OpenAICompatibleConfig{Name: "fake", BaseURL: srv.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(a.tn, a.lib.ID, 8192, nil)
	resp, err := p.Model("fake-chat", ai.Capabilities{Tools: true, ContextTokens: 8192}).Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "How many westerns do I have?"}},
		Tools:    r.AITools(s),
	})
	if err != nil {
		t.Fatal(err)
	}
	var result FilterResult
	for _, m := range resp.Messages {
		for _, tr := range m.ToolResults {
			if err := json.Unmarshal(tr.Output, &result); err != nil {
				t.Fatalf("tool result %s: %v", tr.Output, err)
			}
		}
	}
	if result.Total != 5 || len(s.Aliases.IDs()) != 5 {
		t.Errorf("tool result = %+v with %d aliases, want the 5 westerns", result, len(s.Aliases.IDs()))
	}
}

func TestRuntimeOnCards(t *testing.T) {
	a, _, _ := fixture(t)
	s := NewSession(a.tn, a.lib.ID, 200_000, nil)
	got, errMsg := call[FilterResult](t, FilterLibrary(), s, `{"maxMinutes":88}`)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if got.Total != 2 || !strings.Contains(got.Cards, "| The Silent Harbor (1950, 88 min) |") || got.Note != "" {
		t.Errorf("filter maxMinutes 88 = %+v, want The Silent Harbor with its runtime and one more", got)
	}
	var alias string
	for line := range strings.Lines(got.Cards) {
		if strings.Contains(line, "The Silent Harbor") {
			alias = strings.SplitN(line, " | ", 2)[0]
		}
	}
	detail, errMsg := call[InspectResult](t, InspectItems(), s, `{"items":[`+alias+`]}`)
	if errMsg != "" || !strings.Contains(detail.Cards, " | The Silent Harbor (1950, 88 min) | ") {
		t.Errorf("inspect = %q, %q, want the runtime after the year", detail.Cards, errMsg)
	}

	none, errMsg := call[FilterResult](t, FilterLibrary(), s, `{"maxMinutes":10}`)
	if errMsg != "" || none.Total != 0 || none.Note != noRuntimeNote {
		t.Errorf("filter maxMinutes 10 = %+v, %q, want no items and the runtime note", none, errMsg)
	}
	if plain, _ := call[FilterResult](t, FilterLibrary(), s, `{"director":"Nobody"}`); plain.Note != "" {
		t.Errorf("a filter with no runtime bound has the note %q", plain.Note)
	}
}
