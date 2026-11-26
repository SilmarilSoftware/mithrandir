package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/index"
)

const shippedSet = "../../../../testdata/evals/embeddings/queries.json"

// The shipped eval set must load: every wanted movie is in the library.
func TestShippedSetLoads(t *testing.T) {
	docs, queries, err := load(shippedSet)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) < 40 || len(queries) < 30 {
		t.Errorf("got %d movies and %d queries, want at least 40 and 30", len(docs), len(queries))
	}
	for _, d := range docs {
		if d.Item.Summary == "" {
			t.Errorf("%s has no summary; search documents need one to test meaning, not titles", d.ID)
		}
	}
}

func TestLoadRejectsUnknownMovie(t *testing.T) {
	dir := t.TempDir()
	lib, err := os.ReadFile(filepath.Join(filepath.Dir(shippedSet), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "library.json"), string(lib))
	set := filepath.Join(dir, "queries.json")
	write(t, set, `{"library": "library.json", "queries": [
		{"query": "sharks", "want": ["Jaws 7"]},
		{"query": "", "want": ["Jaws"]}
	]}`)

	_, _, err = load(set)
	if err == nil || !strings.Contains(err.Error(), `wants "Jaws 7"`) || !strings.Contains(err.Error(), "must have text") {
		t.Fatalf("err = %v, want both problems named", err)
	}
}

func TestRunReportsLoadErrors(t *testing.T) {
	var out bytes.Buffer
	err := run(context.Background(), []string{"-set", filepath.Join(t.TempDir(), "missing.json")}, &out)
	if err == nil {
		t.Fatal("run with a missing set succeeded")
	}
}

func TestDocsUseTheSearchDocument(t *testing.T) {
	docs, _, err := load(shippedSet)
	if err != nil {
		t.Fatal(err)
	}
	doc := index.Document(docs[0].Item)
	for _, want := range []string{"Title: Nosferatu", "Directors: F. W. Murnau", "Summary: "} {
		if !strings.Contains(doc, want) {
			t.Errorf("document %q lacks %q", doc, want)
		}
	}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}
