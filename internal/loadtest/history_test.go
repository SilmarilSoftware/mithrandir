package loadtest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestSeedJobHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "mithrandir.db")
	st, err := store.Open(ctx, path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Username: "a", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	end := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	if err := seedJobHistory(ctx, path, u.ID, "conn-1", "lib-1", 200, end); err != nil {
		t.Fatal(err)
	}

	// The app reads them as its own history: Home finds the last of each
	// kind, all before end, and nothing waits to run.
	h, err := tn.Home(ctx, index.JobType, categorize.JobType, catalog.SyncJobType, catalog.SyncLibraryJobType)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range h.LastFinished {
		got[r.Type] = string(r.Payload)
		if !r.FinishedAt.Before(end) || r.Status != store.JobSucceeded {
			t.Errorf("%s finished %v with status %s, want a success before %v", r.Type, r.FinishedAt, r.Status, end)
		}
	}
	want := map[string]string{index.JobType: "lib-1", categorize.JobType: "lib-1", catalog.SyncJobType: "conn-1", catalog.SyncLibraryJobType: "lib-1"}
	if len(h.LastFinished) != len(want) {
		t.Errorf("last finished = %v, want one of each of %v", got, want)
	}
	for typ, payload := range want {
		if got[typ] != payload {
			t.Errorf("last %s is for %q, want %q", typ, got[typ], payload)
		}
	}
	queues, err := st.ReadyJobQueues(ctx)
	if err != nil || len(queues) != 0 || len(h.ActiveJobs) != 0 {
		t.Errorf("queues = %v (%v), active = %v; want nothing to run", queues, err, h.ActiveJobs)
	}
	tables, err := countTables(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tb := range tables {
		if tb.Name == "job_runs" && tb.Rows != 200 {
			t.Errorf("job_runs holds %d rows, want 200", tb.Rows)
		}
	}
}
