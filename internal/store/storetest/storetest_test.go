package storetest

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestOpenGivesEachTestAMigratedDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := Open(t, filepath.Join(t.TempDir(), "a.db"), store.Options{})
	if pending, err := a.HasPendingMigrations(ctx); err != nil || pending {
		t.Fatalf("HasPendingMigrations = %v, %v; want false", pending, err)
	}
	if _, err := a.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	// A second database starts empty: the copies share nothing.
	b := Open(t, filepath.Join(t.TempDir(), "nested", "b.db"), store.Options{})
	if _, err := b.UserByPlexUUID(ctx, "plex-a"); err == nil {
		t.Error("a user saved in one test database is in another")
	}
}

func TestBreakTableFailsStatementsUntilRestored(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := Open(t, filepath.Join(t.TempDir(), "a.db"), store.Options{})
	if tables := Tables(t, st); !slices.Contains(tables, "users") || slices.Contains(tables, "goose_db_version") {
		t.Errorf("Tables = %v, want users and no goose table", tables)
	}
	restore := BreakTable(t, st, "users")
	if _, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin}); err == nil {
		t.Fatal("CreateUser with users broken succeeded, want an error")
	}
	restore()
	if _, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin}); err != nil {
		t.Fatalf("CreateUser after restore: %v", err)
	}
}
