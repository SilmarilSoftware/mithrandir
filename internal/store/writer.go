package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// routed runs each statement issued outside a transaction on the pool that
// fits it: reads on a read connection, everything else on the writer.
type routed struct{ w, r *sql.DB }

func (d routed) pool(query string) *sql.DB {
	if readOnly(query) {
		return d.r
	}
	return d.w
}

func (d routed) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.pool(query).ExecContext(ctx, query, args...)
}

func (d routed) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return d.pool(query).PrepareContext(ctx, query)
}

func (d routed) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.pool(query).QueryContext(ctx, query, args...)
}

func (d routed) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return d.pool(query).QueryRowContext(ctx, query, args...)
}

// writeKeyword finds a data-changing statement after a WITH clause.
var writeKeyword = regexp.MustCompile(`(?i)\b(?:INSERT|UPDATE|DELETE|REPLACE)\s`)

// readOnly reports whether a statement only reads. It errs towards false:
// a read sent to the writer only waits its turn, while a write sent to a
// read connection fails. TestQueriesAreRoutedByWhatTheyDo checks it against
// SQLite for every generated query.
func readOnly(query string) bool {
	for {
		query = strings.TrimLeft(query, " \t\r\n")
		if !strings.HasPrefix(query, "--") {
			break
		}
		_, rest, ok := strings.Cut(query, "\n")
		if !ok {
			return false
		}
		query = rest
	}
	word := query
	if i := strings.IndexFunc(query, func(r rune) bool { return r < 'A' || (r > 'Z' && r < 'a') || r > 'z' }); i >= 0 {
		word = query[:i]
	}
	switch strings.ToUpper(word) {
	case "SELECT":
		return true
	case "WITH":
		return !writeKeyword.MatchString(query)
	}
	return false
}

// Checkpoint copies the write-ahead log into the database file and empties
// it. done is false when a reader still needed the log after checkpointWait;
// what could be copied was, and a later call finishes the job.
//
// It runs on the write connection, so writes wait while it does. Reads go
// on: SQLite only makes the checkpoint wait for those that began before it.
func (s *Store) Checkpoint(ctx context.Context) (done bool, err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return false, fmt.Errorf("checkpoint: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// A checkpoint waits for readers under busy_timeout. Shorten it, so a
	// long read cannot hold every write up for the full timeout.
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", s.checkpointWait.Milliseconds())); err != nil {
		return false, fmt.Errorf("checkpoint: %w", err)
	}
	defer func() {
		restore := fmt.Sprintf("PRAGMA busy_timeout = %d", busyTimeout.Milliseconds())
		if _, rerr := conn.ExecContext(context.WithoutCancel(ctx), restore); rerr != nil {
			// Drop the connection rather than keep it with the short timeout.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	var busy, frames, moved int
	if err := conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &moved); err != nil {
		return false, fmt.Errorf("checkpoint: %w", err)
	}
	return busy == 0, nil
}

// checkpointPast checkpoints when the log file is at least limit bytes. With
// readers always arriving, SQLite's own checkpoints never get to restart the
// log, and it grows without bound: 6.5 GB during one 50,000-film sync.
//
// A checkpoint that a long read blocks holds writes up for checkpointWait and
// gains little. So after one, the next try waits until the log has grown by
// logRetryStep, and that step doubles each time a try is blocked again: a
// read that runs for a minute costs writers a few short waits, not one a
// commit. Errors are dropped: the log is still valid, and a later commit
// tries again.
func (s *Store) checkpointPast(ctx context.Context, limit int64) {
	size := s.logSize()
	if size < limit || size < s.logRetryAt.Load() || !s.checkpointing.TryLock() {
		return
	}
	defer s.checkpointing.Unlock()
	if done, err := s.Checkpoint(ctx); err != nil || !done {
		s.logBackoff = min(max(2*s.logBackoff, s.logRetryStep), maxLogRetryStep)
		s.logRetryAt.Store(size + s.logBackoff)
		return
	}
	s.logBackoff = 0
	s.logRetryAt.Store(0)
}

// logSize returns the size of the write-ahead log file in bytes.
func (s *Store) logSize() int64 {
	info, err := os.Stat(s.path + "-wal")
	if err != nil {
		return 0
	}
	return info.Size()
}
