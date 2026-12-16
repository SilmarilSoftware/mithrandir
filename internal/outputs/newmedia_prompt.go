package outputs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
)

// newMediaSystem is the fixed part of every new-media call, in the words of
// the library: movies, or shows.
func newMediaSystem(w candidates.Words) string {
	next := "the next film of a series in the collection"
	if w.One == "show" {
		next = "a spin-off of a show in the collection"
	}
	return `You sort a new ` + w.One + ` into the existing collections of a ` + w.Library + `. You get the new ` + w.One + `, then a numbered list of collections, each with a few of the ` + w.Many + ` already in it.
Answer with JSON only:
- collections: the numbers of the collections the new ` + w.One + ` clearly belongs in. Use only numbers from the list. Most new ` + w.Many + ` belong in none: give an empty list unless the ` + w.One + ` plainly fits, such as ` + next + `.
- reason: one sentence on why.`
}

// newMediaAnswer is the model's answer about one new movie: aliases of the
// collections it belongs in, numbers from 1 as the prompt lists them.
type newMediaAnswer struct {
	Collections []int  `json:"collections"`
	Reason      string `json:"reason"`
}

// newMediaAnswerTokens is room for the answer schema, which a host without
// native schema output receives as prompt instructions.
const newMediaAnswerTokens = 100

// maxCollectionsPerCall keeps each list short enough for a small model to
// read with care; a library with more collections takes more calls.
const maxCollectionsPerCall = 25

// sampleMembers is how many of a collection's films describe it.
const sampleMembers = 3

// collectionCard describes a collection to the model: its title and a few
// of its films, as title lines.
type collectionCard struct {
	Title   string
	Members []string
}

// newMediaPrompt is one call's user prompt. Cols[n-1] is the index, in the
// collections given to newMediaPrompts, of the collection numbered n.
type newMediaPrompt struct {
	Text string
	Cols []int
}

// newMediaPrompts splits the collections into as few prompts about the new
// item as fit the window: never the whole library, each prompt within the
// window once the system prompt, the answer and a retry are counted. A
// collection whose line does not fit is described with fewer films, then by
// title alone, and left out if even that does not fit. No prompt is built
// if the item's own card leaves no room.
func newMediaPrompts(w candidates.Words, it candidates.Item, cols []collectionCard, window int) []newMediaPrompt {
	head, b, ok := newMediaHead(w, it, window)
	if !ok {
		return nil
	}
	var out []newMediaPrompt
	var lines []string
	var idx []int
	used := 0
	flush := func() {
		if len(lines) > 0 {
			out = append(out, newMediaPrompt{Text: head + strings.Join(lines, "\n"), Cols: idx})
		}
		lines, idx, used = nil, nil, 0
	}
	for i, c := range cols {
		if len(lines) == maxCollectionsPerCall {
			flush()
		}
		line, cost, ok := collectionLine(len(lines)+1, c, b.Items-used)
		if !ok && len(lines) > 0 {
			flush()
			line, cost, ok = collectionLine(1, c, b.Items)
		}
		if !ok {
			continue
		}
		lines, idx, used = append(lines, line), append(idx, i), used+cost
	}
	flush()
	return out
}

// newMediaHead is the start of every prompt about the item, with the budget
// left for collection lines. It uses the richest card the window allows,
// then the basic one; ok is false if neither leaves room for a line.
func newMediaHead(w candidates.Words, it candidates.Item, window int) (string, candidates.Budget, bool) {
	tiers := []candidates.Tier{candidates.TierFor(candidates.NewBudget(window, 0).Window), candidates.TierBasic}
	for _, tier := range tiers {
		card := strings.TrimPrefix(candidates.Card(0, it, tier), "0 | ")
		head := "New " + w.One + ": " + card + "\n\nCollections:\n"
		b := candidates.NewBudget(window, candidates.EstimateTokens(newMediaSystem(w)+"\n"+head)+newMediaAnswerTokens)
		if b.Items > 0 {
			return head, b, true
		}
	}
	return "", candidates.Budget{}, false
}

// collectionLine renders a collection as line n, with as many of its sample
// films as fit room tokens, and returns its estimated cost. ok is false if
// even the title alone does not fit.
func collectionLine(n int, c collectionCard, room int) (string, int, bool) {
	for k := min(sampleMembers, len(c.Members)); k >= 0; k-- {
		line := strconv.Itoa(n) + " | " + c.Title
		if k > 0 {
			line += " | " + strings.Join(c.Members[:k], "; ")
		}
		if cost := candidates.EstimateTokens(line + "\n"); cost <= room {
			return line, cost, true
		}
	}
	return "", 0, false
}

// judgeNewItem asks the model which of the collections the item belongs in
// and returns their indices, in order. It makes one call per prompt and
// retries a call once when the reply is not the answer schema; a prompt
// whose answer is invalid twice adds nothing. A number that names no listed
// collection is ignored. Only a failed call is an error.
func judgeNewItem(ctx context.Context, m ai.Model, w candidates.Words, it candidates.Item, cols []collectionCard) ([]int, error) {
	var picked []int
	for _, p := range newMediaPrompts(w, it, cols, m.Capabilities().ContextTokens) {
		text := p.Text
		for range 2 {
			a, _, err := ai.Structured[newMediaAnswer](ctx, m, ai.Request{
				System: newMediaSystem(w), Messages: []ai.Message{{Role: ai.RoleUser, Text: text}},
			})
			switch {
			case errors.Is(err, ai.ErrInvalidOutput):
				text = p.Text + "\n\nYour last answer was invalid: " + errNewMediaJSON.Error() + ". Answer again."
				continue
			case errors.Is(err, ai.ErrTokenCap):
				return nil, jobs.Permanent(err)
			case err != nil:
				return nil, fmt.Errorf("judge new film %s: %w", it.ID, err)
			}
			for _, n := range a.Collections {
				if n >= 1 && n <= len(p.Cols) && !slices.Contains(picked, p.Cols[n-1]) {
					picked = append(picked, p.Cols[n-1])
				}
			}
			break
		}
	}
	slices.Sort(picked)
	return picked, nil
}

// errNewMediaJSON is the validation error for a reply that is not the
// answer schema.
var errNewMediaJSON = errors.New("the reply was not JSON in the requested format")
