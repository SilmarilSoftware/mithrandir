package chat

import (
	"context"
	"fmt"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestPlainMentions(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Add more to my @[America First](output:o-1) collection", "Add more to my @America First collection"},
		{"@[A](output:x) and @[B](output:y)", "@A and @B"},
		{"no mention @here", "no mention @here"},
		{"@[Broken](output:) stays", "@[Broken](output:) stays"},
	}
	for _, tt := range tests {
		if got := PlainMentions(tt.in); got != tt.want {
			t.Errorf("PlainMentions(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestRenderMentions(t *testing.T) {
	s, all := additionSession(t)
	ctx := context.Background()
	sample := fmt.Sprintf("e.g. %s (%d), %s (%d)", all[0].Title, all[0].Year, all[1].Title, all[1].Year)

	tests := []struct {
		name, in, want string
		shared         bool
	}{
		{
			name: "a collection says how to add to it",
			in:   "Add more films to my @[westerns](output:o-west) collection",
			want: "Add more films to my @Westerns collection\n\n" +
				`(@Westerns is the user's collection "Westerns" in this library, with 2 movies, ` + sample +
				`. To add movies to it, call draft_addition with collection "Westerns".)`,
		},
		{
			name: "a playlist is described",
			in:   "What else fits @[Late night](output:o-late)?",
			want: "What else fits @Late night?\n\n" +
				`(@Late night is the user's playlist "Late night" in this library, with 0 movies.)`,
		},
		{
			name: "one note per output, in order",
			in:   "@[Space](output:o-space) or @[Westerns](output:o-west)? Not @[Space](output:o-space)",
			want: "@Space or @Westerns? Not @Space\n\n" +
				`(@Space is the user's collection "Space" in this library, with 0 movies. To add movies to it, call draft_addition with collection "Space".)` + "\n" +
				`(@Westerns is the user's collection "Westerns" in this library, with 2 movies, ` + sample +
				`. To add movies to it, call draft_addition with collection "Westerns".)`,
		},
		{
			name: "another library's output is plain text",
			in:   "@[Elsewhere](output:o-other)",
			want: "@Elsewhere",
		},
		{
			name: "an unknown output is plain text",
			in:   "@[Gone](output:o-gone) please",
			want: "@Gone please",
		},
		{
			name:   "a shared user's collection mention is plain text",
			in:     "@[Westerns](output:o-west)",
			want:   "@Westerns",
			shared: true,
		},
		{
			name: "no mentions leaves the text alone",
			in:   "Westerns please @me",
			want: "Westerns please @me",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s.Owner = !tt.shared
			s.mentionable = nil
			got, err := s.RenderMentions(ctx, tt.in)
			if err != nil || got != tt.want {
				t.Errorf("RenderMentions = %q, %v\nwant %q", got, err, tt.want)
			}
		})
	}
}

// Two collections of one title are told apart by ID, which draft_addition
// also takes.
func TestRenderMentionsSharedTitle(t *testing.T) {
	s, all := additionSession(t)
	cat := s.Catalog.(outputCatalog)
	cat.outs = append(cat.outs, store.ManagedOutput{ID: "o-west2", LibraryID: s.LibraryID, Kind: "collection", Title: "westerns"})
	s.Catalog = cat
	ctx := context.Background()

	got, err := s.RenderMentions(ctx, "@[westerns](output:o-west2)")
	want := "@westerns\n\n" + `(@westerns is the user's collection "westerns" in this library, with 0 movies. ` +
		`Another collection has the same title, so to add movies to this one, call draft_addition with collection "o-west2".)`
	if err != nil || got != want {
		t.Errorf("RenderMentions = %q, %v\nwant %q", got, err, want)
	}

	d, err := s.DraftAddition(ctx, AdditionInput{Collection: "o-west2", Items: []int{s.Aliases.Alias(all[0].ID)}})
	if err != nil || d.OutputID != "o-west2" || d.Collection != "westerns" {
		t.Errorf("draft_addition by ID = %+v, %v, want the second collection", d, err)
	}
	if _, err := s.DraftAddition(ctx, AdditionInput{Collection: "Westerns", Items: []int{s.Aliases.Alias(all[0].ID)}}); err == nil {
		t.Error("draft_addition by a shared title worked, want an error")
	}
}
