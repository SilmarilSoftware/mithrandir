package candidates

import (
	"cmp"
	"slices"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

// Kept is a group the model kept: the group's type, and the title and items
// the model gave it.
type Kept struct {
	Type  proposals.Type
	Title string
	Items []string
}

// Staged is a kept result to stage: its index in the input, and its items,
// which include those of results merged into it. When Into is set, the
// result is not a new proposal: Items are the ones to add to that proposal,
// which is still in review.
type Staged struct {
	Index int
	Items []string
	Into  string
}

// Consolidate picks the kept results to stage, so that a run proposes each
// collection once. Discover already keeps groups apart, but the model trims
// and names them, so two groups can come back as one collection, or as one
// the library has. From the strongest result down (source strength, then
// size, then input order):
//
//  1. A result whose title names the same thing as a stronger one (see
//     nameKey) is not staged. If the two have the same type, its items join
//     the stronger result.
//  2. A result that belongs to a proposal still in review (see
//     coverage.open) adds the items that proposal lacks to it, and is not
//     staged when it has none.
//  3. A result whose title names a Plex collection is dropped: applying it
//     would make a second collection with that name.
//  4. A result the library now covers, or that now sits within a stronger
//     result, is dropped, by the rules Discover uses.
//
// The results come back in input order. The same input always gives the
// same output.
func Consolidate(kept []Kept, lib Library) []Staged {
	order := make([]int, len(kept))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(strength(kept[b].Type), strength(kept[a].Type)), cmp.Compare(len(kept[b].Items), len(kept[a].Items)))
	})

	var merged []Staged // strongest first
	named := map[string]int{}
	for _, i := range order {
		name := nameKey(kept[i].Title)
		if m, ok := named[name]; ok && name != "" {
			if lead := &merged[m]; kept[lead.Index].Type == kept[i].Type {
				for _, id := range kept[i].Items {
					if !slices.Contains(lead.Items, id) {
						lead.Items = append(lead.Items, id)
					}
				}
			}
			continue
		}
		named[name] = len(merged)
		merged = append(merged, Staged{Index: i, Items: slices.Clone(kept[i].Items)})
	}

	cov := newCoverage(lib)
	collections := map[string]bool{}
	for _, c := range lib.Collections {
		collections[nameKey(c.Title)] = true
	}
	var out []Staged
	var stronger []Kept // what is staged or added to so far, with all its items
	added := map[string][]string{}
	for _, s := range merged {
		k := kept[s.Index]
		if slices.ContainsFunc(stronger, func(o Kept) bool { return within(s.Items, o.Type, o.Items) }) {
			continue
		}
		if e, ok := cov.open(k.Type, k.Title, s.Items); ok {
			have := append(slices.Clone(e.Items), added[e.ID]...)
			fresh := slices.DeleteFunc(slices.Clone(s.Items), func(id string) bool { return slices.Contains(have, id) })
			if len(fresh) > 0 {
				added[e.ID] = append(added[e.ID], fresh...)
				out = append(out, Staged{Index: s.Index, Items: fresh, Into: e.ID})
			}
			stronger = append(stronger, Kept{Type: k.Type, Items: append(have, fresh...)})
			continue
		}
		if name := nameKey(k.Title); (name != "" && collections[name]) || cov.covers(k.Type, s.Items) {
			continue
		}
		out = append(out, s)
		stronger = append(stronger, Kept{Type: k.Type, Items: s.Items})
	}
	slices.SortFunc(out, func(a, b Staged) int { return cmp.Compare(a.Index, b.Index) })
	return out
}

// filler are the words a collection title puts around what it names.
var filler = map[string]bool{"the": true, "a": true, "an": true, "of": true, "and": true, "by": true, "from": true,
	"directed": true, "complete": true, "collection": true, "collections": true, "film": true, "films": true,
	"movie": true, "movies": true, "series": true, "saga": true, "trilogy": true, "franchise": true, "universe": true}

// nameKey is what a collection title names: its words without filler, in
// sorted order, so "Hayao Miyazaki Films" and "Films of Hayao Miyazaki" are
// the same name. A title of only filler names nothing.
func nameKey(title string) string {
	w := slices.DeleteFunc(words(title), func(word string) bool { return filler[word] })
	slices.Sort(w)
	return strings.Join(slices.Compact(w), " ")
}
