package builtinmodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFilesArePinned(t *testing.T) {
	want := map[string]string{
		"model.onnx":      "onnx/model.onnx",
		"model.onnx_data": "onnx/model.onnx_data",
		"tokenizer.json":  "tokenizer.json",
	}
	files := Files()
	if len(files) != len(want) {
		t.Fatalf("Files() = %v, want %d files", files, len(want))
	}
	for _, f := range files {
		if want[f.Name] != f.Path || len(f.SHA256) != 64 {
			t.Errorf("pin %+v, want one of %v with a sha256", f, want)
		}
	}
	if !strings.HasPrefix(Source, "https://") || !strings.HasSuffix(Source, "/") {
		t.Errorf("Source = %q, want an https URL ending in /", Source)
	}
}

func sum(b string) string {
	h := sha256.Sum256([]byte(b))
	return hex.EncodeToString(h[:])
}

// serve answers each path in files with its body, and 404 otherwise.
func serve(t *testing.T, files map[string]string) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, ok := files[strings.TrimPrefix(r.URL.Path, "/rev/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/rev/", &hits
}

func testPins() []File {
	return []File{
		{Path: "onnx/model.onnx", Name: "model.onnx", SHA256: sum("graph")},
		{Path: "tokenizer.json", Name: "tokenizer.json", SHA256: sum("{}")},
	}
}

func TestFetchWritesPinnedFilesOnce(t *testing.T) {
	ctx := context.Background()
	pins := testPins()
	url, hits := serve(t, map[string]string{"onnx/model.onnx": "graph", "tokenizer.json": "{}", "README.md": "skip me"})
	dir := filepath.Join(t.TempDir(), "granite")

	if err := Fetch(ctx, http.DefaultClient, url, dir, pins); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dir, pins); err != nil {
		t.Errorf("Verify after Fetch = %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("dir holds %d entries, want only the 2 pinned files", len(entries))
	}
	if n := hits.Load(); n != 2 {
		t.Errorf("first Fetch made %d requests, want one per file", n)
	}
	if err := Fetch(ctx, http.DefaultClient, url, dir, pins); err != nil || hits.Load() != 2 {
		t.Errorf("second Fetch = %v after %d requests, want no new download", err, hits.Load())
	}
}

func TestFetchRefusesWrongOrMissingFiles(t *testing.T) {
	ctx := context.Background()
	pins := testPins()
	for name, files := range map[string]map[string]string{
		"tampered": {"onnx/model.onnx": "other graph", "tokenizer.json": "{}"},
		"missing":  {"onnx/model.onnx": "graph"},
	} {
		url, _ := serve(t, files)
		dir := t.TempDir()
		if err := Fetch(ctx, http.DefaultClient, url, dir, pins); !errors.Is(err, ErrMismatch) {
			t.Errorf("%s: Fetch = %v, want ErrMismatch", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "model.onnx")); name == "tampered" && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: a file that failed its pin was kept (%v)", name, err)
		}
	}
}

func TestVerify(t *testing.T) {
	dir := t.TempDir()
	pins := []File{{Path: "onnx/model.onnx", Name: "model.onnx", SHA256: sum("weights")}}
	if err := Verify(dir, pins); !errors.Is(err, ErrMismatch) {
		t.Errorf("Verify of an empty dir = %v, want ErrMismatch", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "model.onnx"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dir, pins); !errors.Is(err, ErrMismatch) {
		t.Errorf("Verify of a changed file = %v, want ErrMismatch", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "model.onnx"), []byte("weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dir, pins); err != nil {
		t.Errorf("Verify of the pinned file = %v", err)
	}
}
