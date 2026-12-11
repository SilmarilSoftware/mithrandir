// Package builtinmodel pins the files of the builtin embedding model
// (granite-embedding-small-english-r2) and fetches them. The files are not in the
// repository: `make model` and the Dockerfile fetch them from Source and check
// every sha256 against pins.sha256. This
// package has no ML dependencies, so the fetch tool builds quickly.
package builtinmodel

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Source is the pinned Hugging Face revision that carries the files: the
// ONNX export of ibm-granite/granite-embedding-small-english-r2 (see NOTICE). A
// file's URL is Source followed by its path in pins.sha256; a commit hash
// never changes what it resolves to.
const Source = "https://huggingface.co/onnx-community/granite-embedding-small-english-r2-ONNX/resolve/1dc7835ba0cb9c76a3618d0bf0c427c97671b3c8/"

// maxFileSize bounds each downloaded file.
const maxFileSize = 256 << 20

// File is one pinned file of the model: Path in the source, Name on disk.
type File struct {
	Path   string
	Name   string
	SHA256 string
}

//go:embed pins.sha256
var pins string

// Files returns the pinned files, in sha256sum's format order.
func Files() []File {
	var files []File
	for line := range strings.Lines(pins) {
		sum, p, ok := strings.Cut(strings.TrimSpace(line), "  ")
		if ok {
			files = append(files, File{Path: p, Name: path.Base(p), SHA256: sum})
		}
	}
	return files
}

// ErrMismatch wraps a missing file or one whose sha256 is not the pinned one.
var ErrMismatch = errors.New("builtinmodel: file does not match its pin")

// Verify checks that dir holds every file with its pinned sha256.
func Verify(dir string, files []File) error {
	for _, f := range files {
		file, err := os.Open(filepath.Join(dir, f.Name)) //nolint:gosec // G304: names come from the pinned file list, not from input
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

// Fetch downloads each file from source and writes it to dir, checking its
// sha256 before it takes its final name. It does nothing when dir already
// holds every file with its pinned sum.
func Fetch(ctx context.Context, client *http.Client, source, dir string, files []File) error {
	if Verify(dir, files) == nil {
		return nil
	}
	// 0o755: the image reads the files as another user.
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: the image reads the model as another user
		return fmt.Errorf("create %s: %w", dir, err)
	}
	for _, f := range files {
		if Verify(dir, []File{f}) == nil {
			continue
		}
		if err := fetchFile(ctx, client, source+f.Path, dir, f); err != nil {
			return err
		}
	}
	return nil
}

func fetchFile(ctx context.Context, client *http.Client, url, dir string, f File) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s is not at %s", ErrMismatch, f.Name, url)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	return write(dir, f, io.LimitReader(resp.Body, maxFileSize))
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
	if err := os.Chmod(tmp.Name(), 0o644); err != nil { //nolint:gosec // G302: model weights are public files the app user must read
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, f.Name))
}
