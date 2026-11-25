package candidates

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

// Evidence strength by source, highest first. A group's score is its
// strength times 100 plus its size.
const (
	strengthCollection = 10
	strengthSequel     = 9 // a title root where some title has a number or subtitle
	strengthTitleRoot  = 8
	strengthDirector   = 7
	strengthStudio     = 7
	strengthLabel      = 6
	strengthActor      = 5
	strengthToken      = 4
	strengthGenre      = 3
)

// leadActors is how many billed actors make actor groups (positions 0 to 2).
const leadActors = 3

// maxTokenItems is how many titles a word may appear in and still count as a
// rare shared title token.
const maxTokenItems = 10

type member struct {
	item *Item
	rank int // billing position for actor groups, otherwise 0
}

// bucket is a group before splitting.
type bucket struct {
	key      string
	typ      proposals.Type
	strength int
	what     string // completes "All N ..."
	byDecade bool   // split an oversized bucket by decade before year
	members  []member
	seen     map[string]bool
}

func (b *bucket) add(it *Item, rank int) {
	if b.seen[it.ID] {
		return
	}
	b.seen[it.ID] = true
	b.members = append(b.members, member{it, rank})
}

// buckets builds every source's buckets in a deterministic order.
func buckets(lib Library) []*bucket {
	items := make([]*Item, len(lib.Items))
	byID := make(map[string]*Item, len(lib.Items))
	for i := range lib.Items {
		items[i] = &lib.Items[i]
		byID[items[i].ID] = items[i]
	}
	var out []*bucket
	for _, c := range lib.Collections {
		b := &bucket{key: "collection:" + c.ID, typ: proposals.TypePlexCollection, strength: strengthCollection,
			what: fmt.Sprintf("are in the Plex collection '%s'", c.Title), byDecade: true, seen: map[string]bool{}}
		for _, id := range c.Items {
			if it, ok := byID[id]; ok {
				b.add(it, 0)
			}
		}
		out = append(out, b)
	}

	keyed := map[string]*bucket{}
	get := func(key string, typ proposals.Type, strength int, what string, byDecade bool) *bucket {
		b, ok := keyed[key]
		if !ok {
			b = &bucket{key: key, typ: typ, strength: strength, what: what, byDecade: byDecade, seen: map[string]bool{}}
			keyed[key] = b
		}
		return b
	}
	tokenItems := map[string]int{}
	for _, it := range items {
		for _, tok := range titleTokens(it.Title) {
			tokenItems[tok]++
		}
	}
	for _, it := range items {
		if root, sequel := titleRoot(it.Title); root != "" {
			b := get("series:"+root, proposals.TypeSeries, strengthTitleRoot, fmt.Sprintf("share the title root '%s'", root), true)
			if sequel {
				b.strength = strengthSequel
			}
			b.add(it, 0)
		}
		for _, d := range it.Directors {
			get("director:"+fold(d), proposals.TypeDirector, strengthDirector, "were directed by "+d, true).add(it, 0)
		}
		for i, a := range it.Actors[:min(leadActors, len(it.Actors))] {
			get("actor:"+fold(a), proposals.TypeActor, strengthActor, "feature "+a, true).add(it, i)
		}
		if it.Year > 0 {
			decade := decadeLabel(it.Year)
			for _, g := range it.Genres {
				get("genre:"+fold(g)+"/"+decade, proposals.TypeGenre, strengthGenre,
					fmt.Sprintf("are %s films from the %s", g, decade), false).add(it, 0)
			}
		}
		if it.Studio != "" {
			get("studio:"+fold(it.Studio), proposals.TypeStudio, strengthStudio, "are from the studio "+it.Studio, true).add(it, 0)
		}
		for _, l := range it.Labels {
			get("label:"+fold(l), proposals.TypeLabel, strengthLabel, fmt.Sprintf("have the Plex label '%s'", l), true).add(it, 0)
		}
		for _, tok := range titleTokens(it.Title) {
			if tokenItems[tok] <= maxTokenItems {
				get("token:"+tok, proposals.TypeUniverse, strengthToken, fmt.Sprintf("have the word '%s' in the title", tok), true).add(it, 0)
			}
		}
	}
	keys := make([]string, 0, len(keyed))
	for k := range keyed {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, keyed[k])
	}
	for _, b := range out {
		slices.SortStableFunc(b.members, func(x, y member) int {
			return cmp.Or(cmp.Compare(x.rank, y.rank), cmp.Compare(x.item.Year, y.item.Year),
				cmp.Compare(x.item.Title, y.item.Title), cmp.Compare(x.item.ID, y.item.ID))
		})
	}
	return out
}

// split turns a bucket into groups of MinItems to MaxItems: by decade (unless
// the bucket is already one decade), then by year, then into equal chunks.
func split(b *bucket) []Group {
	start := 0
	if !b.byDecade {
		start = 1
	}
	return b.parts(b.members, start, b.key, nil)
}

func (b *bucket) parts(ms []member, level int, key string, labels []string) []Group {
	if len(ms) < MinItems {
		return nil
	}
	if len(ms) <= MaxItems {
		g := Group{Key: key, Type: b.typ, Score: b.strength*100 + len(ms),
			Evidence: fmt.Sprintf("All %d %s", len(ms), b.what)}
		if len(labels) > 0 {
			g.Evidence += " (" + strings.Join(labels, ", ") + ")"
		}
		for _, m := range ms {
			g.Items = append(g.Items, m.item.ID)
		}
		return []Group{g}
	}
	var out []Group
	if level >= 2 {
		n := (len(ms) + MaxItems - 1) / MaxItems
		for i := range n {
			label := "part " + strconv.Itoa(i+1)
			out = append(out, b.parts(ms[i*len(ms)/n:(i+1)*len(ms)/n], level+1, key+"/"+strconv.Itoa(i+1), append(slices.Clip(labels), label))...)
		}
		return out
	}
	label := decadeLabel
	if level == 1 {
		label = yearLabel
	}
	sub := map[string][]member{}
	for _, m := range ms {
		l := label(m.item.Year)
		sub[l] = append(sub[l], m)
	}
	ls := make([]string, 0, len(sub))
	for l := range sub {
		ls = append(ls, l)
	}
	slices.Sort(ls)
	for _, l := range ls {
		out = append(out, b.parts(sub[l], level+1, key+"/"+l, append(slices.Clip(labels), l))...)
	}
	return out
}

func decadeLabel(year int) string {
	if year <= 0 {
		return "undated"
	}
	return strconv.Itoa(year/10*10) + "s"
}

func yearLabel(year int) string {
	if year <= 0 {
		return "undated"
	}
	return strconv.Itoa(year)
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
// article and trailing sequel number ("2", "III", "Part 2"). sequel reports
// whether a subtitle or number was removed. A title that is only a number
// has no root.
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
	if len(w) == 1 && isNumber(w[0]) {
		return "", false
	}
	return strings.Join(w, " "), sequel
}

// titleTokens are the distinct words of a title that can make a shared title
// token group: three letters or more, not a number or a common word.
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
