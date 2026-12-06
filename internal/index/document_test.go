package index

import (
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

func fixtureItems(t *testing.T) []Item {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/library.json")
	if err != nil {
		t.Fatal(err)
	}
	var out []Item
	for _, sec := range fx.Sections {
		for _, m := range sec.Movies {
			it := Item{Title: m.Title, Year: m.Year, Summary: m.Summary, Genres: m.Genres,
				Actors: m.Cast, Studio: m.Studio, Labels: m.Labels}
			if m.Director != "" {
				it.Directors = []string{m.Director}
			}
			out = append(out, it)
		}
	}
	return out
}

func TestDocumentIsDeterministic(t *testing.T) {
	items := fixtureItems(t)
	if len(items) == 0 {
		t.Fatal("fixture has no items")
	}
	seen := map[string]bool{}
	for _, it := range items {
		doc := Document(it)
		again := it
		again.Genres = reversed(it.Genres)
		again.Labels = reversed(it.Labels)
		if got := Document(again); got != doc {
			t.Errorf("Document changed with genre or label order:\n%q\n%q", doc, got)
		}
		if !strings.HasPrefix(doc, "Title: "+it.Title+"\n") {
			t.Errorf("document does not start with the title: %q", doc)
		}
		seen[ContentHash(doc)] = true
	}
	if len(seen) != len(items) {
		t.Errorf("%d distinct hashes for %d items", len(seen), len(items))
	}
}

func TestDocumentFields(t *testing.T) {
	it := Item{
		Title: "  The Silent   Harbor ", Year: 1950, Summary: "A fixture\nsummary.",
		Genres: []string{"Drama", "Crime"}, Directors: []string{"Ada Fixture"},
		Actors: []string{"A1", "A2", "A3", "A4", "A5", "A6", "A7"}, Studio: "Stubworks", Labels: []string{"Restored", ""},
	}
	want := "Title: The Silent Harbor\n" +
		"Year: 1950\n" +
		"Genres: Crime, Drama\n" +
		"Directors: Ada Fixture\n" +
		"Cast: A1, A2, A3, A4, A5\n" +
		"Studio: Stubworks\n" +
		"Labels: Restored\n" +
		"Summary: A fixture summary.\n"
	// Stored vectors were made from this format. If it changes on purpose,
	// change documentFormat too, so every library is embedded again.
	if got := Document(it); got != want {
		t.Errorf("Document =\n%s\nwant\n%s", got, want)
	}
	if got := Document(Item{Title: "Only"}); got != "Title: Only\n" {
		t.Errorf("Document of a bare item = %q", got)
	}
}

func TestContentHashAndFingerprint(t *testing.T) {
	const helloHash = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got := ContentHash("hello"); got != helloHash {
		t.Errorf("ContentHash(hello) = %s, want its SHA-256", got)
	}
	if ContentHash("a") == ContentHash("b") {
		t.Error("ContentHash does not follow the document")
	}
	base := Fingerprint("ollama", "embeddinggemma", 768)
	for _, other := range []string{
		Fingerprint("openai", "embeddinggemma", 768),
		Fingerprint("ollama", "qwen3-embedding:0.6b", 768),
		Fingerprint("ollama", "embeddinggemma", 1024),
		Fingerprint("ollamaembeddinggemma", "", 768),
	} {
		if other == base {
			t.Errorf("fingerprint collision: %s", other)
		}
	}
	if base != Fingerprint("ollama", "embeddinggemma", 768) {
		t.Error("Fingerprint is not stable")
	}
}

func reversed(s []string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[len(s)-1-i] = v
	}
	return out
}
