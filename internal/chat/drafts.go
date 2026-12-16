package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// SavedDraft is a draft the conversation saved, by its ID. Staged is true
// once it was sent to review, where it is edited from then on.
type SavedDraft struct {
	ID     string
	Draft  Draft
	Staged bool
}

// maxPromptDrafts is the most drafts the system prompt lists, newest first.
const maxPromptDrafts = 5

// Replaced returns the IDs of the drafts a later draft of the same
// conversation replaced (see revise_draft). A replacement that was deleted
// since replaces nothing, so the draft before it is current again.
func Replaced(saved []store.ChatDraft) map[string]bool {
	out := map[string]bool{}
	for _, s := range saved {
		var d struct {
			Replaces string `json:"replaces"`
		}
		if json.Unmarshal(s.Draft, &d) == nil && d.Replaces != "" {
			out[d.Replaces] = true
		}
	}
	return out
}

// CurrentDrafts returns a conversation's drafts that no later draft
// replaced, oldest first. A draft that does not decode is left out.
func CurrentDrafts(saved []store.ChatDraft) []SavedDraft {
	replaced := Replaced(saved)
	var out []SavedDraft
	for _, s := range saved {
		var d Draft
		if replaced[s.ID] || json.Unmarshal(s.Draft, &d) != nil {
			continue
		}
		out = append(out, SavedDraft{ID: s.ID, Draft: d, Staged: s.ProposalID != ""})
	}
	return out
}

// saved records a draft the turn saved: it replaces the one it revised.
func (s *Session) saved(id string, d Draft) {
	s.Drafts = slices.DeleteFunc(s.Drafts, func(o SavedDraft) bool { return o.ID == d.Replaces })
	s.Drafts = append(s.Drafts, SavedDraft{ID: id, Draft: d})
}

// name is how the model names a draft: its title, or for an addition the
// collection's title.
func (d Draft) name() string { return cmp.Or(d.Collection, d.Title) }

// openDraft finds the conversation's draft named name, ignoring case and
// outer spaces, preferring the newest. A draft of a new collection or
// playlist wins over an addition of the same name.
func (s *Session) openDraft(name string) (SavedDraft, bool) {
	name = strings.TrimSpace(name)
	var found []SavedDraft
	for _, o := range slices.Backward(s.Drafts) {
		if strings.EqualFold(strings.TrimSpace(o.Draft.Title), name) || strings.EqualFold(o.Draft.Collection, name) {
			found = append(found, o)
		}
	}
	if i := slices.IndexFunc(found, func(o SavedDraft) bool { return o.Draft.OutputID == "" }); i >= 0 {
		return found[i], true
	}
	if len(found) > 0 {
		return found[0], true
	}
	return SavedDraft{}, false
}

// checkNew refuses a new draft that would duplicate an open draft of the
// conversation, saved or made earlier in this round, which the model should
// revise instead.
func (s *Session) checkNew(d Draft) error {
	open := slices.Clone(s.Drafts)
	for _, p := range s.drafts {
		open = append(open, SavedDraft{Draft: p})
	}
	for _, o := range open {
		if o.Staged {
			continue
		}
		if d.OutputID != "" && o.Draft.OutputID == d.OutputID {
			return fmt.Errorf("this chat already has a draft adding %s to %s; call revise_draft with draft %q to change it", s.Kind.Many, d.Collection, d.Collection)
		}
		if d.OutputID == "" && o.Draft.OutputID == "" && strings.EqualFold(o.Draft.Title, d.Title) {
			return fmt.Errorf("this chat already has a draft titled %q; call revise_draft with draft %q to change it, or pick another title", o.Draft.Title, o.Draft.Title)
		}
	}
	return nil
}

// DraftsPrompt is the system prompt's part that lists the conversation's
// drafts, newest first, so the model can keep working on them: the open
// ones with their films (aliases handed out, within half the item budget),
// then the titles of those already sent to review. It is empty for a
// conversation without drafts.
func (s *Session) DraftsPrompt(ctx context.Context) (string, error) {
	var open, staged []string
	budget := s.ItemTokens / 2
	for _, o := range slices.Backward(s.Drafts) {
		if o.Staged {
			staged = append(staged, fmt.Sprintf("%q", o.Draft.name()))
			continue
		}
		if len(open) == maxPromptDrafts {
			continue
		}
		var shown []string
		for i, id := range o.Draft.Items {
			it, err := s.Catalog.Item(ctx, s.LibraryID, id)
			if errors.Is(err, store.ErrNotFound) {
				continue
			} else if err != nil {
				return "", err
			}
			film := fmt.Sprintf("%d %s", s.Aliases.Alias(id), candidates.TitleLine(it.Title, it.Year, 0))
			c := candidates.EstimateTokens(film + "; ")
			if c > budget {
				shown = append(shown, fmt.Sprintf("and %d more", len(o.Draft.Items)-i))
				break
			}
			budget -= c
			shown = append(shown, film)
		}
		what := fmt.Sprintf("a new %s", o.Draft.Target)
		if o.Draft.OutputID != "" {
			what = "adding to the existing collection of that title"
		}
		open = append(open, fmt.Sprintf("- %q, %s, %s: %s", o.Draft.name(), what, s.Kind.Count(len(o.Draft.Items)), strings.Join(shown, "; ")))
	}
	var parts []string
	if len(open) > 0 {
		parts = append(parts, "Drafts in this chat that the user has not sent to review; they do not exist in Plex yet. "+
			"When the user wants one changed, call revise_draft with its title instead of drafting it again or using another collection:\n"+
			strings.Join(open, "\n"))
	}
	if len(staged) > 0 {
		parts = append(parts, "Drafts already sent to review, which the user edits there: "+strings.Join(staged, ", ")+".")
	}
	return strings.Join(parts, "\n"), nil
}

// ReviseInput is the input of revise_draft.
type ReviseInput struct {
	Draft       string `json:"draft" jsonschema_description:"The title of the draft to change, as the drafts list shows it"`
	Add         []int  `json:"add,omitempty" jsonschema_description:"Aliases of items to add to the draft"`
	Remove      []int  `json:"remove,omitempty" jsonschema_description:"Aliases of items to take out of the draft"`
	Title       string `json:"title,omitempty" jsonschema_description:"A new title, only to rename a new collection or playlist"`
	Explanation string `json:"explanation,omitempty" jsonschema_description:"A new explanation, when the items changed what the draft is about"`
}

// ReviseDraft changes one of the conversation's drafts that is not in
// review yet. The new version replaces the old one, which can no longer be
// staged.
func ReviseDraft() Tool {
	return Define("revise_draft",
		"Change a draft in this chat that the user has not sent to review: add or remove items, rename it or rewrite its explanation. "+
			"The new version replaces the old one. Nothing changes in Plex until the user stages and approves it.",
		func(ctx context.Context, s *Session, in ReviseInput) (any, error) {
			d, err := s.Revise(ctx, in)
			if err != nil {
				return nil, err
			}
			s.drafts = append(s.drafts, d)
			return map[string]any{"revised": true, "title": d.Title, "items": len(d.Items)}, nil
		})
}

// Revise checks a revise_draft input and returns the draft's new version.
// Films of the old version that left the library are dropped. Its errors
// are written for the model.
func (s *Session) Revise(ctx context.Context, in ReviseInput) (Draft, error) {
	o, ok := s.openDraft(in.Draft)
	switch {
	case !ok:
		return Draft{}, fmt.Errorf("this chat has no draft titled %q; draft_proposal makes a new one", strings.TrimSpace(in.Draft))
	case o.Staged:
		return Draft{}, fmt.Errorf("%q is already in review, where the user edits it; draft_proposal makes a new draft", o.Draft.name())
	case len(in.Add) == 0 && len(in.Remove) == 0 && strings.TrimSpace(in.Title) == "" && strings.TrimSpace(in.Explanation) == "":
		return Draft{}, fmt.Errorf("give %s to add or remove, a new title or a new explanation", s.Kind.Many)
	case o.Draft.OutputID != "" && strings.TrimSpace(in.Title) != "":
		return Draft{}, errors.New("a draft that adds to an existing collection keeps the collection's title")
	case slices.ContainsFunc(s.drafts, func(p Draft) bool { return p.Replaces == o.ID }):
		return Draft{}, fmt.Errorf("%q was already changed in this step; make every change to a draft in one revise_draft call", o.Draft.name())
	}
	gone := map[string]bool{}
	for _, alias := range in.Remove {
		id, ok := s.Aliases.ID(alias)
		if !ok {
			return Draft{}, fmt.Errorf("no item has the alias %d", alias)
		}
		gone[id] = true
	}
	var items []int
	for _, id := range o.Draft.Items {
		if gone[id] {
			continue
		}
		if _, err := s.Catalog.Item(ctx, s.LibraryID, id); errors.Is(err, store.ErrNotFound) {
			continue
		} else if err != nil {
			return Draft{}, err
		}
		items = append(items, s.Aliases.Alias(id))
	}
	items = append(items, in.Add...)
	explanation := cmp.Or(strings.TrimSpace(in.Explanation), o.Draft.Explanation)
	var d Draft
	var err error
	if o.Draft.OutputID != "" {
		d, err = s.DraftAddition(ctx, AdditionInput{Collection: o.Draft.Collection, Items: items, Explanation: explanation})
	} else {
		d, err = s.Draft(ctx, DraftInput{Title: cmp.Or(strings.TrimSpace(in.Title), o.Draft.Title), Type: string(o.Draft.Type),
			Items: items, Explanation: explanation, Target: string(o.Draft.Target)})
	}
	if err != nil {
		return Draft{}, err
	}
	if o.Draft.OutputID == "" && !strings.EqualFold(d.Title, o.Draft.Title) {
		if err := s.checkNew(d); err != nil {
			return Draft{}, err
		}
	}
	d.Replaces = o.ID
	return d, nil
}
