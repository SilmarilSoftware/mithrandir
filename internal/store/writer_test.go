package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// holdWrite opens a write transaction and returns once it holds the write
// lock. The returned func commits it.
func holdWrite(t *testing.T, s *Store) (release func()) {
	t.Helper()
	held, done, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		finished <- s.inTx(context.Background(), func(_ *sql.Tx, q *db.Queries) error {
			if err := q.UpsertAppSettings(context.Background(), db.UpsertAppSettingsParams{PlexClientIdentifier: "held", Now: 1}); err != nil {
				return err
			}
			close(held)
			<-done
			return nil
		})
	}()
	<-held
	return func() {
		t.Helper()
		close(done)
		if err := <-finished; err != nil {
			t.Fatalf("held write: %v", err)
		}
	}
}

func TestWritesQueueForOneConnection(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	ctx := context.Background()
	if got := s.db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("writer allows %d connections, want 1", got)
	}

	release := holdWrite(t, s)
	second := make(chan error, 1)
	go func() { second <- s.SaveAppSettings(ctx, AppSettings{PlexClientIdentifier: "second"}) }()
	// The second write waits for the connection in Go, where it cannot time
	// out the way SQLite's busy handler does.
	for s.db.Stats().WaitCount == 0 {
		runtime.Gosched()
	}
	select {
	case err := <-second:
		t.Fatalf("second write finished while the first held the lock: %v", err)
	default:
	}
	release()
	if err := <-second; err != nil {
		t.Fatalf("second write: %v", err)
	}
	got, err := s.AppSettings(ctx)
	if err != nil || got.PlexClientIdentifier != "second" {
		t.Fatalf("settings = %+v, %v; want the second write to land last", got, err)
	}
}

func TestReadsDoNotWaitForAWriter(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	ctx := context.Background()
	if err := s.SaveAppSettings(ctx, AppSettings{PlexClientIdentifier: "before"}); err != nil {
		t.Fatal(err)
	}
	release := holdWrite(t, s)
	defer release()

	got, err := s.AppSettings(ctx)
	if err != nil || got.PlexClientIdentifier != "before" {
		t.Fatalf("read beside an open write = %+v, %v; want the committed row", got, err)
	}
	err = s.inReadTx(ctx, func(q *db.Queries) error {
		_, err := q.GetAppSettings(ctx)
		return err
	})
	if err != nil {
		t.Fatalf("read transaction beside an open write: %v", err)
	}
}

func TestReadConnectionsCannotWrite(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	_, err := s.rdb.ExecContext(context.Background(),
		`INSERT INTO app_settings (id, plex_client_identifier, created_at, updated_at) VALUES (1, 'x', 1, 1)`)
	if err == nil || !strings.Contains(err.Error(), "readonly") {
		t.Fatalf("write on a read connection: err = %v, want a read-only error", err)
	}
}

// TestQueriesAreRoutedByWhatTheyDo checks the router against SQLite itself:
// a statement that opens a write transaction must go to the writer, and one
// that does not must not hold it.
func TestQueriesAreRoutedByWhatTheyDo(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	queries := generatedQueries(t)
	if len(queries) < 100 {
		t.Fatalf("found %d generated queries, want them all", len(queries))
	}
	slice := regexp.MustCompile(`/\*SLICE:\w+\*/\?`)
	param := regexp.MustCompile(`\?(\d+)`)
	for name, query := range queries {
		runnable := slice.ReplaceAllString(query, "NULL")
		n := 0
		for _, m := range param.FindAllStringSubmatch(runnable, -1) {
			if v, _ := strconv.Atoi(m[1]); v > n {
				n = v
			}
		}
		writes := opensWriteTransaction(t, s, runnable, make([]any, n))
		if got := readOnly(query); got == writes {
			t.Errorf("%s: readOnly = %v, but SQLite says writes = %v", name, got, writes)
		}
	}
}

func TestReadOnly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		query string
		want  bool
	}{
		{"SELECT 1", true},
		{"-- name: X :one\n\n  select 1", true},
		{"-- name: X :one\n-- more\nSELECT replace(title, 'a', 'b') FROM t", true},
		{"WITH a AS (SELECT 1) SELECT * FROM a", true},
		{"WITH a AS (SELECT 1) INSERT INTO t SELECT * FROM a", false},
		{"with a as (select 1) delete from t", false},
		{"INSERT INTO t VALUES (1) RETURNING id", false},
		{"UPDATE t SET a = 1", false},
		{"DELETE FROM t", false},
		{"PRAGMA wal_checkpoint(TRUNCATE)", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := readOnly(tt.query); got != tt.want {
			t.Errorf("readOnly(%q) = %v, want %v", tt.query, got, tt.want)
		}
	}
}

// opensWriteTransaction reports whether SQLite compiles query into a program
// that starts a write transaction.
func opensWriteTransaction(t *testing.T, s *Store, query string, args []any) bool {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), "EXPLAIN "+query, args...)
	if err != nil {
		t.Fatalf("explain %s: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	writes := false
	for rows.Next() {
		var addr, p1, p2, p3, p5 int
		var opcode string
		var p4, comment sql.NullString
		if err := rows.Scan(&addr, &opcode, &p1, &p2, &p3, &p4, &p5, &comment); err != nil {
			t.Fatal(err)
		}
		if opcode == "Transaction" && p2 != 0 {
			writes = true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return writes
}

// TestManyWritersAndReadersNeverSeeBusy counts in the settings row: every write
// adds one, so the total proves that each one landed. A reader holds one read
// transaction open across all of them.
func TestManyWritersAndReadersNeverSeeBusy(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	ctx := context.Background()
	const writers, readers, rounds = 16, 8, 40
	if err := s.SaveAppSettings(ctx, AppSettings{PlexClientIdentifier: "0"}); err != nil {
		t.Fatal(err)
	}

	reading, written, longRead := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		longRead <- s.inReadTx(ctx, func(q *db.Queries) error {
			before, err := q.GetAppSettings(ctx)
			if err != nil {
				return err
			}
			close(reading)
			<-written
			after, err := q.GetAppSettings(ctx)
			if err != nil {
				return err
			}
			if before.PlexClientIdentifier != "0" || after.PlexClientIdentifier != "0" {
				return fmt.Errorf("the long read saw %q then %q, want its own snapshot (0) both times", before.PlexClientIdentifier, after.PlexClientIdentifier)
			}
			return nil
		})
	}()
	<-reading

	var wg sync.WaitGroup
	errs := make(chan error, writers+readers)
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range rounds {
				var err error
				if i%2 == 0 {
					_, err = s.db.ExecContext(ctx, "UPDATE app_settings SET plex_client_identifier = plex_client_identifier + 1 WHERE id = 1")
				} else {
					err = s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
						row, err := q.GetAppSettings(ctx)
						if err != nil {
							return err
						}
						n, err := strconv.Atoi(row.PlexClientIdentifier)
						if err != nil {
							return err
						}
						return q.UpsertAppSettings(ctx, db.UpsertAppSettingsParams{PlexClientIdentifier: strconv.Itoa(n + 1), Now: int64(i)})
					})
				}
				if err != nil {
					errs <- fmt.Errorf("writer %d round %d: %w", w, i, err)
					return
				}
			}
		}()
	}
	for r := range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range rounds {
				if _, err := s.AppSettings(ctx); err != nil {
					errs <- fmt.Errorf("reader %d round %d: %w", r, i, err)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	close(written)
	if err := <-longRead; err != nil {
		t.Errorf("long read: %v", err)
	}
	got, err := s.AppSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := strconv.Itoa(writers * rounds); got.PlexClientIdentifier != want {
		t.Errorf("the count is %s after %s writes, so some were lost", got.PlexClientIdentifier, want)
	}
}

// fillLog writes rows until the write-ahead log is at least size bytes. It
// always writes one, so there is a row to read afterwards. A statement on its
// own never checkpoints; only a transaction's commit does.
func fillLog(t *testing.T, s *Store, size int64) {
	t.Helper()
	pad := strings.Repeat("x", 4000)
	for i := 0; i == 0 || s.logSize() < size; i++ {
		if err := s.SaveAppSettings(context.Background(), AppSettings{PlexClientIdentifier: pad + strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
}

// emptyLog checkpoints the log the migrations left, so a test starts at zero.
func emptyLog(t *testing.T, s *Store) {
	t.Helper()
	if done, err := s.Checkpoint(context.Background()); err != nil || !done {
		t.Fatalf("Checkpoint = %v, %v; want done", done, err)
	}
}

func TestCheckpointEmptiesTheLog(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	ctx := context.Background()
	fillLog(t, s, 64<<10)

	done, err := s.Checkpoint(ctx)
	if err != nil || !done {
		t.Fatalf("Checkpoint = %v, %v; want done", done, err)
	}
	if got := s.logSize(); got != 0 {
		t.Fatalf("log is %d bytes after a checkpoint, want 0", got)
	}
	// The data moved to the database file, and the busy timeout is back.
	if _, err := s.AppSettings(ctx); err != nil {
		t.Fatal(err)
	}
	var timeout int
	if err := s.db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 5000 {
		t.Fatalf("writer busy_timeout = %d, %v; want 5000 restored", timeout, err)
	}
}

func TestCheckpointGivesUpWhileAReaderNeedsTheLog(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	s.checkpointWait = 0
	ctx := context.Background()
	fillLog(t, s, 64<<10)

	// A reader that began before the next write still reads through the log.
	reading, finish, read := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		read <- s.inReadTx(ctx, func(q *db.Queries) error {
			if _, err := q.GetAppSettings(ctx); err != nil {
				return err
			}
			close(reading)
			<-finish
			return nil
		})
	}()
	<-reading
	if err := s.SaveAppSettings(ctx, AppSettings{PlexClientIdentifier: "newer"}); err != nil {
		t.Fatal(err)
	}

	done, err := s.Checkpoint(ctx)
	if err != nil || done {
		t.Fatalf("Checkpoint beside an old reader = %v, %v; want not done and no error", done, err)
	}
	if s.logSize() == 0 {
		t.Fatal("log was emptied under a reader")
	}
	close(finish)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if done, err := s.Checkpoint(ctx); err != nil || !done {
		t.Fatalf("Checkpoint after the reader left = %v, %v; want done", done, err)
	}
}

func TestLogIsCheckpointedOnceItPassesTheLimit(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	s.checkpointWait = 0
	s.logLimit, s.logRetryStep = 256<<10, 128<<10
	ctx := context.Background()
	emptyLog(t, s)
	write := func() {
		t.Helper()
		err := s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
			return q.UpsertAppSettings(ctx, db.UpsertAppSettingsParams{PlexClientIdentifier: strings.Repeat("y", 8000), Now: 1})
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Under the limit, commits leave the log alone.
	write()
	if s.logSize() == 0 {
		t.Fatal("log emptied below the limit")
	}
	// A commit that finds the log past the limit empties it.
	fillLog(t, s, s.logLimit)
	write()
	if got := s.logSize(); got != 0 {
		t.Fatalf("log is %d bytes after a commit past the limit, want 0", got)
	}

	// While a reader blocks the checkpoint, it is tried again only after the
	// log has grown by the retry step, not on every commit.
	reading, finish, read := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		read <- s.inReadTx(ctx, func(q *db.Queries) error {
			if _, err := q.GetAppSettings(ctx); err != nil {
				return err
			}
			close(reading)
			<-finish
			return nil
		})
	}()
	<-reading
	fillLog(t, s, s.logLimit)
	write()
	blockedAt := s.logRetryAt.Load()
	if blockedAt <= s.logLimit {
		t.Fatalf("after a blocked checkpoint the next try is at %d bytes, want past the limit %d", blockedAt, s.logLimit)
	}
	// Blocked again, it backs off twice as far.
	fillLog(t, s, blockedAt)
	write()
	if got := s.logRetryAt.Load(); got < blockedAt+2*s.logRetryStep {
		t.Fatalf("after a second blocked checkpoint the next try is at %d bytes, want at least %d", got, blockedAt+2*s.logRetryStep)
	}
	blockedAt = s.logRetryAt.Load()
	close(finish)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	write()
	if s.logSize() == 0 {
		t.Fatal("checkpoint retried before the log grew by the retry step")
	}
	fillLog(t, s, blockedAt)
	write()
	if got := s.logSize(); got != 0 {
		t.Fatalf("log is %d bytes after growing past the retry mark, want 0", got)
	}
	if got := s.logRetryAt.Load(); got != 0 {
		t.Fatalf("retry mark is %d after a checkpoint that finished, want 0", got)
	}
}

func TestFinishingAJobEmptiesALargeLog(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	s.checkpointWait = 0
	s.jobLogLimit = 64 << 10
	ctx := context.Background()
	emptyLog(t, s)
	run, err := s.EnqueueInstanceJob(ctx, "test.job", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ReceiveJob(ctx); err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	fillLog(t, s, s.jobLogLimit)
	if err := s.FinishJob(ctx, run.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := s.logSize(); got != 0 {
		t.Fatalf("log is %d bytes after a job finished, want 0", got)
	}
}

func TestCloseRemovesTheLog(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	fillLog(t, s, 64<<10)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("log still on disk after Close: %v", err)
	}
}
