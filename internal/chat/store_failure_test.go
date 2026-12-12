// The store-failure walks check error paths, not concurrency, and take
// minutes under the race detector, so make test leaves them out; make
// coverage, which CI runs on every change, runs them.

//go:build !race

package chat_test

import (
	"context"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

// TestTurnsRecordStoreFailures breaks each table in turn under a queued
// chat turn that drafts a proposal. The turn ends recorded as succeeded or
// failed with a reason, never by a panic.
func TestTurnsRecordStoreFailures(t *testing.T) {
	t.Parallel()
	script, err := fakellm.LoadFile("../../testdata/fakellm/chat-turn-draft.json")
	if err != nil {
		t.Fatal(err)
	}
	probe := setupTurn(t, script, store.AIProvider{ContextTokens: 8192})
	probe.stepsMayGoUnused = true
	for _, table := range storetest.Tables(t, probe.st) {
		if table == "job_runs" || table == "goqite" {
			continue // The queue itself: without it no job runs at all.
		}
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			e := setupTurn(t, script, store.AIProvider{ContextTokens: 8192})
			e.stepsMayGoUnused = true // A broken table can end the turn early.
			_, run, err := e.svc.Send(ctx, e.tn, e.conv.ID, "Make me a Buster Keaton collection")
			if err != nil {
				t.Fatal(err)
			}
			restore := storetest.BreakTable(t, e.st, table)
			e.drain(t)
			restore()
			if run, err = e.tn.JobRun(ctx, run.ID); err != nil {
				t.Fatal(err)
			}
			switch {
			case run.Status == store.JobFailed && run.Error == "":
				t.Errorf("turn failed with no reason")
			case strings.Contains(run.Error, "panicked"):
				t.Errorf("turn: %s", run.Error)
			case run.Status != store.JobFailed && run.Status != store.JobSucceeded && run.Status != store.JobQueued:
				t.Errorf("turn = %s, want it finished or waiting to retry", run.Status)
			}
		})
	}
}
