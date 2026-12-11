package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// migratedDB is the bytes of a database file that every migration has run
// on. Migrating takes over a second under the race detector, so the
// package's tests migrate once and each starts from a copy.
var migratedDB = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "store-template-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "template.db")
	ctx := context.Background()
	s, err := Open(ctx, path, Options{})
	if err != nil {
		return nil, err
	}
	if err := s.Migrate(ctx); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	// Closing folds the write-ahead log into the file, so the file alone
	// is the whole database.
	if err := s.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// openTest opens a migrated database of the test's own.
func openTest(t *testing.T, now func() time.Time) *Store {
	t.Helper()
	data, err := migratedDB()
	if err != nil {
		t.Fatalf("migrate template database: %v", err)
	}
	path := filepath.Join(t.TempDir(), "mithrandir.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), path, Options{Clock: now})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestOpenSetsPragmas(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	ctx := context.Background()

	tests := []struct {
		pragma string
		want   string
	}{
		{"journal_mode", "wal"},
		{"foreign_keys", "1"},
		{"busy_timeout", "5000"},
	}
	for _, tt := range tests {
		var got string
		if err := s.db.QueryRowContext(ctx, "PRAGMA "+tt.pragma).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", tt.pragma, err)
		}
		if got != tt.want {
			t.Errorf("PRAGMA %s = %q, want %q", tt.pragma, got, tt.want)
		}
	}
}

func TestMigrateIsSafeToRunTwice(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	ctx := context.Background()
	if pending, err := s.HasPendingMigrations(ctx); err != nil || pending {
		t.Fatalf("HasPendingMigrations on a test database = %v, %v; want false", pending, err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if v < 1 {
		t.Errorf("SchemaVersion = %d, want at least 1", v)
	}
}

func TestMigrationsGoDownAndUpAgain(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	ctx := context.Background()
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 0); err != nil {
		t.Fatalf("DownTo(0): %v", err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'app_settings'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("app_settings still exists after migrating down to 0")
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate after down: %v", err)
	}
}

func TestAppSettings(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 23, 10, 0, 0, 123_000_000, time.FixedZone("PST", -8*3600))
	now := t0
	s := openTest(t, func() time.Time { return now })
	ctx := context.Background()

	if _, err := s.AppSettings(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AppSettings on an empty database: err = %v, want ErrNotFound", err)
	}

	if err := s.SaveAppSettings(ctx, AppSettings{PlexClientIdentifier: "client-1"}); err != nil {
		t.Fatalf("SaveAppSettings: %v", err)
	}
	got, err := s.AppSettings(ctx)
	if err != nil {
		t.Fatalf("AppSettings: %v", err)
	}
	want := AppSettings{PlexClientIdentifier: "client-1", CreatedAt: t0.UTC().Truncate(time.Millisecond), UpdatedAt: t0.UTC().Truncate(time.Millisecond)}
	if got != want {
		t.Errorf("AppSettings = %+v, want %+v", got, want)
	}

	// Timestamps are stored as UTC Unix milliseconds.
	var created, updated int64
	if err := s.db.QueryRowContext(ctx, "SELECT created_at, updated_at FROM app_settings").Scan(&created, &updated); err != nil {
		t.Fatal(err)
	}
	if created != t0.UnixMilli() || updated != t0.UnixMilli() {
		t.Errorf("stored timestamps = %d, %d, want %d", created, updated, t0.UnixMilli())
	}

	// A second save updates the row, keeps created_at and moves updated_at.
	now = t0.Add(time.Hour)
	if err := s.SaveAppSettings(ctx, AppSettings{PlexClientIdentifier: "client-2"}); err != nil {
		t.Fatalf("second SaveAppSettings: %v", err)
	}
	got, err = s.AppSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlexClientIdentifier != "client-2" || !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(now.UTC().Truncate(time.Millisecond)) {
		t.Errorf("after second save AppSettings = %+v", got)
	}
}

func TestAppSettingsRejectsEmptyIdentifier(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	if err := s.SaveAppSettings(context.Background(), AppSettings{}); err == nil {
		t.Error("SaveAppSettings with an empty identifier succeeded, want an error")
	}
}
