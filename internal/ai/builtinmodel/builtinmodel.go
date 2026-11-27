// Package builtinmodel pins the files of the builtin embedding model
// (all-MiniLM-L6-v2) and fetches them. The files are not in the repository:
// `make model` and the Dockerfile fetch them from Source and check every
// sha256 against pins.sha256 (docs/adr/0015-builtin-embedder.md). This
// package has no ML dependencies, so the fetch tool builds quickly.
package builtinmodel

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Source is the pinned npm package that carries the files, unmodified from
// Xenova/all-MiniLM-L6-v2 (see NOTICE). npm versions are immutable.
const Source = "https://registry.npmjs.org/@maycombhq/embed-model/-/embed-model-2.0.0-beta.1.tgz"

// maxFileSize bounds each file read from the package.
const maxFileSize = 256 << 20

// File is one pinned file of the model.
type File struct {
	Name   string
	SHA256 string
}

//go:embed pins.sha256
var pins string

// Files returns the pinned files, in sha256sum's format order.
func Files() []File {
	var files []File
	for line := range strings.Lines(pins) {
		sum, name, ok := strings.Cut(strings.TrimSpace(line), "  ")
		if ok {
			files = append(files, File{Name: name, SHA256: sum})
		}
	}
	return files
}

// ErrMismatch wraps a missing file or one whose sha256 is not the pinned one.
var ErrMismatch = errors.New("builtinmodel: file does not match its pin")

// Verify checks that dir holds every file with its pinned sha256.
func Verify(dir string, files []File) error {
	for _, f := range files {
		file, err := os.Open(filepath.Join(dir, f.Name))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrMismatch, err)
		}
		h := sha256.New()
		_, err = io.Copy(h, file)
		err = errors.Join(err, file.Close())
		if err != nil {
			return fmt.Errorf("read %s: %w", f.Name, err)
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != f.SHA256 {
			return fmt.Errorf("%w: %s has sha256 %s, want %s", ErrMismatch, f.Name, got, f.SHA256)
		}
	}
	return nil
}

// Fetch downloads the npm package at source and writes each file to dir,
// checking its sha256 before it takes its final name. It does nothing when
// dir already holds every file with its pinned sum.
func Fetch(ctx context.Context, client *http.Client, source, dir string, files []File) error {
	if Verify(dir, files) == nil {
		return nil
	}
	// 0o755: the image reads the files as another user.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", source, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch %s: %s", source, resp.Status)
	}
	gz, err := gzip.NewReader(bufio.NewReader(resp.Body))
	if err != nil {
		return fmt.Errorf("read %s: %w", source, err)
	}
	want := make(map[string]File, len(files))
	for _, f := range files {
		want["package/"+f.Name] = f
	}
	tr := tar.NewReader(gz)
	for len(want) > 0 {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", source, err)
		}
		f, ok := want[h.Name]
		if !ok || h.Typeflag != tar.TypeReg {
			continue
		}
		if err := write(dir, f, io.LimitReader(tr, maxFileSize)); err != nil {
			return err
		}
		delete(want, h.Name)
	}
	for name := range want {
		return fmt.Errorf("%w: %s is not in %s", ErrMismatch, strings.TrimPrefix(name, "package/"), source)
	}
	return nil
}

// write copies r to dir/f.Name through a temporary file, keeping it only if
// its sha256 is the pinned one.
func write(dir string, f File, r io.Reader) (err error) {
	tmp, err := os.CreateTemp(dir, f.Name+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), r)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return fmt.Errorf("write %s: %w", f.Name, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != f.SHA256 {
		return fmt.Errorf("%w: %s has sha256 %s, want %s", ErrMismatch, f.Name, got, f.SHA256)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, f.Name))
}
