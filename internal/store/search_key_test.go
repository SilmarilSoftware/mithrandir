package store

import "testing"

func TestSearchKey(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"Amélie", "amelie"},
		{"AMÉLIE", "amelie"},
		{"Pokémon: The First Movie", "pokemon the first movie"},
		{"Berserk: The Golden Age Arc I", "berserk the golden age arc i"},
		{"  WALL·E  ", "wall e"},
		{"Straße", "strasse"},
		{"Æon Flux", "æon flux"},
		{"Léon: The Professional", "leon the professional"},
		{"¡Three Amigos!", "three amigos"},
		{"8½", "8½"},
		{"!!!", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := searchKey(tt.in); got != tt.want {
			t.Errorf("searchKey(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
