package proposals

import "testing"

func TestCleanTitle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, title string
		names       []string
		want        string
	}{
		{name: "collection", title: "Evangelion Collection", want: "Evangelion"},
		{name: "any case", title: "Makoto Shinkai collection", want: "Makoto Shinkai"},
		{name: "after a colon", title: "Demon Slayer: Kimetsu no Yaiba Collection", want: "Demon Slayer: Kimetsu no Yaiba"},
		{name: "after a dash", title: "Final Fantasy VII – Collection", want: "Final Fantasy VII"},
		{name: "article kept", title: "The Matrix Collection", want: "The Matrix"},
		{name: "playlist", title: "Road Trip Playlist", want: "Road Trip"},
		{name: "twice", title: "Alien Collection Collection", want: "Alien"},
		{name: "spaces", title: "  Alien Collection  ", want: "Alien"},
		{name: "no word", title: "Berserk: The Golden Age Arc Trilogy", want: "Berserk: The Golden Age Arc Trilogy"},
		{name: "word inside", title: "Collection of Shorts", want: "Collection of Shorts"},
		{name: "longer word", title: "Recollections", want: "Recollections"},
		{name: "only the word", title: "Collection", want: "Collection"},
		{name: "article left", title: "A Collection", want: "A Collection"},
		{name: "possessive left", title: "My Collection", want: "My Collection"},
		{name: "studio name", title: "The Criterion Collection", names: []string{"The Criterion Collection"}, want: "The Criterion Collection"},
		{name: "label name", title: "Criterion Collection", names: []string{"", "criterion collection"}, want: "Criterion Collection"},
		{name: "other names", title: "Pixar Collection", names: []string{"Pixar"}, want: "Pixar"},
		{name: "other script", title: "千と千尋 Collection", want: "千と千尋"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := CleanTitle(tt.title, tt.names...); got != tt.want {
				t.Errorf("CleanTitle(%q, %q) = %q, want %q", tt.title, tt.names, got, tt.want)
			}
		})
	}
}
