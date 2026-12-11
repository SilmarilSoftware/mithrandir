package chat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

// Result sizes of suggest_candidates.
const (
	defaultSuggestLimit = 5
	maxSuggestLimit     = 10
)

// aliasWidth is the room an alias is given when a group's cost is estimated
// before its items get aliases.
const aliasWidth = "0000 | "

// SuggestInput is the input of suggest_candidates.
type SuggestInput struct {
	Type  string `json:"type,omitempty" jsonschema_description:"Only groups of this kind, such as series, director, studio or label"`
	Limit int    `json:"limit,omitempty" jsonschema_description:"Most groups to return, up to 10 (default 5)"`
}

// SuggestResult is the output of suggest_candidates: the groups that fit
// the budget, strongest first, out of Total found.
type SuggestResult struct {
	Total  int              `json:"total"`
	Groups []SuggestedGroup `json:"groups"`
}

// SuggestedGroup is one candidate group. Items is one line per item, alias
// first: "3 | Alien (1979)".
type SuggestedGroup struct {
	Type     string `json:"type"`
	Evidence string `json:"evidence"`
	Items    string `json:"items"`
}

// SuggestCandidates runs the shared candidate engine on the library.
func SuggestCandidates() Tool {
	return Define("suggest_candidates",
		"Find groups of items in the library that could become collections: film series, directors, studios and Plex labels "+
			"that the library does not already have as a collection or proposal. Each group says why its items belong together.",
		suggestCandidates)
}

// suggestCandidates returns the candidate engine's groups for the library,
// as auto-categorization finds them, optionally of one type. Groups are
// shown strongest first while they fit the item budget; only the items of
// groups shown get aliases.
func suggestCandidates(ctx context.Context, s *Session, in SuggestInput) (any, error) {
	typ := proposals.Type(strings.ToLower(strings.TrimSpace(in.Type)))
	switch {
	case typ != "" && !slices.Contains(proposals.Types, typ):
		return nil, fmt.Errorf("unknown type %q: use series, director, studio or label", in.Type)
	case in.Limit < 0:
		return nil, errors.New("limit cannot be negative")
	}
	limit := in.Limit
	if limit == 0 {
		limit = defaultSuggestLimit
	}
	limit = min(limit, maxSuggestLimit)

	lib, err := categorize.LibraryInput(ctx, s.Catalog, s.LibraryID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]candidates.Item, len(lib.Items))
	for _, it := range lib.Items {
		byID[it.ID] = it
	}
	// An addition to a collection is draft_addition's to suggest, not a
	// new collection.
	groups := slices.DeleteFunc(candidates.Discover(lib), func(g candidates.Group) bool { return g.Into != "" })
	if typ != "" {
		groups = slices.DeleteFunc(groups, func(g candidates.Group) bool { return g.Type != typ })
	}

	out := SuggestResult{Total: len(groups), Groups: []SuggestedGroup{}}
	used := 0
	for _, g := range groups[:min(limit, len(groups))] {
		var est strings.Builder
		est.WriteString(string(g.Type) + g.Evidence)
		for _, id := range g.Items {
			est.WriteString(aliasWidth + shortTitle(byID[id]) + "\n")
		}
		cost := candidates.EstimateTokens(est.String())
		if used+cost > s.ItemTokens {
			break
		}
		used += cost
		lines := make([]string, len(g.Items))
		for i, id := range g.Items {
			lines[i] = strconv.Itoa(s.Aliases.Alias(id)) + " | " + shortTitle(byID[id])
		}
		out.Groups = append(out.Groups, SuggestedGroup{Type: string(g.Type), Evidence: g.Evidence, Items: strings.Join(lines, "\n")})
	}
	if len(out.Groups) == 0 && len(groups) > 0 {
		return nil, errors.New("the item budget is too small for one group")
	}
	return out, nil
}

// shortTitle is an item's title and year: "Alien (1979)".
func shortTitle(it candidates.Item) string {
	if it.Year > 0 {
		return it.Title + " (" + strconv.Itoa(it.Year) + ")"
	}
	return it.Title
}
