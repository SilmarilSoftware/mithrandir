package store

import (
	"context"
	"fmt"
)

// CompactJobType is the job that compacts the database file. Its queue,
// "database", holds nothing else, so it never waits behind a sync.
const CompactJobType = "database.compact"

// DatabaseSpace is how large the database file is and how much of it is
// free pages: space SQLite keeps for later writes and that only Compact
// gives back to the disk.
type DatabaseSpace struct {
	FileBytes, FreeBytes int64
}

// DatabaseSpace reports the database file's size and its free pages. The
// write-ahead log is not counted.
func (a *Admin) DatabaseSpace(ctx context.Context) (DatabaseSpace, error) {
	var pageSize, pages, free int64
	for _, p := range []struct {
		pragma string
		into   *int64
	}{{"page_size", &pageSize}, {"page_count", &pages}, {"freelist_count", &free}} {
		if err := a.t.s.rdb.QueryRowContext(ctx, "PRAGMA "+p.pragma).Scan(p.into); err != nil {
			return DatabaseSpace{}, fmt.Errorf("read database %s: %w", p.pragma, err)
		}
	}
	return DatabaseSpace{FileBytes: pages * pageSize, FreeBytes: free * pageSize}, nil
}

// StartCompact queues a compaction owned by the admin, or returns the one
// already queued or running.
func (a *Admin) StartCompact(ctx context.Context) (JobRun, bool, error) {
	return a.t.EnqueueJobOnce(ctx, CompactJobType, nil)
}

// Compact rewrites the database file without its free pages (VACUUM), then
// checkpoints, so the file and its log shrink to the data's size. SQLite
// writes the new copy through the log first, so it needs free disk space
// about the size of the data; without it the VACUUM fails and the database
// stays as it was. It holds the write connection throughout, so other
// writes wait; reads go on.
func (s *Store) Compact(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "VACUUM"); err != nil {
		return fmt.Errorf("compact database: %w", err)
	}
	// The file is compact once VACUUM commits. A checkpoint that a reader
	// holds up, or that fails, only delays moving it out of the log: a
	// later commit's checkpoint finishes that.
	_, _ = s.Checkpoint(ctx)
	return nil
}
