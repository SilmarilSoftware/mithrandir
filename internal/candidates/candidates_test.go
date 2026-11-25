package candidates

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

// fixtureLibrary loads a fakeplex fixture's first section, with rating keys
// as item IDs.
func fixtureLibrary(t *testing.T, name string) Library {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/" + name)
	if err != nil {
		t.Fatal(err)
	}
	sec := fx.Sections[0]
	var lib Library
	for _, m := range sec.Movies {
		it := Item{ID: m.RatingKey, Title: m.Title, Year: m.Year, Genres: m.Genres, Actors: m.Cast}
		if m.Director != "" {
			it.Directors = []string{m.Director}
		}
		lib.Items = append(lib.Items, it)
	}
	for _, c := range sec.Collections {
		lib.Collections = append(lib.Collections, Collection{ID: c.RatingKey, Title: c.Title, Items: c.Items})
	}
	return lib
}

func TestDiscoverSequels(t *testing.T) {
	// Groups that repeat a stronger one are gone: the Moon Lantern series
	// and Cora Mock (the collection), Ada Fixture, Ben Stub, Kai Cameo and
	// Action in the 1990s (Harbor Watch).
	got := Discover(fixtureLibrary(t, "sequels.json"))
	want := []Group{
		{Key: "collection:9101", Type: proposals.TypePlexCollection, Score: 1003, Items: []string{"3010", "3011", "3012"},
			Evidence: "All 3 are in the Plex collection 'Moon Lantern Saga'"},
		{Key: "series:harbor watch", Type: proposals.TypeSeries, Score: 904, Items: []string{"3000", "3001", "3002", "3003"},
			Evidence: "All 4 share the title root 'harbor watch'"},
		{Key: "series:crossing", Type: proposals.TypeSeries, Score: 802, Items: []string{"3030", "3031"},
			Evidence: "All 2 share the title root 'crossing'"},
		{Key: "director:dev sample", Type: proposals.TypeDirector, Score: 702, Items: []string{"3030", "3020"},
			Evidence: "All 2 were directed by Dev Sample"},
		{Key: "director:eli double", Type: proposals.TypeDirector, Score: 702, Items: []string{"3031", "3021"},
			Evidence: "All 2 were directed by Eli Double"},
		{Key: "actor:ivo support", Type: proposals.TypeActor, Score: 502, Items: []string{"3030", "3000"},
			Evidence: "All 2 feature Ivo Support"},
		{Key: "token:glimmerfall", Type: proposals.TypeUniverse, Score: 402, Items: []string{"3020", "3021"},
			Evidence: "All 2 have the word 'glimmerfall' in the title"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Discover:\n%s\nwant:\n%s", dump(got), dump(want))
	}
}

func dump(gs []Group) string {
	var b strings.Builder
	for _, g := range gs {
		fmt.Fprintf(&b, "  %s %s %d %v %q\n", g.Key, g.Type, g.Score, g.Items, g.Evidence)
	}
	return b.String()
}

func TestDiscoverLibraryFixture(t *testing.T) {
	lib := fixtureLibrary(t, "library.json")
	got := Discover(lib)
	if len(got) == 0 {
		t.Fatal("no groups")
	}

	// The same library in another order gives the same groups.
	shuffled := lib
	shuffled.Items = slices.Clone(lib.Items)
	slices.Reverse(shuffled.Items)
	if again := Discover(shuffled); !reflect.DeepEqual(got, again) {
		t.Fatalf("Discover depends on item order:\n%s\nvs\n%s", dump(got), dump(again))
	}

	keys := map[string]bool{}
	for i, g := range got {
		if n := len(g.Items); n < MinItems || n > MaxItems {
			t.Errorf("%s has %d items", g.Key, n)
		}
		if keys[g.Key] {
			t.Errorf("duplicate key %s", g.Key)
		}
		keys[g.Key] = true
		if i > 0 {
			p := got[i-1]
			if p.Score < g.Score || (p.Score == g.Score && p.Key >= g.Key) {
				t.Errorf("%s (%d) sorted before %s (%d)", p.Key, p.Score, g.Key, g.Score)
			}
		}
		for _, h := range got[:i] {
			if n := shared(g.Items, h.Items); float64(n) > 0.8*float64(min(len(g.Items), len(h.Items))) {
				t.Errorf("%s overlaps %s on %d items", g.Key, h.Key, n)
			}
		}
	}
	if got[0].Key != "collection:9001" || len(got[0].Items) != 5 {
		t.Errorf("first group = %s %v, want the Westerns collection", got[0].Key, got[0].Items)
	}
}

func shared(a, b []string) int {
	n := 0
	for _, id := range a {
		if slices.Contains(b, id) {
			n++
		}
	}
	return n
}

// items makes n items for one director, with years from years in turn.
func items(n int, years ...int) []Item {
	out := make([]Item, n)
	for i := range out {
		out[i] = Item{ID: fmt.Sprintf("i%03d", i), Title: fmt.Sprintf("Title %03d", i), Year: years[i%len(years)],
			Directors: []string{"Pat Prolific"}, Genres: []string{"Drama"}}
	}
	return out
}

func TestDiscoverSplitsLargeBuckets(t *testing.T) {
	tests := []struct {
		name   string
		items  []Item
		prefix string
		want   map[string]int // key -> size
	}{
		{"small bucket stays whole", items(30, 1980, 1991), "director:", map[string]int{"director:pat prolific": 30}},
		{"by decade, part under 2 dropped", items(33, 1980, 1981, 1990, 1991, 1980, 1981, 1990, 1991, 1980, 1981, 1990, 1991, 1980, 1981, 1990, 1991, 1980, 1981, 1990, 1991, 1980, 1981, 1990, 1991, 1980, 1981, 1990, 1991, 1980, 1981, 1990, 1991, 2005), "director:",
			map[string]int{"director:pat prolific/1980s": 16, "director:pat prolific/1990s": 16}},
		{"then by year", items(40, 1984, 1985), "director:", map[string]int{"director:pat prolific/1980s/1984": 20, "director:pat prolific/1980s/1985": 20}},
		{"then in equal parts", items(65, 1984), "director:", map[string]int{
			"director:pat prolific/1980s/1984/1": 21, "director:pat prolific/1980s/1984/2": 22, "director:pat prolific/1980s/1984/3": 22}},
		{"genre buckets are already one decade", items(40, 1984, 1985), "genre:", map[string]int{"genre:drama/1980s/1984": 20, "genre:drama/1980s/1985": 20}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := map[string]int{}
			for _, b := range buckets(Library{Items: tt.items}) {
				for _, g := range split(b) {
					if strings.HasPrefix(g.Key, tt.prefix) {
						got[g.Key] = len(g.Items)
					}
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDiscoverStudioAndLabelBuckets(t *testing.T) {
	lib := Library{Items: []Item{
		{ID: "a", Title: "One", Year: 1990, Studio: "Pinewood Fake", Labels: []string{"Favourites"}},
		{ID: "b", Title: "Two", Year: 2000, Studio: "Pinewood Fake", Labels: []string{"Favourites", "Rewatch"}},
		{ID: "c", Title: "Three", Year: 2010, Labels: []string{"Rewatch"}},
	}}
	var got []string
	for _, g := range Discover(lib) {
		got = append(got, fmt.Sprintf("%s %s %v", g.Key, g.Type, g.Items))
	}
	want := []string{
		"studio:pinewood fake studio [a b]",
		"label:rewatch label [b c]",
	}
	// label:favourites has the same items as the studio group and is dropped.
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	lib.Items = []Item{{ID: "a", Title: "One", Year: 1990}, {ID: "b", Title: "Two", Year: 2000}}
	if got := Discover(lib); len(got) != 0 {
		t.Fatalf("without studio or labels got %s", dump(got))
	}
}

func TestDiscoverOverlapAndExisting(t *testing.T) {
	five := []string{"1", "2", "3", "4", "5"}
	lib := func(existing ...Existing) Library {
		var its []Item
		for _, id := range five {
			its = append(its, Item{ID: id, Title: "T" + id, Directors: []string{"Dee"}})
		}
		// Actor X is in four of the five films: 4 of 4 shared with the
		// director group, so it is dropped. Actor Y shares 2 of 4.
		for _, i := range []int{0, 1, 2, 3} {
			its[i].Actors = []string{"X"}
		}
		its[3].Actors = append(its[3].Actors, "Y")
		its = append(its, Item{ID: "6", Title: "Other", Actors: []string{"Y"}}, Item{ID: "7", Title: "Else", Actors: []string{"Y"}})
		its[4].Actors = []string{"Y"}
		return Library{Items: its, Existing: existing}
	}
	keys := func(gs []Group) []string {
		var out []string
		for _, g := range gs {
			out = append(out, g.Key)
		}
		return out
	}
	tests := []struct {
		name string
		lib  Library
		want []string
	}{
		{"weaker overlapping group dropped", lib(), []string{"director:dee", "actor:y"}},
		{"existing of the same type skipped", lib(Existing{Type: proposals.TypeDirector, Items: five[:4]}), []string{"actor:y"}},
		{"existing under 80% kept", lib(Existing{Type: proposals.TypeDirector, Items: five[:3]}), []string{"director:dee", "actor:y"}},
		{"existing of another type kept", lib(Existing{Type: proposals.TypeSeries, Items: five}), []string{"director:dee", "actor:y"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := keys(Discover(tt.lib)); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTitleRoot(t *testing.T) {
	tests := []struct {
		title  string
		root   string
		sequel bool
	}{
		{"Alien", "alien", false},
		{"Alien 3", "alien", true},
		{"Alien: Resurrection", "alien", true},
		{"The Moon Lantern Part II", "moon lantern", true},
		{"Star Wars: Episode IV - A New Hope", "star wars", true},
		{"Harbor Watch - Director's Cut", "harbor watch", true},
		{"Chapter 2", "chapter", true},
		{"1917", "", false},
		{"2", "", false},
		{"The", "the", false},
		{"Rocky IV", "rocky", true},
		{"Amélie", "amélie", false},
	}
	for _, tt := range tests {
		root, sequel := titleRoot(tt.title)
		if root != tt.root || sequel != tt.sequel {
			t.Errorf("titleRoot(%q) = %q, %v; want %q, %v", tt.title, root, sequel, tt.root, tt.sequel)
		}
	}
}
