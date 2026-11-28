package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
)

const (
	shippedSet = "../../../../testdata/evals/embeddings/queries.json"
	// builtinDir is where `make model` puts the builtin model; `make test`
	// fetches it first.
	builtinDir = "../../../../models/granite-embedding-small-english-r2"
)

// The shipped eval set must load: every wanted movie is in the library.
func TestShippedSetLoads(t *testing.T) {
	docs, queries, err := load(shippedSet)
	if err != nil {
		t.Fatal(err)
	}
	// About 500 movies with look-alikes, the 30 original queries and at
	// least 20 harder ones (issue #222).
	if len(docs) < 480 || len(queries) < 50 {
		t.Errorf("got %d movies and %d queries, want at least 480 and 50", len(docs), len(queries))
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

// The builtin model runs the eval with no Ollama: the Ollama URL points
// nowhere and is never dialled.
func TestRunBuiltin(t *testing.T) {
	set := tinySet(t)
	var out bytes.Buffer
	err := run(context.Background(), []string{"-set", set, "-models", "builtin",
		"-builtin-dir", builtinDir, "-ollama", "http://127.0.0.1:1"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"2 queries over 3 movies",
		"| Model | Recall@10 | Docs/s | Index time | Mean query time |",
		"| builtin (granite-embedding-small-english-r2) | 1.000 |",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestRunBuiltinNotInstalled(t *testing.T) {
	var out bytes.Buffer
	err := run(context.Background(), []string{"-set", tinySet(t), "-models", "builtin",
		"-builtin-dir", t.TempDir()}, &out)
	if !errors.Is(err, ai.ErrBuiltinNotInstalled) {
		t.Fatalf("err = %v, want ErrBuiltinNotInstalled", err)
	}
}

// tinySet writes a three-movie eval set; with three movies every wanted one
// ranks in the top 10, so any working model scores 1.
func tinySet(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "library.json"), `{
		"user": {"id": 1, "uuid": "u", "username": "u", "title": "U", "authToken": "t"},
		"server": {"name": "S", "machineIdentifier": "m", "version": "1", "accessToken": "a", "owned": true},
		"sections": [{"key": "1", "title": "Movies", "type": "movie", "movies": [
			{"ratingKey": "1", "guid": "plex://movie/1", "title": "Jaws", "year": 1975, "summary": "A shark terrorizes a beach town."},
			{"ratingKey": "2", "guid": "plex://movie/2", "title": "Dracula", "year": 1931, "summary": "A count who drinks blood moves to London."},
			{"ratingKey": "3", "guid": "plex://movie/3", "title": "Rocky", "year": 1976, "summary": "A club boxer gets a shot at the title."}
		]}]
	}`)
	set := filepath.Join(dir, "queries.json")
	write(t, set, `{"library": "library.json", "queries": [
		{"query": "shark attack", "want": ["Jaws"]},
		{"query": "vampires", "want": ["Dracula"]}
	]}`)
	return set
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}
