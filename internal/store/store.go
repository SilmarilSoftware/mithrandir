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
	"sync"
	"sync/atomic"
	"time"

	"github.com/pressly/goose/v3"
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
	// a write transaction. Tests use it to check that a read costs a fixed
	// number of queries.
	OnQuery func()
	// ItemChunk is how many items a whole-library read takes per read
	// transaction. Zero means DefaultItemChunk.
	ItemChunk int
}

// Store is the database handle. It holds two pools on one file:
// db has a single connection and does every write, so writes wait their turn
// in Go rather than in SQLite's busy handler, which gives up after
// busy_timeout. rdb is a pool of connections that can only read; in WAL mode
// they never wait for the writer.
type Store struct {
	db    *sql.DB
	rdb   *sql.DB
	q     *db.Queries
	now   func() time.Time
	newID func() string
	path  string

	// Checkpoint settings; see checkpointPast. Fields so tests can shrink
	// them.
	checkpointWait time.Duration
	logLimit       int64
	logRetryStep   int64
	jobLogLimit    int64
	itemChunk      int
	unlinkedBatch  int
	onQuery        func()
	logRetryAt     atomic.Int64
	logBackoff     int64 // guarded by checkpointing
	checkpointing  sync.Mutex
}

const (
	busyTimeout = 5 * time.Second
	// maxLogSize is how large the write-ahead log may grow before a commit
	// stops to checkpoint it, and what SQLite trims the file to when the log
	// restarts.
	maxLogSize = 64 << 20
	// checkpointWait is how long a checkpoint waits for readers that began
	// before it. Requests read for milliseconds, so this covers them; a read
	// that runs longer blocks the checkpoint however long it waits.
	checkpointWait = 250 * time.Millisecond
	// logRetryStep is how much the log must grow after a blocked checkpoint
	// before the next try. It doubles with each try in a row that is
	// blocked, up to maxLogRetryStep.
	logRetryStep    = 16 << 20
	maxLogRetryStep = 1 << 30
	// idleReaders is how many read connections stay open between requests.
	idleReaders = 8
)

// Open opens or creates the SQLite file at path with WAL journaling, foreign
// keys and a busy timeout. It does not migrate; call Migrate.
func Open(ctx context.Context, path string, opts Options) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	busy := fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds())
	writer, err := openPool(ctx, path, "immediate",
		"journal_mode(WAL)", "foreign_keys(1)", busy, "synchronous(NORMAL)", fmt.Sprintf("journal_size_limit(%d)", maxLogSize))
	if err != nil {
		return nil, err
	}
	writer.SetMaxOpenConns(1)
	// The writer opened first, so the file is already in WAL mode here.
	readers, err := openPool(ctx, path, "", busy, "query_only(1)")
	if err != nil {
		_ = writer.Close()
		return nil, err
	}
	readers.SetMaxIdleConns(idleReaders)

	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	newID := opts.NewID
	if newID == nil {
		newID = newUUID
	}
	var dbtx db.DBTX = routed{w: writer, r: readers}
	if opts.OnQuery != nil {
		dbtx = countingDB{DBTX: dbtx, onQuery: opts.OnQuery}
	}
	return &Store{
		db: writer, rdb: readers, q: db.New(dbtx), now: now, newID: newID, path: path,
		checkpointWait: checkpointWait, logLimit: maxLogSize, logRetryStep: logRetryStep, jobLogLimit: 4 << 20,
		itemChunk: opts.ItemChunk, unlinkedBatch: unlinkedDetailsBatch, onQuery: opts.OnQuery,
	}, nil
}

// openPool opens a pool on the file whose connections each run the pragmas.
func openPool(ctx context.Context, path, txlock string, pragmas ...string) (*sql.DB, error) {
	q := url.Values{}
	for _, p := range pragmas {
		q.Add("_pragma", p)
	}
	if txlock != "" {
		q.Set("_txlock", txlock)
	}
	pool, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return pool, nil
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

// Path is the database file's path.
func (s *Store) Path() string { return s.path }

// Close closes the database. The writer closes last, so it is the one that
// folds the write-ahead log into the database file.
func (s *Store) Close() error { return errors.Join(s.rdb.Close(), s.db.Close()) }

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
func (s *Store) Ping(ctx context.Context) error {
	return errors.Join(s.db.PingContext(ctx), s.rdb.PingContext(ctx))
}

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
