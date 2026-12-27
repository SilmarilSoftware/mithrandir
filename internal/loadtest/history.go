package loadtest

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// DefaultJobHistory is how many finished jobs a run starts with: what an
// instance with a busy Plex webhook collects in weeks to months. Job history
// is never deleted, so a read that slows with it is slow on an old instance
// and fast on every new one, as Home once was.
const DefaultJobHistory = 20_000

// historyGap is the time between two seeded jobs.
const historyGap = 2 * time.Minute

// seedJobHistory writes n finished jobs of one user straight into the app's
// database, the newest just before end. They are the jobs a library sync
// leaves behind: mostly the sync that a Plex webhook starts and the index
// after it, now and then a full sync of the server and a categorization. Only
// the history is written, never the queue, so the app runs none of them.
func seedJobHistory(ctx context.Context, dbPath, userID, connectionID, libraryID string, n int, end time.Time) error {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_txlock=immediate&_pragma=busy_timeout(30000)&_pragma=foreign_keys(1)")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("seed job history: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	insert, err := tx.PrepareContext(ctx, `
		INSERT INTO job_runs (id, user_id, type, queue, status, message_id, payload, attempts,
			created_at, updated_at, started_at, finished_at, scheduled)
		VALUES (?1, ?2, ?3, ?4, 'succeeded', ?5, ?6, 1, ?7, ?8, ?7, ?8, 1)`)
	if err != nil {
		return fmt.Errorf("seed job history: %w", err)
	}
	defer func() { _ = insert.Close() }()
	for i := range n {
		jobType, queue, payload := "plex.sync_library", "plex", libraryID
		switch {
		case i%50 == 0:
			jobType, payload = "plex.sync", connectionID
		case i%50 == 1:
			jobType, queue = "proposals.categorize", "proposals"
		case i%2 == 1:
			jobType, queue = "index.library", "index"
		}
		// As long as the UUIDs and message IDs the app makes.
		id, message := fmt.Sprintf("load-history-%023d", i), fmt.Sprintf("m_%032d", i)
		finished := end.Add(-time.Duration(n-i) * historyGap)
		if _, err := insert.ExecContext(ctx, id, userID, jobType, queue, message, []byte(payload),
			finished.Add(-time.Second).UnixMilli(), finished.UnixMilli()); err != nil {
			return fmt.Errorf("seed job history: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("seed job history: %w", err)
	}
	return nil
}
