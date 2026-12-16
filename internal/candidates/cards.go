package candidates

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// DefaultWindow is the context window assumed when a provider does not
// report one.
const DefaultWindow = 4096

// Budget is how a model's context window is spent on one call. All values
// are tokens.
type Budget struct {
	Window  int
	Reserve int // the answer: 20% of the window, at least 512
	Margin  int // 10% of the window, because estimates are rough
	Fixed   int // the system prompt and evidence line
	Retry   int // room for a validation error on retry
	Items   int // what is left for item cards
}

// NewBudget splits a window, or DefaultWindow if window is not positive,
// for a call whose fixed prompt is fixed tokens. Items is never negative.
func NewBudget(window, fixed int) Budget {
	if window <= 0 {
		window = DefaultWindow
	}
	b := Budget{Window: window, Reserve: max(512, window/5), Margin: window / 10, Fixed: fixed, Retry: 150}
	b.Items = max(0, window-b.Reserve-b.Margin-b.Fixed-b.Retry)
	return b
}

// EstimateTokens estimates tokens as characters divided by 3, rounded up.
func EstimateTokens(s string) int { return (utf8.RuneCountInString(s) + 2) / 3 }

// Tier is how much detail an item card carries.
type Tier int

// The card tiers, from least to most detail.
const (
	TierBasic   Tier = iota // title, year, 3 genres, first director, 2 actors
	TierSummary             // plus the first 25 words of the summary
	TierFull                // plus a 60-word summary and 4 actors
)

// TierFor is the richest tier whose minimum window the window meets.
func TierFor(window int) Tier {
	switch {
	case window >= 8192:
		return TierFull
	case window >= 6144:
		return TierSummary
	default:
		return TierBasic
	}
}

// cardStyle is a tier with the budget fallbacks applied.
type cardStyle struct {
	actors, summaryWords int
	genres               bool
}

func (t Tier) style() cardStyle {
	switch t {
	case TierFull:
		return cardStyle{actors: 4, summaryWords: 60, genres: true}
	case TierSummary:
		return cardStyle{actors: 2, summaryWords: 25, genres: true}
	default:
		return cardStyle{actors: 2, genres: true}
	}
}

// Card renders one item as a line, with its alias first:
//
//	3 | Alien (1979, 117 min) | Sci-Fi, Horror | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt
//
// Empty fields are left out.
func Card(alias int, it Item, tier Tier) string { return card(alias, it, tier.style()) }

func card(alias int, it Item, s cardStyle) string {
	f := []string{strconv.Itoa(alias), ItemLine(it)}
	if s.genres && len(it.Genres) > 0 {
		f = append(f, strings.Join(it.Genres[:min(3, len(it.Genres))], ", "))
	}
	if len(it.Directors) > 0 {
		f = append(f, "dir. "+it.Directors[0])
	}
	if s.actors > 0 && len(it.Actors) > 0 {
		f = append(f, strings.Join(it.Actors[:min(s.actors, len(it.Actors))], ", "))
	}
	if s.summaryWords > 0 && it.Summary != "" {
		w := strings.Fields(it.Summary)
		sum := strings.Join(w[:min(s.summaryWords, len(w))], " ")
		if len(w) > s.summaryWords {
			sum += "..."
		}
		f = append(f, sum)
	}
	return strings.Join(f, " | ")
}

// Fitted is a group's cards as they fit the item budget.
type Fitted struct {
	// Cards is one card per line. Alias i is Items[i-1].
	Cards string
	// Items are the items in the cards, a prefix of the group's items.
	Items []Item
	// Tokens is the estimated size of Cards.
	Tokens int
}

// Fit renders items as cards within budget tokens. It starts at tier and
// degrades until they fit: lower tiers, then no actors, then no genres, then
// only the first items that fit. ok is false when fewer than MinItems fit,
// or none of a single item (an addition of one film).
func Fit(items []Item, tier Tier, budget int) (f Fitted, ok bool) {
	var styles []cardStyle
	for t := tier; t >= TierBasic; t-- {
		styles = append(styles, t.style())
	}
	styles = append(styles, cardStyle{genres: true}, cardStyle{})
	for i, s := range styles {
		lines := make([]string, 0, len(items))
		total := 0
		for n, it := range items {
			line := card(n+1, it, s)
			cost := EstimateTokens(line + "\n")
			if total+cost > budget {
				if i < len(styles)-1 {
					break // try a smaller style before shortening
				}
				return fitted(items[:n], lines, total, len(items))
			}
			lines = append(lines, line)
			total += cost
		}
		if len(lines) == len(items) {
			return fitted(items, lines, total, len(items))
		}
	}
	return Fitted{}, false
}

func fitted(items []Item, lines []string, tokens, of int) (Fitted, bool) {
	if len(lines) == 0 || len(lines) < min(MinItems, of) {
		return Fitted{}, false
	}
	return Fitted{Cards: strings.Join(lines, "\n"), Items: items, Tokens: tokens}, true
}

// TitleLine is a card's title with its year and runtime, when known:
// "Alien (1979, 117 min)", "Alien (1979)" or "Alien".
func TitleLine(title string, year, minutes int) string {
	var in []string
	if minutes > 0 {
		in = append(in, strconv.Itoa(minutes)+" min")
	}
	return titleWith(title, year, in)
}

// ItemLine is TitleLine for an item: a show's seasons stand where a film's
// runtime does, "The Wire (2002, 5 seasons)".
func ItemLine(it Item) string {
	switch {
	case it.Seasons == 1:
		return titleWith(it.Title, it.Year, []string{"1 season"})
	case it.Seasons > 1:
		return titleWith(it.Title, it.Year, []string{strconv.Itoa(it.Seasons) + " seasons"})
	}
	return TitleLine(it.Title, it.Year, it.Minutes)
}

func titleWith(title string, year int, after []string) string {
	if year > 0 {
		after = append([]string{strconv.Itoa(year)}, after...)
	}
	if len(after) == 0 {
		return title
	}
	return title + " (" + strings.Join(after, ", ") + ")"
}
