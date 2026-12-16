package candidates

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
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
		it := Item{ID: m.RatingKey, Title: m.Title, Year: m.Year, Genres: m.Genres, Actors: m.Cast, Studio: m.Studio, Labels: m.Labels}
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
	// The Moon Lantern films are already a Plex collection, so neither the
	// series nor their director is proposed. The two films called Crossing
	// are not a series, and Glimmerfall does not gather "Return to
	// Glimmerfall", whose title starts another way.
	got := Discover(fixtureLibrary(t, "sequels.json"))
	want := []Group{
		{Key: "series:harbor watch", Type: proposals.TypeSeries, Score: 904, Items: []string{"3000", "3001", "3002", "3003"},
			Evidence: "All 4 share the title root 'harbor watch'"},
		{Key: "series:glimmerfall", Type: proposals.TypeSeries, Score: 902, Items: []string{"3020", "3022"},
			Evidence: "All 2 share the title root 'glimmerfall'"},
		{Key: "director:dev sample", Type: proposals.TypeDirector, Score: 704, Items: []string{"3030", "3050", "3020", "3022"},
			Evidence: "All 4 were directed by Dev Sample"},
		{Key: "director:eli double", Type: proposals.TypeDirector, Score: 703, Items: []string{"3031", "3021", "3051"},
			Evidence: "All 3 were directed by Eli Double"},
		{Key: "studio:tidewater films", Type: proposals.TypeStudio, Score: 703, Items: []string{"3050", "3051", "3052"},
			Evidence: "All 3 are from the studio Tidewater Films"},
		{Key: "label:rewatch", Type: proposals.TypeLabel, Score: 602, Items: []string{"3040", "3041"},
			Evidence: "All 2 have the Plex label 'Rewatch'"},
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
		for _, c := range lib.Collections {
			if n := shared(g.Items, c.Items); float64(n) >= 0.8*float64(max(len(g.Items), len(c.Items))) {
				t.Errorf("%s repeats the Plex collection %s", g.Key, c.Title)
			}
		}
	}
}

// film makes an item whose ID is its title.
func film(title string, year int) Item { return Item{ID: title, Title: title, Year: year} }

func TestSeriesByTitle(t *testing.T) {
	tests := []struct {
		name   string
		titles []string
		want   map[string][]string // key -> titles
	}{
		{"numbers and subtitles", []string{"Alien", "Alien 3", "Alien: Resurrection", "Aliens"},
			map[string][]string{"series:alien": {"Alien", "Alien 3", "Alien: Resurrection"}}},
		{"a bare title gathers every title that starts with it", []string{"Batman", "Batman Returns", "Batman Begins", "The Lego Batman Movie"},
			map[string][]string{"series:batman": {"Batman", "Batman Returns", "Batman Begins"}}},
		{"without a bare title the second word splits", []string{"Iron Man", "Iron Man 2", "Iron Monkey", "Ice Age", "Ice Age: The Meltdown", "The Ice Road"},
			map[string][]string{"series:iron man": {"Iron Man", "Iron Man 2"}, "series:ice age": {"Ice Age", "Ice Age: The Meltdown"}}},
		{"common words and articles are skipped", []string{"The Lord of the Rings: The Two Towers", "Lord of the Rings", "Harry Potter and the Goblet of Fire", "Harry Potter and the Chamber of Secrets"},
			map[string][]string{"series:lord rings": {"The Lord of the Rings: The Two Towers", "Lord of the Rings"},
				"series:harry potter": {"Harry Potter and the Goblet of Fire", "Harry Potter and the Chamber of Secrets"}}},
		{"a shared word later in the title is not a series", []string{"Castle in the Sky", "Howl's Moving Castle", "The Wind Rises", "Gone with the Wind"}, map[string][]string{}},
		{"a film and its remake are not a series", []string{"Aladdin", "Aladdin"}, map[string][]string{}},
		{"a leading numeral is a word", []string{"X-Men", "X-Men: Apocalypse", "Men in Black", "Men in Black II"},
			map[string][]string{"series:x men": {"X-Men", "X-Men: Apocalypse"}, "series:men black": {"Men in Black", "Men in Black II"}}},
		{"'the Movie' and a number are not part of the root", []string{"Inuyasha the Movie: Affections", "Inuyasha the Movie 2: The Castle", "Inuyasha the Movie 3: Swords", "Scary Movie", "Scary Movie 2"},
			map[string][]string{"series:inuyasha": {"Inuyasha the Movie: Affections", "Inuyasha the Movie 2: The Castle", "Inuyasha the Movie 3: Swords"},
				"series:scary": {"Scary Movie", "Scary Movie 2"}}},
		{"a series under a longer name joins the bare one", []string{"Evangelion: 1.0 You Are (Not) Alone", "Evangelion: 2.0 You Can (Not) Advance", "Neon Genesis Evangelion: Death and Rebirth", "Neon Genesis Evangelion: The End of Evangelion"},
			map[string][]string{"series:evangelion": {"Evangelion: 1.0 You Are (Not) Alone", "Evangelion: 2.0 You Can (Not) Advance", "Neon Genesis Evangelion: Death and Rebirth", "Neon Genesis Evangelion: The End of Evangelion"}}},
		{"a longer name joins only a root that is a series by itself", []string{"Iron Man", "Iron Man 2", "Rain Man", "Rain Man 2", "Moon", "Rebel Moon", "Rebel Moon 2"},
			map[string][]string{"series:iron man": {"Iron Man", "Iron Man 2"}, "series:rain man": {"Rain Man", "Rain Man 2"}, "series:rebel moon": {"Rebel Moon", "Rebel Moon 2"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var lib Library
			for i, title := range tt.titles {
				lib.Items = append(lib.Items, Item{ID: fmt.Sprintf("%s#%d", title, i), Title: title, Year: 2000 + i})
			}
			got := map[string][]string{}
			for _, g := range Discover(lib) {
				for _, id := range g.Items {
					got[g.Key] = append(got[g.Key], strings.SplitN(id, "#", 2)[0])
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// by gives n films one director, studio or label. Their titles are distinct
// three-letter codes counted from from, so no two share a title root.
func by(n, from int, set func(*Item)) []Item {
	out := make([]Item, n)
	for i := range out {
		c := from + i
		out[i] = film(string([]rune{rune('a' + c/676), rune('a' + c/26%26), rune('a' + c%26)}), 1990+i)
		set(&out[i])
	}
	return out
}

func TestDiscoverFacetGroups(t *testing.T) {
	director := func(name string) func(*Item) { return func(it *Item) { it.Directors = []string{name} } }
	studio := func(name string) func(*Item) { return func(it *Item) { it.Studio = name } }
	label := func(name string) func(*Item) { return func(it *Item) { it.Labels = []string{name} } }
	filler := by(800, 100, func(*Item) {})
	franchise := []Item{film("Star Quest", 1990), film("Star Quest II", 1992), film("Star Quest: Home", 1994)}
	for i := range franchise {
		franchise[i].Directors = []string{"One Trick"}
	}
	shows := []Item{film("Star Quest", 1990), film("Star Quest II", 1992), film("Moon Base", 1994), film("Moon Base 2", 1996)}
	third := []Item{film("Sea Lab", 1998), film("Sea Lab 2", 2000)}
	for _, its := range [][]Item{shows, third} {
		for i := range its {
			its[i].Studio = "Two Shows"
		}
	}
	tests := []struct {
		name  string
		items []Item
		want  []string
	}{
		{"three films make a director group, two do not", slices.Concat(by(3, 0, director("Ann Three")), by(2, 3, director("Bo Two"))), []string{"director:ann three 3"}},
		{"studios follow the same rule", slices.Concat(by(3, 0, studio("Pinewood Fake")), by(2, 3, studio("Tiny"))), []string{"studio:pinewood fake 3"}},
		{"two films make a label group", by(2, 0, label("Rewatch")), []string{"label:rewatch 2"}},
		{"a large library asks for one film in 200", slices.Concat(by(3, 0, director("Ann Three")), by(4, 3, director("Cy Four")), filler), []string{"director:cy four 4"}},
		{"a bucket over 30 is too broad, not cut into parts", slices.Concat(by(31, 0, studio("Major")), by(30, 31, studio("Still Fits"))), []string{"studio:still fits 30"}},
		{"a director whose films are one franchise is only the series", franchise, []string{"series:star quest 3"}},
		{"a studio whose films are two series is only the series", shows, []string{"series:moon base 2", "series:star quest 2"}},
		{"a studio with films outside its two series stays", slices.Concat(shows, by(2, 0, studio("Two Shows"))), []string{"series:moon base 2", "series:star quest 2", "studio:two shows 6"}},
		{"a studio whose films are three series stays", slices.Concat(shows, third), []string{"series:moon base 2", "series:sea lab 2", "series:star quest 2", "studio:two shows 6"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, g := range Discover(Library{Items: tt.items}) {
				got = append(got, fmt.Sprintf("%s %d", g.Key, len(g.Items)))
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDropOverlaps(t *testing.T) {
	ids := func(from, to int) []string {
		var out []string
		for i := from; i < to; i++ {
			out = append(out, strconv.Itoa(i))
		}
		return out
	}
	series := Group{Key: "series", Type: proposals.TypeSeries, Items: ids(0, 2)}
	tests := []struct {
		name   string
		groups []Group // strongest first
		want   []string
	}{
		{"a director keeps their group when two of their films are a series",
			[]Group{series, {Key: "director", Type: proposals.TypeDirector, Items: ids(0, 10)}}, []string{"series", "director"}},
		{"a director whose films are nearly all one series is dropped",
			[]Group{{Key: "series", Type: proposals.TypeSeries, Items: ids(0, 6)}, {Key: "director", Type: proposals.TypeDirector, Items: ids(1, 6)}}, []string{"series"}},
		{"a director inside a studio is a different way to browse",
			[]Group{{Key: "studio", Type: proposals.TypeStudio, Items: ids(0, 13)}, {Key: "director", Type: proposals.TypeDirector, Items: ids(0, 9)}}, []string{"studio", "director"}},
		{"two groups of nearly the same items keep the stronger",
			[]Group{{Key: "studio", Type: proposals.TypeStudio, Items: ids(0, 6)}, {Key: "label", Type: proposals.TypeLabel, Items: ids(0, 5)}}, []string{"studio"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, g := range dropOverlaps(tt.groups) {
				got = append(got, g.Key)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDiscoverSkipsWhatTheLibraryHas(t *testing.T) {
	park := []Item{film("Dino Park", 1993), film("Dino Park II", 1997), film("Dino Park III", 2001)}
	world := []Item{film("Dino World", 2015), film("Dino World: Fallen", 2018), film("Dino World: Reborn", 2025)}
	maker := by(5, 0, func(it *Item) { it.Directors = []string{"Dee"} })
	ids := func(items ...Item) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.ID)
		}
		return out
	}
	tests := []struct {
		name string
		lib  Library
		want []string
	}{
		{"nothing existing", Library{Items: slices.Concat(park, world, maker)}, []string{"series:dino park", "series:dino world", "director:dee"}},
		{"a Plex collection with the same films", Library{Items: park,
			Collections: []Collection{{Title: "Prehistoric", Items: ids(park...)}}}, nil},
		{"a series inside a broader Plex collection", Library{Items: slices.Concat(park, world),
			Collections: []Collection{{Title: "Monster Movies", Items: ids(slices.Concat(park, world, maker)...)}}}, nil},
		{"a series half inside a collection named for it", Library{Items: slices.Concat(park, world),
			Collections: []Collection{{Title: "Dino Park", Items: ids(park[0], park[1], park[2], world[0], world[1])}}}, nil},
		{"a series half inside an unrelated collection", Library{Items: world,
			Collections: []Collection{{Title: "Favourites", Items: ids(world[0], world[1], maker[0], maker[1], maker[2])}}}, []string{"series:dino world"}},
		{"a director inside a broader Plex collection", Library{Items: maker,
			Collections: []Collection{{Title: "Favourites", Items: ids(slices.Concat(maker, park)...)}}}, []string{"director:dee"}},
		{"a proposal or output with the same films, whatever its type", Library{Items: maker,
			Existing: []Existing{{Items: ids(maker[:4]...)}}}, nil},
		{"a proposal with under 80% of the films", Library{Items: maker,
			Existing: []Existing{{Items: ids(maker[:3]...)}}}, []string{"director:dee"}},
		{"a proposal in review of the same type that lacks a film", Library{Items: maker,
			Existing: []Existing{{Type: proposals.TypeDirector, Open: true, Items: ids(maker[:4]...)}}}, []string{"director:dee"}},
		{"a proposal in review of the same type with every film", Library{Items: maker,
			Existing: []Existing{{Type: proposals.TypeDirector, Open: true, Items: ids(maker...)}}}, nil},
		{"a proposal in review of another type that lacks a film", Library{Items: maker,
			Existing: []Existing{{Type: proposals.TypeStudio, Open: true, Items: ids(maker[:4]...)}}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, g := range Discover(tt.lib) {
				got = append(got, g.Key)
			}
			if !reflect.DeepEqual(got, tt.want) {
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
		{"Inuyasha the Movie 2: The Castle Beyond the Looking Glass", "inuyasha", true},
		{"Gurren Lagann the Movie: Childhood's End", "gurren lagann", true},
		{"Scary Movie", "scary", false},
		{"The Lego Batman Movie", "lego batman", false},
		{"Movie 43", "movie", true},
	}
	for _, tt := range tests {
		root, sequel := titleRoot(tt.title)
		if root != tt.root || sequel != tt.sequel {
			t.Errorf("titleRoot(%q) = %q, %v; want %q, %v", tt.title, root, sequel, tt.root, tt.sequel)
		}
	}
}

func TestUnjudged(t *testing.T) {
	groups := []Group{
		{Key: "series:a", Items: []string{"1", "2"}},
		{Key: "director:b", Items: []string{"3", "4", "5"}},
		{Key: "studio:c", Items: []string{"6", "7"}},
		{Key: "label:d", Items: []string{"8", "9"}},
	}
	judged := map[string][]string{
		"series:a":   {"2", "1"},      // the same items: judged
		"director:b": {"3", "4"},      // gained 5 since: judge again
		"label:d":    {"8", "9", "0"}, // lost an item since: still judged
		"series:z":   {"1"},           // no longer a group
	}
	if got := Unjudged(groups, judged); !reflect.DeepEqual(got, []int{1, 2}) {
		t.Errorf("Unjudged = %v, want [1 2]", got)
	}
	if got := Unjudged(groups, nil); !reflect.DeepEqual(got, []int{0, 1, 2, 3}) {
		t.Errorf("Unjudged with nothing judged = %v, want every group", got)
	}
}

func TestDiscoverAdditions(t *testing.T) {
	rings := []Item{film("The Lord of the Rings: The Fellowship of the Ring", 2001), film("The Lord of the Rings: The Two Towers", 2002),
		film("The Lord of the Rings: The Return of the King", 2003), film("The Lord of the Rings: The War of the Rohirrim", 2024)}
	hobbit := []Item{film("The Hobbit: An Unexpected Journey", 2012), film("The Hobbit: The Desolation of Smaug", 2013),
		film("The Hobbit: The Battle of the Five Armies", 2014)}
	world := []Item{film("Dino World", 2015), film("Dino World: Fallen", 2018), film("Dino World: Reborn", 2025)}
	others := by(3, 0, func(*Item) {})
	world5 := append(slices.Clone(world), film("Dino World 4", 2027), film("Dino World 5", 2029))
	ids := func(items ...Item) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.ID)
		}
		return out
	}
	middleEarth := Collection{ID: "c1", Title: "Middle Earth", Items: ids(slices.Concat(rings[:3], hobbit)...)}
	tests := []struct {
		name string
		lib  Library
		want []Group
	}{
		{"a series mostly in a managed franchise collection whatever its name", Library{
			Items: slices.Concat(rings, hobbit), Collections: []Collection{withOutput(middleEarth, "o1")}},
			[]Group{{Key: "into:o1:series:lord rings", Type: proposals.TypeSeries, Score: 904, Items: ids(rings[3]),
				Into: "o1", IntoTitle: "Middle Earth",
				Evidence: "The collection 'Middle Earth' has 6 movies, among them The Lord of the Rings: The Fellowship of the Ring (2001); " +
					"The Lord of the Rings: The Two Towers (2002); The Lord of the Rings: The Return of the King (2003); " +
					"The Hobbit: An Unexpected Journey (2012); The Hobbit: The Desolation of Smaug (2013). " +
					"It holds 3 of the 4 movies that share the title root 'lord rings'; the other one is listed below"}}},
		{"the same collection not managed by Mithrandir", Library{
			Items: slices.Concat(rings, hobbit), Collections: []Collection{middleEarth}}, nil},
		{"a series two thirds inside a managed collection of mixed films", Library{
			Items: slices.Concat(world, others), Collections: []Collection{withOutput(Collection{ID: "c2", Title: "Favourites",
				Items: ids(world[0], world[1], others[0], others[1], others[2])}, "o2")}},
			[]Group{{Key: "series:dino world", Type: proposals.TypeSeries, Score: 903, Items: ids(world...),
				Evidence: "All 3 share the title root 'dino world'"}}},
		{"a series 80% inside a managed broad collection", Library{
			Items: slices.Concat(world5, others), Collections: []Collection{withOutput(Collection{ID: "c3", Title: "Monster Movies",
				Items: ids(slices.Concat(world5[:4], others)...)}, "o3")}},
			[]Group{{Key: "into:o3:series:dino world", Type: proposals.TypeSeries, Score: 905, Items: ids(world5[4]), Into: "o3", IntoTitle: "Monster Movies"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Discover(tt.lib)
			for i := range got {
				if i < len(tt.want) && tt.want[i].Evidence == "" {
					got[i].Evidence = ""
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Discover:\n%s\nwant:\n%s", dump(got), dump(tt.want))
			}
		})
	}
}

// In a show library the evidence speaks of shows and a studio is a
// network.
func TestDiscoverInAShowLibrary(t *testing.T) {
	show := func(title string, year, seasons int, network string) Item {
		it := film(title, year)
		it.Seasons, it.Studio = seasons, network
		return it
	}
	trek := []Item{show("Star Trek", 1966, 3, "NBC"), show("Star Trek: The Next Generation", 1987, 7, "Syndication"),
		show("Star Trek: Voyager", 1995, 7, "UPN")}
	hbo := []Item{show("The Wire", 2002, 5, "HBO"), show("The Sopranos", 1999, 6, "HBO"), show("Succession", 2018, 4, "HBO")}
	fleet := Collection{ID: "c1", Title: "Starfleet", Items: []string{trek[0].ID, trek[1].ID}, OutputID: "o1"}
	got := Discover(Library{MediaType: "show", Items: slices.Concat(trek, hbo), Collections: []Collection{fleet}})
	var evidence []string
	for _, g := range got {
		evidence = append(evidence, g.Evidence)
	}
	want := []string{
		"The collection 'Starfleet' has 2 shows, among them Star Trek (1966); Star Trek: The Next Generation (1987). " +
			"It holds 2 of the 3 shows that share the title root 'star trek'; the other one is listed below",
		"All 3 are from the network HBO",
	}
	if !slices.Equal(evidence, want) {
		t.Errorf("evidence:\n%s\nwant:\n%s", strings.Join(evidence, "\n"), strings.Join(want, "\n"))
	}
}

func withOutput(c Collection, outputID string) Collection {
	c.OutputID = outputID
	return c
}
