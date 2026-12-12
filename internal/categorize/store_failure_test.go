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

// TestRecountsReportStoreFailures checks that a recount Status asked for
// reports a store failure, from QueueAskedRecounts and through RunRecounts'
// onError, rather than dropping it silently.
func TestRecountsReportStoreFailures(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"users", "job_runs"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			e := setup(t, store.PlexRoleOwner)
			e.sync(t)
			lib := e.library(t)
			ask := func() {
				t.Helper()
				if st, err := e.svc.Status(ctx, e.tn, lib.ID); err != nil || !st.Stale {
					t.Fatalf("Status = %+v, %v; want stale", st, err)
				}
			}
			ask()
			restore := storetest.BreakTable(t, e.st, table)
			defer func() { restore() }()
			if err := e.svc.QueueAskedRecounts(ctx); err == nil {
				t.Errorf("QueueAskedRecounts with %s broken = nil, want an error", table)
			}

			restore()
			ask()
			restore = storetest.BreakTable(t, e.st, table)
			failed := make(chan error, 1)
			runCtx, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); e.svc.RunRecounts(runCtx, func(err error) { failed <- err }) }()
			if err := <-failed; err == nil {
				t.Error("onError got nil")
			}
			cancel()
			<-done
		})
	}
}
