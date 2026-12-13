// The store-failure walks check error paths, not concurrency, and take
// minutes under the race detector, so make test leaves them out; make
// coverage, which CI runs on every change, runs them.

//go:build !race

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

// leaks are words that would show a store failure's detail to the browser.
var leaks = []string{"sqlite", "SQL", "no such table", "_broken"}

// TestStoreFailuresStayOnTheServer breaks each table in turn and calls every
// operation the API serves, as an admin with rows of their own behind every
// ID. However a store failure surfaces, the answer names nothing of it: a
// handler that cannot go on answers a bare 500 and logs why.
func TestStoreFailuresStayOnTheServer(t *testing.T) {
	t.Parallel()
	probe := newAuthEnv(t, testOrigin)
	tables := storetest.Tables(t, probe.st)
	ops := servedOperations(t, probe)
	if len(tables) < 20 {
		t.Fatalf("tables = %v, want the whole schema", tables)
	}
	for _, table := range tables {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			e := newAuthEnv(t, testOrigin)
			ids := e.rowsForEveryID(t)
			storetest.BreakTable(t, e.st, table)
			// Reads first, so writes that succeed cannot hide a row a read
			// would have reached.
			for _, unsafe := range []bool{false, true} {
				for _, op := range ops {
					if op.unsafe() != unsafe || walkSkips[op.key()] {
						continue
					}
					status, body := e.send(t, ids.admin.s, op.method, ids.url(op), op.body)
					if surely[table] == op.key() && status != http.StatusInternalServerError {
						t.Errorf("%s with %s broken = %d, want 500", op.key(), table, status)
					}
					raw, _ := json.Marshal(body)
					for _, w := range leaks {
						if strings.Contains(string(raw), w) {
							t.Errorf("%s = %d %s, which shows the store failure (%q)", op.key(), status, raw, w)
						}
					}
				}
			}
		})
	}
}

// surely names, for some tables, an operation that cannot answer without
// it, which shows the walk really breaks the table.
var surely = map[string]string{
	"managed_outputs": "GET /api/v1/outputs",
	"invitations":     "GET /api/v1/admin/invitations",
	"ai_providers":    "GET /api/v1/admin/model-providers",
}

// TestJobsRecordStoreFailures breaks each table in turn under a queue
// holding a sync and every outputs job. (Indexing needs an embedder these
// tests do not wire.) Each run ends recorded as succeeded or failed with a
// reason, never by a panic, and the runner itself keeps going.
func TestJobsRecordStoreFailures(t *testing.T) {
	t.Parallel()
	probe := newAuthEnv(t, testOrigin)
	for _, table := range storetest.Tables(t, probe.st) {
		if table == "job_runs" || table == "goqite" {
			continue // The queue itself: without it no job runs at all.
		}
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			e := newAuthEnv(t, testOrigin)
			ids := e.rowsForEveryID(t)
			r := ids.admin
			startEdit(t, e, r, store.ManagedOutput{ID: ids.byPath["outputs"]})
			newMedia, err := json.Marshal(map[string]any{"libraryId": r.libraryID, "itemIds": r.items[:2]})
			if err != nil {
				t.Fatal(err)
			}
			for _, j := range []struct{ jobType, payload string }{
				{catalog.SyncJobType, ids.byPath["connections"]},
				{catalog.SyncLibraryJobType, r.libraryID},
				{outputs.PullJobType, ids.byPath["outputs"]},
				{outputs.ResyncJobType, ids.byPath["outputs"]},
				{outputs.NewMediaJobType, string(newMedia)},
				{outputs.ApplyJobType, r.playlist},
				{outputs.ReconcileJobType, r.collection},
				{outputs.DeleteJobType, ids.byPath["outputs"]},
			} {
				if _, err := r.tn.EnqueueJob(ctx, j.jobType, []byte(j.payload)); err != nil {
					t.Fatal(err)
				}
			}
			runner := e.outputRunner(1)
			runner.Register(catalog.SyncJobType, e.catalog.Sync)
			runner.Register(catalog.SyncLibraryJobType, e.catalog.SyncLibrary)
			restore := storetest.BreakTable(t, e.st, table)
			if _, err := runner.Drain(ctx); err != nil {
				t.Fatalf("drain with %s broken: %v", table, err)
			}
			restore()
			runs, err := r.tn.JobRuns(ctx, 100)
			if err != nil {
				t.Fatal(err)
			}
			for _, run := range runs {
				switch {
				case run.Status != store.JobSucceeded && run.Status != store.JobFailed:
					t.Errorf("%s = %s, want it finished", run.Type, run.Status)
				case run.Status == store.JobFailed && run.Error == "":
					t.Errorf("%s failed with no reason", run.Type)
				case strings.Contains(run.Error, "panicked"):
					t.Errorf("%s: %s", run.Type, run.Error)
				}
			}
		})
	}
}
