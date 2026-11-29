package outputs

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
)

func TestNewMediaPromptsStayWithinTheWindow(t *testing.T) {
	film := candidates.Item{
		ID: "new", Title: "The Return of the Long-Awaited Sequel", Year: 2026, Minutes: 151,
		Genres: []string{"Action", "Adventure", "Fantasy"}, Directors: []string{"A. Director"},
		Actors:  []string{"First Lead", "Second Lead", "Third Lead", "Fourth Lead"},
		Summary: strings.Repeat("A long summary of the film that goes on and on. ", 20),
	}
	var cols []collectionCard
	for i := range 300 {
		cols = append(cols, collectionCard{
			Title: fmt.Sprintf("Collection number %d with a fairly long descriptive title", i),
			Members: []string{
				fmt.Sprintf("First member film of collection %d (1999)", i),
				fmt.Sprintf("Second member film of collection %d (2003)", i),
				fmt.Sprintf("Third member film of collection %d (2011)", i),
				"A fourth film that is never shown (2020)",
			},
		})
	}
	for _, window := range []int{0, 2048, 4096, 8192, 32768} {
		t.Run(fmt.Sprint(window), func(t *testing.T) {
			prompts := newMediaPrompts(film, cols, window)
			if len(prompts) < 2 {
				t.Fatalf("%d prompts for %d collections, want them split", len(prompts), len(cols))
			}
			b := candidates.NewBudget(window, 0)
			var seen []int
			for i, p := range prompts {
				// The whole call, with the answer, its margin and a retry,
				// fits the window.
				used := candidates.EstimateTokens(newMediaSystem+"\n"+p.Text) + newMediaAnswerTokens
				if used+b.Reserve+b.Margin+b.Retry > b.Window {
					t.Errorf("prompt %d uses %d tokens, over a %d window", i, used, b.Window)
				}
				if len(p.Cols) == 0 || len(p.Cols) > maxCollectionsPerCall {
					t.Errorf("prompt %d lists %d collections", i, len(p.Cols))
				}
				if !strings.HasPrefix(p.Text, "New movie: "+film.Title) || !strings.Contains(p.Text, "\n1 | ") {
					t.Errorf("prompt %d = %q, want the film then collections from 1", i, p.Text[:min(len(p.Text), 200)])
				}
				if strings.Contains(p.Text, "A fourth film") {
					t.Errorf("prompt %d shows more than %d films of a collection", i, sampleMembers)
				}
				seen = append(seen, p.Cols...)
			}
			want := make([]int, len(cols))
			for i := range want {
				want[i] = i
			}
			if !slices.Equal(seen, want) {
				t.Errorf("collections across prompts = %v, want each once, in order", seen)
			}
		})
	}
}

func TestNewMediaPromptsDropWhatCannotFit(t *testing.T) {
	film := candidates.Item{ID: "new", Title: "Short"}
	huge := collectionCard{Title: strings.Repeat("Enormous title ", 400)}
	small := collectionCard{Title: "Westerns", Members: []string{"Shane (1953)"}}
	prompts := newMediaPrompts(film, []collectionCard{huge, small}, 2048)
	if len(prompts) != 1 || !slices.Equal(prompts[0].Cols, []int{1}) {
		t.Fatalf("prompts = %+v, want only the collection that fits", prompts)
	}
	if !strings.Contains(prompts[0].Text, "1 | Westerns | Shane (1953)") {
		t.Errorf("prompt = %q", prompts[0].Text)
	}

	bigFilm := candidates.Item{ID: "new", Title: strings.Repeat("Very long title ", 1000)}
	if got := newMediaPrompts(bigFilm, []collectionCard{small}, 2048); got != nil {
		t.Errorf("prompts for a film whose card fills the window = %+v, want none", got)
	}
}
