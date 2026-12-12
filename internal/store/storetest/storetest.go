// Package storetest gives tests outside internal/store a migrated database
// of their own without running every migration for each test. Migrating
// takes over a second under the race detector; copying a database the test
// binary migrated once takes milliseconds.
package storetest

import (
	"context"
	"database/sql"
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

// BreakTable makes every statement that names table fail, as a database
// gone bad would: the table is renamed away until restore puts it back,
// and the test's end does that too. It works through a connection of its
// own, so st needs no hook for it.
func BreakTable(t testing.TB, st *store.Store, table string) (restore func()) {
	t.Helper()
	conn, err := sql.Open("sqlite", "file:"+st.Path()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	rename := func(from, to string) error {
		_, err := conn.ExecContext(context.Background(), fmt.Sprintf("ALTER TABLE %q RENAME TO %q", from, to))
		return err
	}
	broken := table + "_broken"
	if err := rename(table, broken); err != nil {
		_ = conn.Close()
		t.Fatalf("break table %s: %v", table, err)
	}
	done := false
	restore = func() {
		if done {
			return
		}
		done = true
		if err := rename(broken, table); err != nil {
			t.Errorf("restore table %s: %v", table, err)
		}
		_ = conn.Close()
	}
	t.Cleanup(restore)
	return restore
}

// Tables lists st's tables, other than SQLite's own and the migration
// tool's.
func Tables(t testing.TB, st *store.Store) []string {
	t.Helper()
	conn, err := sql.Open("sqlite", "file:"+st.Path()+"?mode=ro&_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	rows, err := conn.QueryContext(context.Background(),
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// LeaveFreePages writes about n bytes to a new table and drops it, so the
// database file keeps that much as free pages, as a large delete or an
// upgrade that moved data leaves it. It works through a connection of its
// own.
func LeaveFreePages(t testing.TB, st *store.Store, n int) {
	t.Helper()
	conn, err := sql.Open("sqlite", "file:"+st.Path()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	for _, q := range []string{
		"CREATE TABLE scratch_free_pages (b BLOB)",
		fmt.Sprintf("WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d) "+
			"INSERT INTO scratch_free_pages SELECT randomblob(4096) FROM n", max(1, n/4096)),
		"DROP TABLE scratch_free_pages",
	} {
		if _, err := conn.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("leave free pages: %v", err)
		}
	}
}
