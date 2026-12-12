package store

import (
	"context"
	"os"
	"testing"
)

func TestCompactGivesFreePagesBackToTheDisk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 4 MB of rows, then dropped: the pages stay in the file, free.
	for _, q := range []string{
		"CREATE TABLE scratch (b BLOB)",
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1024) INSERT INTO scratch SELECT randomblob(4096) FROM n",
		"DROP TABLE scratch",
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Checkpoint(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := a.DatabaseSpace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.FreeBytes < 4<<20 || before.FileBytes <= before.FreeBytes {
		t.Fatalf("DatabaseSpace = %+v, want at least 4 MB free of a larger file", before)
	}

	if err := s.Compact(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := a.DatabaseSpace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// VACUUM also packs half-empty pages, so the file may end smaller still.
	if after.FreeBytes != 0 || after.FileBytes > before.FileBytes-before.FreeBytes {
		t.Errorf("DatabaseSpace after Compact = %+v, want no free pages and at most %d bytes", after, before.FileBytes-before.FreeBytes)
	}
	// The checkpoint moved the copy out of the log, so the file itself is
	// the smaller size, and the log is empty.
	if info, err := os.Stat(s.Path()); err != nil || info.Size() != after.FileBytes {
		t.Errorf("database file = %v, %v; want %d bytes", info, err, after.FileBytes)
	}
	if size := s.logSize(); size != 0 {
		t.Errorf("log = %d bytes after Compact, want 0", size)
	}
}

func TestOnlyOneCompactIsQueuedAtATime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, created, err := a.StartCompact(ctx)
	if err != nil || !created || first.Type != CompactJobType || first.Queue != "database" {
		t.Fatalf("StartCompact = %+v, %v, %v", first, created, err)
	}
	again, created, err := a.StartCompact(ctx)
	if err != nil || created || again.ID != first.ID {
		t.Errorf("StartCompact again = %+v, %v, %v; want the first run", again, created, err)
	}
}

func TestCompactAndSpaceReportAClosedDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DatabaseSpace(ctx); err == nil {
		t.Error("DatabaseSpace on a closed database = nil error")
	}
	if err := s.Compact(ctx); err == nil {
		t.Error("Compact on a closed database = nil error")
	}
}
