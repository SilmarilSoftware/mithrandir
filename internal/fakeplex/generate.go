package fakeplex

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
)

// GenerateOptions sizes a generated library.
type GenerateOptions struct {
	// Movies is how many films the movie section holds.
	Movies int
	// Shows is how many series the show section holds; zero leaves the
	// section out. Each has 1 to 12 seasons of 6 to 24 episodes, about 60
	// episodes a show.
	Shows int
	// Seed makes the library; the same options always give the same one.
	Seed uint64
}

// Generate returns a fixture with one owned server whose movie section
// holds opts.Movies synthetic films, with the cast, crew, studios, labels,
// summaries, collections and playlists a large real library has, and,
// when opts.Shows is set, a show section of synthetic series. People,
// studios and genres repeat the way they do in a real library: a few
// directors and actors appear in many films, most in one or two. The load
// test serves it; it is too large for a JSON fixture file.
func Generate(opts GenerateOptions) Fixture {
	g := &generator{r: rand.New(rand.NewPCG(opts.Seed, opts.Seed^0x9e3779b97f4a7c15)), next: 1000} //nolint:gosec // G404: a seeded generator, so fake libraries repeat exactly
	fx := Fixture{
		User: User{ID: 1001, UUID: "fake-user-0001", Username: "demo-owner", Title: "Demo Owner", AuthToken: "fake-account-token"},
		Server: Server{
			Name: "Load Test Plex", MachineIdentifier: "fake-pms-load", Version: "1.41.0.0000-fake",
			AccessToken: "fake-server-token", Owned: true,
		},
	}
	directors := max(40, opts.Movies/5)
	actors := max(300, opts.Movies*3/2)
	movies := Section{Key: "1", Title: "Movies", Type: "movie", Location: "/media/movies"}
	movies.Movies = make([]Movie, 0, opts.Movies)
	for range opts.Movies {
		movies.Movies = append(movies.Movies, g.movie(directors, actors))
	}
	for i := range opts.Movies / 120 {
		size := 3 + g.r.IntN(23)
		c := Collection{RatingKey: g.key(), Title: g.title() + " Collection", AddedAt: 1_700_000_000 + int64(i), Smart: i%10 == 9}
		for range size {
			c.Items = append(c.Items, movies.Movies[g.r.IntN(len(movies.Movies))].RatingKey)
		}
		movies.Collections = append(movies.Collections, c)
	}
	fx.Sections = append(fx.Sections, movies)
	if opts.Movies > 0 {
		for i := range 10 {
			pl := Collection{RatingKey: g.key(), Title: fmt.Sprintf("Playlist %d", i+1)}
			for range 20 + g.r.IntN(280) {
				pl.Items = append(pl.Items, movies.Movies[g.r.IntN(len(movies.Movies))].RatingKey)
			}
			fx.User.Playlists = append(fx.User.Playlists, pl)
		}
	}
	if opts.Shows > 0 {
		shows := Section{Key: "2", Title: "TV Shows", Type: "show", Location: "/media/tv"}
		for range opts.Shows {
			shows.Shows = append(shows.Shows, g.show(max(30, opts.Shows), max(200, opts.Shows*4)))
		}
		fx.Sections = append(fx.Sections, shows)
	}
	return fx
}

type generator struct {
	r    *rand.Rand
	next int
}

func (g *generator) key() string {
	k := strconv.Itoa(g.next)
	g.next++
	return k
}

// skewed picks an index below n, most often near 0: a few values get most
// of the picks, as with people and studios in a real library.
func (g *generator) skewed(n int) int {
	return min(n-1, int(float64(n)*math.Pow(g.r.Float64(), 2.5)))
}

func (g *generator) pick(words []string) string { return words[g.r.IntN(len(words))] }

// person names the i-th person of a pool. Names repeat across pools, as
// they do in Plex, where a director may also act.
func person(i int) string {
	first := firstNames[i%len(firstNames)]
	last := lastNames[(i/len(firstNames))%len(lastNames)]
	if n := i / (len(firstNames) * len(lastNames)); n > 0 {
		return fmt.Sprintf("%s %c. %s", first, 'A'+rune((n-1)%26), last)
	}
	return first + " " + last
}

// title makes a title from common words and, in most, a made-up name, so
// that a large library has as many distinct title words as a real one:
// with common words alone, every word would be shared by thousands of
// films and the candidate engine would read them all as one series.
func (g *generator) title() string {
	switch g.r.IntN(6) {
	case 0:
		return "The " + g.pick(adjectives) + " " + g.pick(nouns)
	case 1:
		return g.pick(nouns) + " of " + g.name()
	case 2:
		return g.name() + " " + g.pick(nouns)
	case 3:
		return "The " + g.name() + " " + g.pick(nouns)
	case 4:
		return g.name()
	default:
		return g.pick(adjectives) + " " + g.name()
	}
}

// name is a made-up proper name of two or three syllables, from about
// 60,000.
func (g *generator) name() string {
	n := syllables[g.r.IntN(len(syllables))] + syllables[g.r.IntN(len(syllables))]
	if g.r.IntN(2) == 0 {
		n += syllables[g.r.IntN(len(syllables))]
	}
	return strings.ToUpper(n[:1]) + n[1:]
}

// text is words random words from the summary vocabulary, as sentences.
func (g *generator) text(words int) string {
	var b strings.Builder
	start := true
	for i := range words {
		w := g.pick(vocabulary)
		if start {
			w = strings.ToUpper(w[:1]) + w[1:]
			start = false
		}
		b.WriteString(w)
		if i == words-1 || g.r.IntN(12) == 0 {
			b.WriteString(". ")
			start = true
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.TrimSpace(b.String())
}

func (g *generator) genres() []string {
	n := 1 + g.skewed(3)
	out := make([]string, 0, n)
	for len(out) < n {
		v := genres[g.skewed(len(genres))]
		if !contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (g *generator) people(pool, offset, lo, hi int) []string {
	n := lo + g.r.IntN(hi-lo+1)
	out := make([]string, 0, n)
	for len(out) < n {
		v := person(offset + g.skewed(pool))
		if !contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (g *generator) movie(directors, actors int) Movie {
	rk := g.key()
	m := Movie{
		RatingKey: rk, GUID: "plex://movie/load-" + rk, Title: g.title(),
		Year:     2025 - int(105*math.Pow(g.r.Float64(), 1.8)),
		Director: person(g.skewed(directors)), Genres: g.genres(),
		GUIDs:   []string{fmt.Sprintf("imdb://tt%07d", 100000+g.next), "tmdb://" + strconv.Itoa(10000+g.next)},
		Cast:    g.people(actors, directors/2, 4, 15),
		Studio:  studios[g.skewed(len(studios))] + " " + studioKinds[g.r.IntN(len(studioKinds))],
		Summary: g.text(30 + g.r.IntN(50)),
		Thumb:   "/library/metadata/" + rk + "/thumb/1700000000",
		Minutes: 75 + g.r.IntN(105),
	}
	if g.r.IntN(12) == 0 {
		m.Labels = []string{labels[g.r.IntN(len(labels))]}
	}
	return m
}

func (g *generator) show(crew, actors int) Show {
	rk := g.key()
	sh := Show{
		RatingKey: rk, GUID: "plex://show/load-" + rk, Title: g.title(),
		Year:   2025 - int(60*math.Pow(g.r.Float64(), 1.5)),
		Genres: g.genres(), GUIDs: []string{"tvdb://" + strconv.Itoa(70000+g.next)},
		Cast:    g.people(actors, 0, 5, 12),
		Studio:  studios[g.skewed(len(studios))] + " Television",
		Summary: g.text(30 + g.r.IntN(40)),
		Thumb:   "/library/metadata/" + rk + "/thumb/1700000000",
	}
	seasons := 1 + int(11*math.Pow(g.r.Float64(), 2))
	for si := range seasons {
		se := Season{RatingKey: g.key(), Index: si + 1}
		for ei := range 6 + g.r.IntN(19) {
			erk := g.key()
			se.Episodes = append(se.Episodes, Episode{
				RatingKey: erk, GUID: "plex://episode/load-" + erk, Index: ei + 1, Title: g.title(),
				Year: min(2025, sh.Year+si), Summary: g.text(20 + g.r.IntN(40)),
				Directors: []string{person(g.skewed(crew))}, Writers: g.people(crew, crew/3, 1, 2),
				GUIDs:   []string{"tvdb://" + strconv.Itoa(900000+g.next), fmt.Sprintf("imdb://tt%07d", 5000000+g.next)},
				Minutes: 22 + g.r.IntN(39),
			})
		}
		sh.Seasons = append(sh.Seasons, se)
	}
	return sh
}

func contains(vs []string, v string) bool {
	for _, x := range vs {
		if x == v {
			return true
		}
	}
	return false
}

var (
	// genres are Plex's movie genres, most common first.
	genres = []string{
		"Drama", "Comedy", "Thriller", "Action", "Romance", "Horror", "Crime", "Adventure", "Science Fiction",
		"Mystery", "Fantasy", "Family", "Animation", "Documentary", "History", "War", "Music", "Western",
		"Biography", "Sport", "Musical", "Film-Noir", "Short", "Anime",
	}
	labels      = []string{"4K", "Favourite", "Kids", "Criterion", "Rewatch", "Holiday", "Award Winner", "Cult", "Remaster", "Imported", "Date Night", "Classic"}
	studioKinds = []string{"Pictures", "Films", "Studios", "Entertainment", "Productions"}
	studios     = []string{
		"Silver Lantern", "Northgate", "Red Harbor", "Blue Meridian", "Golden Mile", "Ironwood", "Crescent", "Old Mill",
		"Starling", "Westward", "Copperleaf", "Halcyon", "Brightwater", "Grey Owl", "Paper Moon", "Lighthouse",
		"Kingfisher", "Riverside", "Summit", "Evergreen", "Foxglove", "High Desert", "Marble Arch", "Driftwood",
		"Aurora", "Cobalt", "Juniper", "Lantern Row", "Moonrise", "Nightjar", "Orchard", "Pinecrest", "Quarry",
		"Redwood", "Saltmarsh", "Thistle", "Umber", "Vantage", "Willow", "Yellowstone", "Zephyr", "Amberline",
	}
	firstNames = []string{
		"Ada", "Ben", "Cara", "Dev", "Elena", "Felix", "Grace", "Hiro", "Ines", "Jonah", "Kira", "Liam", "Maya",
		"Noor", "Oscar", "Priya", "Quinn", "Rosa", "Sami", "Tess", "Uma", "Victor", "Wren", "Xavier", "Yara",
		"Zane", "Alma", "Bruno", "Clio", "Dario", "Edie", "Farah", "Gus", "Hana", "Ivo", "Jade", "Kofi", "Lena",
		"Milo", "Nell", "Omar", "Pia", "Reza", "Sora", "Theo", "Vera", "Wade", "Yusuf", "Zora", "Anouk",
	}
	lastNames = []string{
		"Abbott", "Barros", "Castell", "Dimitrov", "Ekwueme", "Fontaine", "Garcia", "Halloran", "Ishikawa",
		"Jansen", "Kowalski", "Lindqvist", "Moreau", "Nakamura", "Okafor", "Petrov", "Quintero", "Rossi",
		"Sandoval", "Tanaka", "Ulloa", "Varga", "Whitlock", "Xu", "Yilmaz", "Zielinski", "Ashby", "Brennan",
		"Calder", "Dunmore", "Ellery", "Faraday", "Greaves", "Hartigan", "Ingram", "Joyce", "Kerrigan",
		"Lockhart", "Marchetti", "Novak", "Oyelaran", "Pembroke", "Ravel", "Sinclair", "Thorne", "Vance",
		"Winslow", "Yates", "Zamora", "Achebe", "Bergstrom", "Cortez", "Delacroix", "Esposito", "Fairweather",
		"Gallagher", "Holm", "Iwata", "Jaramillo", "Kask",
	}
	adjectives = []string{
		"Silent", "Last", "Broken", "Golden", "Hidden", "Burning", "Distant", "Crimson", "Hollow", "Secret",
		"Endless", "Frozen", "Wild", "Little", "Dark", "Lost", "Midnight", "Electric", "Gentle", "Restless",
		"Final", "Savage", "Quiet", "Bright", "Shattered", "Velvet", "Forgotten", "Iron", "Paper", "Wandering",
	}
	nouns = []string{
		"River", "Kingdom", "Garden", "Mirror", "Harbor", "Storm", "Promise", "Shadow", "Empire", "Road",
		"Summer", "Winter", "Heart", "Machine", "Island", "Signal", "Crown", "Station", "Orchard", "Frontier",
		"Letter", "Lantern", "Horizon", "Witness", "Circus", "Engine", "Archive", "Canyon", "Choir", "Tide",
		"Comet", "Bridge", "Fortress", "Ballad", "Stranger", "Hunter", "Painter", "Sister", "Brother", "City",
	}
	syllables = []string{
		"ka", "ri", "mo", "el", "an", "tor", "vi", "sa", "lun", "dra", "bel", "quin", "os", "ma", "ter", "ul",
		"zen", "ha", "ro", "fi", "nor", "leth", "ca", "dor", "ny", "ves", "pa", "gal", "is", "thra", "mi", "ken",
		"ash", "bri", "cor", "del",
	}
	vocabulary = []string{
		"a", "the", "young", "old", "detective", "family", "town", "secret", "journey", "war", "love", "must",
		"find", "before", "after", "their", "his", "her", "life", "world", "city", "small", "dangerous",
		"discovers", "struggles", "against", "with", "into", "against", "past", "future", "friend", "enemy",
		"mother", "father", "daughter", "son", "soldier", "scientist", "teacher", "thief", "artist", "singer",
		"ship", "island", "storm", "night", "summer", "winter", "village", "kingdom", "mystery", "crime",
		"murder", "heist", "escape", "return", "revenge", "hope", "grief", "memory", "dream", "music",
		"stage", "race", "fight", "survive", "betrayal", "truth", "lies", "power", "money", "fame", "road",
		"desert", "forest", "ocean", "space", "planet", "robot", "machine", "ghost", "curse", "legend",
		"hunts", "flees", "joins", "leads", "loses", "wins", "builds", "breaks", "hides", "reveals",
		"unexpected", "reluctant", "brilliant", "lonely", "fearless", "haunted", "ambitious", "quiet",
		"together", "apart", "forever", "again", "alone", "home", "far", "away", "across", "beneath",
		"over", "years", "days", "one", "two", "last", "first", "only", "every", "nothing", "everything",
	}
)
