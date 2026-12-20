package media

import (
	"reflect"
	"testing"
)

func TestOfFallsBackToFilms(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"movie", "movie"}, {"show", "show"}, {"", "movie"}, {"artist", "movie"},
	} {
		if got := Of(tc.in).Type; got != tc.want {
			t.Errorf("Of(%q).Type = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSupportedIsEveryKind(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{{"movie", true}, {"show", true}, {"artist", false}, {"photo", false}, {"", false}} {
		if got := Supported(tc.in); got != tc.want {
			t.Errorf("Supported(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// A new kind must say everything the others do: prompts and pages read
// every field. Only Notes may be empty.
func TestEveryKindFillsEveryField(t *testing.T) {
	for _, k := range Kinds {
		v := reflect.ValueOf(k)
		for i := range v.NumField() {
			if v.Type().Field(i).Name != "Notes" && v.Field(i).IsZero() {
				t.Errorf("%s: %s is empty", k.Type, v.Type().Field(i).Name)
			}
		}
	}
}

func TestCount(t *testing.T) {
	for _, tc := range []struct {
		k    Kind
		n    int
		want string
	}{{Movie, 1, "1 movie"}, {Movie, 12, "12 movies"}, {Show, 0, "0 shows"}, {Show, 1, "1 show"}} {
		if got := tc.k.Count(tc.n); got != tc.want {
			t.Errorf("%s Count(%d) = %q, want %q", tc.k.Type, tc.n, got, tc.want)
		}
	}
}
