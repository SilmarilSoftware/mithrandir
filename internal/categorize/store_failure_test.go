// The store-failure walks check error paths, not concurrency, and take
// minutes under the race detector, so make test leaves them out; make
// coverage, which CI runs on every change, runs them.

//go:build !race

package categorize

import (
	"context"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

// TestRunsRecordStoreFailures breaks each table in turn under the
// categorize run a sync queues. Every run ends recorded as succeeded or
// failed with a reason, or waiting to retry, never by a panic.
func TestRunsRecordStoreFailures(t *testing.T) {
	t.Parallel()
	probe := setup(t, store.PlexRoleOwner)
	for _, table := range storetest.Tables(t, probe.st) {
		if table == "job_runs" || table == "goqite" {
			continue // The queue itself: without it no job runs at all.
		}
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			e := setup(t, store.PlexRoleOwner,
				answer(harbor, dropped), answer(glimmer, dropped), answer(dev, dropped),
				answer(eli, dropped), answer(tide, dropped), answer(rewatch, dropped))
			if _, _, err := e.cat.StartSync(ctx, e.tn, e.conn.ID); err != nil {
				t.Fatal(err)
			}
			// The sync, which queues the categorize run behind it.
			if ran, err := e.runner.RunNext(ctx); err != nil || !ran {
				t.Fatalf("sync = %v, %v", ran, err)
			}
			restore := storetest.BreakTable(t, e.st, table)
			e.drain(t)
			restore()
			runs, err := e.tn.JobRuns(ctx, 100)
			if err != nil {
				t.Fatal(err)
			}
			for _, run := range runs {
				switch {
				case run.Status == store.JobFailed && run.Error == "":
					t.Errorf("%s failed with no reason", run.Type)
				case strings.Contains(run.Error, "panicked"):
					t.Errorf("%s: %s", run.Type, run.Error)
				case run.Status != store.JobFailed && run.Status != store.JobSucceeded && run.Status != store.JobQueued:
					t.Errorf("%s = %s, want it finished or waiting to retry", run.Type, run.Status)
				}
			}
		})
	}
}
