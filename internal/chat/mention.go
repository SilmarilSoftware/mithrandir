package chat

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// A mention is how the chat composer names one of the library's managed
// collections or playlists inside a user's message: @[Title](output:ID).
// The title is what the user saw when they picked it; the ID decides what
// it means, so a renamed or duplicated title still resolves.
var mentionPattern = regexp.MustCompile(`@\[([^\[\]\n]{1,200})\]\(output:([A-Za-z0-9_-]{1,64})\)`)

// PlainMentions writes each mention as @Title, for text people read, such
// as a conversation's title.
func PlainMentions(text string) string { return mentionPattern.ReplaceAllString(text, "@$1") }

// RenderMentions rewrites a user message's mentions for the model. A
// mention of a live managed output of the session's library that the user
// may see (a collection only for the server owner) becomes @Title, with
// its current title, and the message ends with one note per output it
// mentions: its kind, film count and a few films, and for a collection how
// to add to it with draft_addition, by ID when another collection shares
// its title. Any other mention becomes plain @Title.
func (s *Session) RenderMentions(ctx context.Context, text string) (string, error) {
	if !mentionPattern.MatchString(text) {
		return text, nil
	}
	outs, err := s.mentionOutputs(ctx)
	if err != nil {
		return "", err
	}
	var notes []string
	var noted []string
	var failed error
	out := mentionPattern.ReplaceAllStringFunc(text, func(m string) string {
		sub := mentionPattern.FindStringSubmatch(m)
		i := slices.IndexFunc(outs, func(o store.ManagedOutput) bool { return o.ID == sub[2] })
		if i < 0 {
			return "@" + sub[1]
		}
		o := outs[i]
		if !slices.Contains(noted, o.ID) {
			note, err := s.mentionNote(ctx, o, outs)
			if err != nil {
				failed = err
			}
			notes, noted = append(notes, note), append(noted, o.ID)
		}
		return "@" + o.Title
	})
	if failed != nil {
		return "", failed
	}
	if len(notes) == 0 {
		return out, nil
	}
	return out + "\n\n" + strings.Join(notes, "\n"), nil
}

// mentionOutputs returns the library's live managed outputs the user may
// mention, loaded once per session.
func (s *Session) mentionOutputs(ctx context.Context) ([]store.ManagedOutput, error) {
	if s.mentionable != nil {
		return s.mentionable, nil
	}
	outs, err := s.Catalog.LibraryManagedOutputs(ctx, s.LibraryID)
	if err != nil {
		return nil, err
	}
	s.mentionable = slices.DeleteFunc(outs, func(o store.ManagedOutput) bool {
		return o.Kind == string(proposals.TargetCollection) && !s.Owner
	})
	return s.mentionable, nil
}

// mentionNote tells the model what a mention names:
//
//	(@Kung Fu is the user's collection "Kung Fu" in this library, with 12 films, e.g. Enter the Dragon (1973), ... To add films to it, call draft_addition with collection "Kung Fu".)
func (s *Session) mentionNote(ctx context.Context, o store.ManagedOutput, outs []store.ManagedOutput) (string, error) {
	items, err := s.Catalog.ManagedOutputItems(ctx, o.ID)
	if err != nil {
		return "", err
	}
	note := fmt.Sprintf("(@%s is the user's %s %q in this library, with %s", o.Title, o.Kind, o.Title, s.Kind.Count(len(items)))
	if len(items) > 0 {
		sample := make([]string, 0, sampleFilms)
		for _, it := range items[:min(sampleFilms, len(items))] {
			sample = append(sample, candidates.TitleLine(it.Title, it.Year, 0))
		}
		note += ", e.g. " + strings.Join(sample, ", ")
	}
	note += "."
	if o.Kind == string(proposals.TargetCollection) {
		shared := slices.ContainsFunc(outs, func(x store.ManagedOutput) bool {
			return x.ID != o.ID && x.Kind == o.Kind && strings.EqualFold(strings.TrimSpace(x.Title), strings.TrimSpace(o.Title))
		})
		if shared {
			note += fmt.Sprintf(" Another collection has the same title, so to add %s to this one, call draft_addition with collection %q.", s.Kind.Many, o.ID)
		} else {
			note += fmt.Sprintf(" To add %s to it, call draft_addition with collection %q.", s.Kind.Many, o.Title)
		}
	}
	return note + ")", nil
}
