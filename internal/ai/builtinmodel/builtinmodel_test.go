package builtinmodel

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestFilesArePinned(t *testing.T) {
	want := map[string]bool{"model.onnx": true, "tokenizer.json": true}
	files := Files()
	if len(files) != len(want) {
		t.Fatalf("Files() = %v, want %d files", files, len(want))
	}
	for _, f := range files {
		if !want[f.Name] || len(f.SHA256) != 64 {
			t.Errorf("pin %+v, want one of %v with a sha256", f, want)
		}
	}
}

func sum(b string) string {
	h := sha256.Sum256([]byte(b))
	return hex.EncodeToString(h[:])
}

// npmPackage is a gzipped tar laid out as npm packs one, under package/.
func npmPackage(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: "package/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func serve(t *testing.T, body []byte) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/pkg.tgz", &hits
}

func TestFetchWritesPinnedFilesOnce(t *testing.T) {
	ctx := context.Background()
	pins := []File{{Name: "model.onnx", SHA256: sum("weights")}, {Name: "tokenizer.json", SHA256: sum("{}")}}
	url, hits := serve(t, npmPackage(t, map[string]string{"model.onnx": "weights", "tokenizer.json": "{}", "README.md": "skip me"}))
	dir := filepath.Join(t.TempDir(), "minilm")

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
	if err := Fetch(ctx, http.DefaultClient, url, dir, pins); err != nil || hits.Load() != 1 {
		t.Errorf("second Fetch = %v after %d downloads, want no new download", err, hits.Load())
	}
}

func TestFetchRefusesWrongOrMissingFiles(t *testing.T) {
	ctx := context.Background()
	pins := []File{{Name: "model.onnx", SHA256: sum("weights")}, {Name: "tokenizer.json", SHA256: sum("{}")}}
	for name, files := range map[string]map[string]string{
		"tampered": {"model.onnx": "other weights", "tokenizer.json": "{}"},
		"missing":  {"model.onnx": "weights"},
	} {
		url, _ := serve(t, npmPackage(t, files))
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
	pins := []File{{Name: "model.onnx", SHA256: sum("weights")}}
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
