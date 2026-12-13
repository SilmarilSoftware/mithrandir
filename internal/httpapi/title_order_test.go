package httpapi

import (
	"slices"
	"testing"
)

func TestTitleSortKey(t *testing.T) {
	t.Parallel()
	tests := []struct{ title, want string }{
		{"Dune Collection", "dune collection"},
		{"the expendables", "expendables"},
		{"The Hunger Games Collection", "hunger games collection"},
		{"A Nightmare on Elm Street", "nightmare on elm street"},
		{"An American Tail", "american tail"},
		{"  The  Twilight Saga ", "twilight saga"},
		{"Amélie", "amelie"},
		{"Theodore Rex", "theodore rex"},
		{"Another playlist", "another playlist"},
		{"The", "the"},
		{"A ", "a"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := titleSortKey(tt.title); got != tt.want {
			t.Errorf("titleSortKey(%q) = %q, want %q", tt.title, got, tt.want)
		}
	}
}

func TestCompareTitles(t *testing.T) {
	t.Parallel()
	got := []string{
		"The Hunger Games Collection", "The Twilight Saga", "Dune Collection", "Mission: Impossible",
		"Chick Flicks", "the expendables", "Riddick", "Rambo", "Ébène", "Thing", "The Thing", "the thing",
	}
	slices.SortStableFunc(got, compareTitles)
	want := []string{
		"Chick Flicks", "Dune Collection", "Ébène", "the expendables", "The Hunger Games Collection",
		"Mission: Impossible", "Rambo", "Riddick", "The Thing", "the thing", "Thing", "The Twilight Saga",
	}
	if !slices.Equal(got, want) {
		t.Errorf("sorted = %q\nwant     %q", got, want)
	}
}
