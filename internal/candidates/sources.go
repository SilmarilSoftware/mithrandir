package candidates

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

// Evidence strength by source, highest first. A group's score is its
// strength times 100 plus its size.
const (
	strengthSeries   = 9
	strengthDirector = 7
	strengthStudio   = 7
	strengthLabel    = 6
)

// strength is the evidence strength of a group of the type.
func strength(typ proposals.Type) int {
	switch typ {
	case proposals.TypeSeries, proposals.TypeUniverse:
		return strengthSeries
	case proposals.TypeDirector:
		return strengthDirector
	case proposals.TypeStudio:
		return strengthStudio
	case proposals.TypeLabel:
		return strengthLabel
	}
	return 0
}

// facetShare sets the smallest director or studio group in a large library:
// one film in facetShare, and never under minFacetItems.
const (
	minFacetItems = 3
	facetShare    = 200
)

// bucket is a group before it is checked against the library and the other
// groups.
type bucket struct {
	key      string
	typ      proposals.Type
	strength int
	what     string // completes "All N ..."
	min      int    // fewest items that make a group
	items    []*Item
	seen     map[string]bool
}

func (b *bucket) add(it *Item) {
	if b.seen[it.ID] {
		return
	}
	b.seen[it.ID] = true
	b.items = append(b.items, it)
}

// group turns a bucket into a group, with its items by year, then title.
func (b *bucket) group() Group {
	slices.SortFunc(b.items, func(x, y *Item) int {
		return cmp.Or(cmp.Compare(x.Year, y.Year), cmp.Compare(x.Title, y.Title), cmp.Compare(x.ID, y.ID))
	})
	g := Group{Key: b.key, Type: b.typ, Score: b.strength*100 + len(b.items),
		Evidence: fmt.Sprintf("All %d %s", len(b.items), b.what)}
	for _, it := range b.items {
		g.Items = append(g.Items, it.ID)
	}
	return g
}

// buckets builds every source's buckets of a usable size, in key order: at
// least the source's minimum and at most MaxItems. A bucket over MaxItems is
// too broad to be one collection, such as a major studio, and is left out
// rather than cut into parts.
func buckets(lib Library) []*bucket {
	items := make([]*Item, len(lib.Items))
	for i := range lib.Items {
		items[i] = &lib.Items[i]
	}
	keyed := map[string]*bucket{}
	get := func(key string, typ proposals.Type, strength, minItems int, what string) *bucket {
		b, ok := keyed[key]
		if !ok {
			b = &bucket{key: key, typ: typ, strength: strength, what: what, min: minItems, seen: map[string]bool{}}
			keyed[key] = b
		}
		return b
	}
	facetMin := max(minFacetItems, len(items)/facetShare)
	studio := media.Of(lib.MediaType).Studio
	for _, it := range items {
		for _, d := range it.Directors {
			get("director:"+fold(d), proposals.TypeDirector, strengthDirector, facetMin, "were directed by "+d).add(it)
		}
		if it.Studio != "" {
			get("studio:"+fold(it.Studio), proposals.TypeStudio, strengthStudio, facetMin, "are from the "+studio+" "+it.Studio).add(it)
		}
		for _, l := range it.Labels {
			get("label:"+fold(l), proposals.TypeLabel, strengthLabel, MinItems, fmt.Sprintf("have the Plex label '%s'", l)).add(it)
		}
	}
	for root, members := range seriesRoots(items) {
		b := get("series:"+root, proposals.TypeSeries, strengthSeries, MinItems, fmt.Sprintf("share the title root '%s'", root))
		for _, it := range members {
			b.add(it)
		}
	}
	keys := make([]string, 0, len(keyed))
	for k, b := range keyed {
		if len(b.items) >= b.min && len(b.items) <= MaxItems {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	out := make([]*bucket, len(keys))
	for i, k := range keys {
		out[i] = keyed[k]
	}
	return out
}

// seriesRoots groups items by how their titles start. Titles that start
// with the same word are one series when that word is the whole root of one
// of them: "Batman" with "Batman Returns" and "Batman: Year One". Otherwise
// they are split by their second word, so "Iron Man 2" joins "Iron Man" and
// not "Iron Monkey". A shared word later in the title is not a series. A
// group whose titles are all the same, a film and its remakes, is left out.
func seriesRoots(items []*Item) map[string][]*Item {
	type entry struct {
		it   *Item
		lead []string
	}
	byFirst := map[string][]entry{}
	bare := map[string]bool{}
	for _, it := range items {
		lead := leadWords(it.Title)
		if len(lead) == 0 {
			continue
		}
		byFirst[lead[0]] = append(byFirst[lead[0]], entry{it, lead})
		if root, _ := titleRoot(it.Title); root == lead[0] {
			bare[lead[0]] = true
		}
	}
	out := map[string][]*Item{}
	for first, entries := range byFirst {
		for _, e := range entries {
			switch {
			case bare[first] && len(entries) <= MaxItems:
				out[first] = append(out[first], e.it)
			case len(e.lead) > 1:
				root := first + " " + e.lead[1]
				out[root] = append(out[root], e.it)
			}
		}
	}
	// A series under a longer name joins the one it is named for: the "Neon
	// Genesis Evangelion" films join "Evangelion: 1.0". The last word of
	// every title's root must be the whole root of another series. One
	// title does not join or gather: "The Lego Batman Movie" is not a
	// Batman film, and "Rebel Moon" is not a sequel to "Moon".
	for _, root := range slices.Sorted(maps.Keys(out)) {
		into := rootTail(out[root])
		if len(out[root]) < MinItems || into == root || !bare[into] || len(out[into]) < MinItems || len(out[into])+len(out[root]) > MaxItems {
			continue
		}
		out[into] = append(out[into], out[root]...)
		delete(out, root)
	}
	for root, members := range out {
		same := true
		for _, it := range members[1:] {
			same = same && fold(it.Title) == fold(members[0].Title)
		}
		if same {
			delete(out, root)
		}
	}
	return out
}

// rootTail is the last word of the items' title roots, or "" when they do
// not all end with the same word.
func rootTail(items []*Item) string {
	tail := ""
	for i, it := range items {
		root, _ := titleRoot(it.Title)
		w := strings.Fields(root)
		if len(w) == 0 || (i > 0 && w[len(w)-1] != tail) {
			return ""
		}
		tail = w[len(w)-1]
	}
	return tail
}

// fold is the key form of a facet value.
func fold(s string) string { return strings.Join(words(s), " ") }

// words lowercases s and splits it on anything but letters and digits.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

var (
	articles      = map[string]bool{"the": true, "a": true, "an": true}
	sequelWords   = map[string]bool{"part": true, "chapter": true, "episode": true, "vol": true, "volume": true}
	romanNumerals = map[string]bool{"ii": true, "iii": true, "iv": true, "v": true, "vi": true, "vii": true, "viii": true, "ix": true, "x": true}
	stopWords     = map[string]bool{"and": true, "of": true, "in": true, "on": true, "to": true, "for": true,
		"with": true, "at": true, "from": true, "by": true, "the": true, "movie": true, "film": true}
)

// titleRoot is a title without its subtitle (after ":" or " - "), leading
// article, trailing sequel number ("2", "III", "Part 2") and a closing "the
// Movie": "Inuyasha the Movie 2" is "inuyasha". sequel reports whether a
// subtitle or number was removed. A title that is only a number has no root.
func titleRoot(title string) (root string, sequel bool) {
	t := title
	if i := strings.Index(t, ":"); i > 0 {
		t, sequel = t[:i], true
	}
	if i := strings.Index(t, " - "); i > 0 {
		t, sequel = t[:i], true
	}
	w := words(t)
	if len(w) > 1 && articles[w[0]] {
		w = w[1:]
	}
	if n := len(w); n > 1 && (isNumber(w[n-1]) || romanNumerals[w[n-1]]) {
		w, sequel = w[:n-1], true
		if n := len(w); n > 1 && sequelWords[w[n-1]] {
			w = w[:n-1]
		}
	}
	if n := len(w); n > 1 && w[n-1] == "movie" {
		if w = w[:n-1]; n > 2 && articles[w[n-2]] {
			w = w[:n-2]
		}
	}
	if len(w) == 1 && isNumber(w[0]) {
		return "", false
	}
	return strings.Join(w, " "), sequel
}

// leadWords are the words a title's series is told by, in order: the title
// without its leading article, common words, and any number or sequel word
// after the first word.
func leadWords(title string) []string {
	w := words(title)
	if len(w) > 1 && articles[w[0]] {
		w = w[1:]
	}
	var out []string
	for _, word := range w {
		if stopWords[word] || (len(out) > 0 && (isNumber(word) || romanNumerals[word] || sequelWords[word])) {
			continue
		}
		out = append(out, word)
	}
	return out
}

// titleTokens are the distinct words of a title that can name what it
// belongs to: three letters or more, not a number or a common word.
func titleTokens(title string) []string {
	var out []string
	for _, w := range words(title) {
		if len([]rune(w)) < 3 || isNumber(w) || stopWords[w] || romanNumerals[w] || sequelWords[w] || slices.Contains(out, w) {
			continue
		}
		out = append(out, w)
	}
	return out
}

func isNumber(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}
