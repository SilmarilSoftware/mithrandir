// Package storetest gives tests outside internal/store a migrated database
// of their own without running every migration for each test. Migrating
// takes over a second under the race detector; copying a database the test
// binary migrated once takes milliseconds.
package storetest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// migrated is the bytes of a database file that every migration has run on.
var migrated = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "storetest-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "template.db")
	ctx := context.Background()
	st, err := store.Open(ctx, path, store.Options{})
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(ctx); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	// Closing folds the write-ahead log into the file, so the file alone
	// is the whole database.
	if err := st.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path) //nolint:gosec // G304: the path is a temporary directory this function made
})

// Write writes a migrated database file to path, creating its directory.
func Write(path string) error {
	data, err := migrated()
	if err != nil {
		return fmt.Errorf("migrate template database: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// Open opens a migrated database at path, which must not exist yet, and
// closes it when the test ends.
func Open(t testing.TB, path string, opts store.Options) *store.Store {
	t.Helper()
	if err := Write(path); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), path, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
