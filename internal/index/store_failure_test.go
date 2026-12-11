// The store-failure walks check error paths, not concurrency, and take
// minutes under the race detector, so make test leaves them out; make
// coverage, which CI runs on every change, runs them.

//go:build !race

package index

import (
	"context"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

// TestIndexRecordsStoreFailures breaks each table in turn under a queued
// index run. The run ends recorded as succeeded or failed with a reason,
// never by a panic.
func TestIndexRecordsStoreFailures(t *testing.T) {
	t.Parallel()
	probe := setup(t, nil)
	for _, table := range storetest.Tables(t, probe.st) {
		if table == "job_runs" || table == "goqite" {
			continue // The queue itself: without it no job runs at all.
		}
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
			if _, _, err := e.cat.StartSync(ctx, e.tn, e.conn.ID); err != nil {
				t.Fatal(err)
			}
			// The sync, which queues the index run behind it.
			if ran, err := e.runner.RunNext(ctx); err != nil || !ran {
				t.Fatalf("sync = %v, %v", ran, err)
			}
			restore := storetest.BreakTable(t, e.st, table)
			e.drain(t)
			restore()
			runs := e.indexRuns(t)
			if len(runs) != 1 {
				t.Fatalf("index runs = %+v, want one", runs)
			}
			switch run := runs[0]; {
			case run.Status == store.JobFailed && run.Error == "":
				t.Errorf("index failed with no reason")
			case strings.Contains(run.Error, "panicked"):
				t.Errorf("index: %s", run.Error)
			case run.Status != store.JobFailed && run.Status != store.JobSucceeded && run.Status != store.JobQueued:
				t.Errorf("index = %s, want it finished or waiting to retry", run.Status)
			}
		})
	}
}
