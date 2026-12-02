// Package store owns the SQLite database: opening it, migrating it, and every
// query. Other packages never run SQL themselves.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/pressly/goose/v3"
	"maragu.dev/goqite"
	_ "modernc.org/sqlite" // pure-Go SQLite driver, registered as "sqlite"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// ErrNotFound means the requested row does not exist.
var ErrNotFound = errors.New("not found")

// Options configures a Store.
type Options struct {
	// Clock returns the current time. Nil means time.Now.
	Clock func() time.Time
	// NewID returns a new row ID. Nil means a random UUID.
	NewID func() string
	// OnQuery, when set, is called for each statement a query runs outside
	// a transaction. Tests use it to check that a read costs a fixed number
	// of queries.
	OnQuery func()
}

// Store is the database handle.
type Store struct {
	db    *sql.DB
	q     *db.Queries
	queue *goqite.Queue
	now   func() time.Time
	newID func() string
}

// Open opens or creates the SQLite file at path with WAL journaling, foreign
// keys and a busy timeout. It does not migrate; call Migrate.
func Open(ctx context.Context, path string, opts Options) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	q := url.Values{}
	for _, p := range []string{"journal_mode(WAL)", "foreign_keys(1)", "busy_timeout(5000)", "synchronous(NORMAL)"} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + q.Encode()

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	newID := opts.NewID
	if newID == nil {
		newID = newUUID
	}
	var dbtx db.DBTX = sqlDB
	if opts.OnQuery != nil {
		dbtx = countingDB{DBTX: sqlDB, onQuery: opts.OnQuery}
	}
	return &Store{db: sqlDB, q: db.New(dbtx), queue: newJobQueue(sqlDB), now: now, newID: newID}, nil
}

// countingDB calls onQuery before each statement it runs.
type countingDB struct {
	db.DBTX
	onQuery func()
}

func (c countingDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	c.onQuery()
	return c.DBTX.ExecContext(ctx, query, args...)
}

func (c countingDB) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	c.onQuery()
	return c.DBTX.PrepareContext(ctx, query)
}

func (c countingDB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	c.onQuery()
	return c.DBTX.QueryContext(ctx, query, args...)
}

func (c countingDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	c.onQuery()
	return c.DBTX.QueryRowContext(ctx, query, args...)
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Migrate applies every pending embedded migration, then fills the search
// titles SQL cannot compute (migration 0024). Running it again is a no-op.
func (s *Store) Migrate(ctx context.Context) error {
	p, err := newProvider(s.db)
	if err != nil {
		return err
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return s.fillSearchTitles(ctx)
}

// Ping checks that the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// HasPendingMigrations reports whether any embedded migration is not applied.
func (s *Store) HasPendingMigrations(ctx context.Context) (bool, error) {
	p, err := newProvider(s.db)
	if err != nil {
		return false, err
	}
	pending, err := p.HasPending(ctx)
	if err != nil {
		return false, fmt.Errorf("check pending migrations: %w", err)
	}
	return pending, nil
}

// SchemaVersion returns the version of the last applied migration.
func (s *Store) SchemaVersion(ctx context.Context) (int64, error) {
	p, err := newProvider(s.db)
	if err != nil {
		return 0, err
	}
	v, err := p.GetDBVersion(ctx)
	if err != nil {
		return 0, fmt.Errorf("schema version: %w", err)
	}
	return v, nil
}

func newProvider(sqlDB *sql.DB) (*goose.Provider, error) {
	fsys, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, fmt.Errorf("migrations: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, sqlDB, fsys)
	if err != nil {
		return nil, fmt.Errorf("migrations: %w", err)
	}
	return p, nil
}

// fromMillis converts a stored UTC Unix millisecond timestamp.
func fromMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }
