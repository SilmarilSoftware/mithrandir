package plex

import "testing"

func TestValidThumb(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{
		"/library/metadata/100/thumb/1700000000": true,
		"/library/metadata/100/art/1":            true,
		"":                                       false,
		"/library/metadata/":                     false,
		"/library/metadata/1/../../:/prefs":      false,
		"/library/metadata/1//x":                 false,
		"/library/metadata/1?X-Plex-Token=x":     false,
		"https://image.tmdb.org/t/p/poster.jpg":  false,
		"/photo/:/transcode?url=x":               false,
	}
	for thumb, want := range tests {
		if got := ValidThumb(thumb); got != want {
			t.Errorf("ValidThumb(%q) = %v, want %v", thumb, got, want)
		}
	}
}
