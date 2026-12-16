package candidates

import (
	"fmt"
	"strings"
	"testing"
)

func TestNewBudget(t *testing.T) {
	tests := []struct {
		window, fixed int
		want          Budget
	}{
		{0, 400, Budget{Window: 4096, Reserve: 819, Margin: 409, Fixed: 400, Retry: 150, Items: 2318}},
		{2048, 400, Budget{Window: 2048, Reserve: 512, Margin: 204, Fixed: 400, Retry: 150, Items: 782}},
		{4096, 400, Budget{Window: 4096, Reserve: 819, Margin: 409, Fixed: 400, Retry: 150, Items: 2318}},
		{6144, 400, Budget{Window: 6144, Reserve: 1228, Margin: 614, Fixed: 400, Retry: 150, Items: 3752}},
		{8192, 400, Budget{Window: 8192, Reserve: 1638, Margin: 819, Fixed: 400, Retry: 150, Items: 5185}},
		{1024, 400, Budget{Window: 1024, Reserve: 512, Margin: 102, Fixed: 400, Retry: 150, Items: 0}},
	}
	for _, tt := range tests {
		if got := NewBudget(tt.window, tt.fixed); got != tt.want {
			t.Errorf("NewBudget(%d, %d) = %+v, want %+v", tt.window, tt.fixed, got, tt.want)
		}
	}
}

func TestEstimateTokens(t *testing.T) {
	for s, want := range map[string]int{"": 0, "a": 1, "abc": 1, "abcd": 2, "ééé": 1} {
		if got := EstimateTokens(s); got != want {
			t.Errorf("EstimateTokens(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestTierFor(t *testing.T) {
	for window, want := range map[int]Tier{0: TierBasic, 4096: TierBasic, 6143: TierBasic, 6144: TierSummary, 8191: TierSummary, 8192: TierFull, 200000: TierFull} {
		if got := TierFor(window); got != want {
			t.Errorf("TierFor(%d) = %d, want %d", window, got, want)
		}
	}
}

var alien = Item{
	ID: "x", Title: "Alien", Year: 1979, Genres: []string{"Sci-Fi", "Horror", "Thriller", "Mystery"},
	Directors: []string{"Ridley Scott"},
	Actors:    []string{"Sigourney Weaver", "Tom Skerritt", "Veronica Cartwright", "Harry Dean Stanton", "John Hurt"},
	Summary:   strings.TrimSpace(strings.Repeat("word ", 70)),
}

func TestCard(t *testing.T) {
	words := func(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) }
	tests := []struct {
		name string
		item Item
		tier Tier
		want string
	}{
		{"basic", alien, TierBasic, "3 | Alien (1979) | Sci-Fi, Horror, Thriller | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt"},
		{"summary", alien, TierSummary, "3 | Alien (1979) | Sci-Fi, Horror, Thriller | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt | " + words(25) + "..."},
		{"full", alien, TierFull, "3 | Alien (1979) | Sci-Fi, Horror, Thriller | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt, Veronica Cartwright, Harry Dean Stanton | " + words(60) + "..."},
		{"short summary", Item{Title: "Short", Year: 2000, Summary: "Two words."}, TierFull, "3 | Short (2000) | Two words."},
		{"empty fields left out", Item{Title: "Bare"}, TierSummary, "3 | Bare"},
		{"runtime after the year", Item{Title: "Alien", Year: 1979, Minutes: 117}, TierBasic, "3 | Alien (1979, 117 min)"},
		{"runtime with no year", Item{Title: "Alien", Minutes: 117}, TierBasic, "3 | Alien (117 min)"},
		{"a show's seasons in place of its runtime", Item{Title: "The Wire", Year: 2002, Seasons: 5, Minutes: 59}, TierBasic, "3 | The Wire (2002, 5 seasons)"},
		{"one season", Item{Title: "Chernobyl", Year: 2019, Seasons: 1}, TierBasic, "3 | Chernobyl (2019, 1 season)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Card(3, tt.item, tt.tier); got != tt.want {
				t.Fatalf("Card:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestFit(t *testing.T) {
	group := make([]Item, 30)
	for i := range group {
		group[i] = alien
		group[i].Title = fmt.Sprintf("Alien %02d", i+1)
	}
	cost := func(items []Item, tier Tier) int {
		f, ok := Fit(items, tier, 1<<30)
		if !ok {
			t.Fatal("does not fit an unlimited budget")
		}
		return f.Tokens
	}
	full, basic := cost(group, TierFull), cost(group, TierBasic)
	styleCost := func(n int, s cardStyle) int {
		total := 0
		for i, it := range group[:n] {
			total += EstimateTokens(card(i+1, it, s) + "\n")
		}
		return total
	}
	noActors, bare := styleCost(30, cardStyle{genres: true}), styleCost(30, cardStyle{})
	tests := []struct {
		name     string
		tier     Tier
		budget   int
		items    int
		contains string // in the first card
		absent   string
	}{
		{"full tier fits", TierFull, full, 30, "Harry Dean Stanton", ""},
		{"falls back to summary", TierFull, full - 1, 30, "word...", "Harry Dean Stanton"},
		{"falls back to basic", TierFull, basic, 30, "Tom Skerritt", "word"},
		{"drops actors", TierBasic, noActors, 30, "Thriller", "Sigourney"},
		{"drops genres", TierBasic, noActors - 1, 30, "dir. Ridley Scott", "Sci-Fi"},
		{"shortens to what fits", TierBasic, bare - 1, 29, "Alien 01 (1979) | dir.", "Sci-Fi"},
		{"shortens further", TierBasic, styleCost(10, cardStyle{}), 10, "dir. Ridley Scott", "Sci-Fi"},
		{"skips under two items", TierBasic, styleCost(2, cardStyle{}) - 1, 0, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, ok := Fit(group, tt.tier, tt.budget)
			if ok != (tt.items > 0) || len(f.Items) != tt.items {
				t.Fatalf("Fit = %d items, ok %v; want %d", len(f.Items), ok, tt.items)
			}
			if !ok {
				return
			}
			if f.Tokens > tt.budget {
				t.Errorf("Tokens %d over budget %d", f.Tokens, tt.budget)
			}
			lines := strings.Split(f.Cards, "\n")
			if len(lines) != tt.items || !strings.HasPrefix(lines[0], "1 | Alien 01") || !strings.HasPrefix(lines[len(lines)-1], fmt.Sprintf("%d | Alien %02d", tt.items, tt.items)) {
				t.Fatalf("cards not aliased 1 to %d in order:\n%s", tt.items, f.Cards)
			}
			if !strings.Contains(lines[0], tt.contains) || (tt.absent != "" && strings.Contains(lines[0], tt.absent)) {
				t.Fatalf("first card %q: want %q, not %q", lines[0], tt.contains, tt.absent)
			}
		})
	}
}
