package catalog

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestDueSyncs(t *testing.T) {
	now := t0.Add(24 * time.Hour)
	never := store.ConnectionSync{ConnectionID: "never"}
	recent := store.ConnectionSync{ConnectionID: "recent", LastFinished: now.Add(-time.Hour)}
	exactly := store.ConnectionSync{ConnectionID: "exactly", LastFinished: now.Add(-6 * time.Hour)}
	old := store.ConnectionSync{ConnectionID: "old", LastFinished: now.Add(-20 * time.Hour)}
	queued := store.ConnectionSync{ConnectionID: "queued", LastFinished: now.Add(-20 * time.Hour), Active: true}
	firstRunning := store.ConnectionSync{ConnectionID: "first-running", Active: true}
	all := []store.ConnectionSync{never, recent, exactly, old, queued, firstRunning}

	tests := []struct {
		name     string
		conns    []store.ConnectionSync
		interval time.Duration
		want     []string
	}{
		{"never synced", []store.ConnectionSync{never}, 6 * time.Hour, []string{"never"}},
		{"synced recently", []store.ConnectionSync{recent}, 6 * time.Hour, nil},
		{"synced exactly one interval ago", []store.ConnectionSync{exactly}, 6 * time.Hour, []string{"exactly"}},
		{"synced long ago", []store.ConnectionSync{old}, 6 * time.Hour, []string{"old"}},
		{"sync already queued or running", []store.ConnectionSync{queued, firstRunning}, 6 * time.Hour, nil},
		{"a mix", all, 6 * time.Hour, []string{"never", "exactly", "old"}},
		{"a shorter interval", all, 30 * time.Minute, []string{"never", "recent", "exactly", "old"}},
		{"interval 0 turns the schedule off", all, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, c := range DueSyncs(tt.conns, now, tt.interval) {
				got = append(got, c.ConnectionID)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("DueSyncs = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNextSync(t *testing.T) {
	if got := NextSync(t0, 6*time.Hour); !got.Equal(t0.Add(6 * time.Hour)) {
		t.Errorf("NextSync = %v, want six hours after the last sync", got)
	}
	if got := NextSync(t0, 0); !got.IsZero() {
		t.Errorf("NextSync with the schedule off = %v, want zero", got)
	}
	if got := NextSync(time.Time{}, 6*time.Hour); !got.IsZero() {
		t.Errorf("NextSync before any sync = %v, want zero", got)
	}
}

func TestScheduleQueuesOneSyncPerDueConnection(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	token, err := e.sealer.Seal([]byte(e.fx.Server.AccessToken), connections.ServerTokenAD("conn-2"))
	if err != nil {
		t.Fatal(err)
	}
	conn2, err := e.tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "conn-2", MachineIdentifier: "second-server", Role: store.PlexRoleOwner,
		BaseURL: e.plexURL, EndpointKind: store.EndpointLocal, ServerTokenSealed: token, VerifiedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	// conn-1 last synced at t0 and conn-2 two hours later, both by hand.
	if run := e.sync(t); run.Status != store.JobSucceeded || run.Scheduled {
		t.Fatalf("manual sync = %+v", run)
	}
	*e.now = t0.Add(2 * time.Hour)
	if _, _, err := e.svc.StartSync(ctx, e.tn, conn2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}

	sched := &Schedule{
		Store: e.st, Catalog: e.svc,
		Clock: func() time.Time { return *e.now }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	tick := func(at time.Duration, want int) {
		t.Helper()
		*e.now = t0.Add(at)
		if n, err := sched.Tick(ctx); err != nil || n != want {
			t.Errorf("Tick at t0+%s = %d, %v; want %d queued", at, n, err, want)
		}
	}
	tick(5*time.Hour, 0)
	tick(6*time.Hour, 1) // conn-1 is due
	run, err := e.tn.ActiveJobRun(ctx, SyncJobType, []byte(e.conn.ID))
	if err != nil || !run.Scheduled || run.Status != store.JobQueued {
		t.Fatalf("conn-1's queued sync = %+v, %v; want a scheduled run", run, err)
	}
	tick(7*time.Hour, 0) // conn-1's sync has not run yet; conn-2 synced 5h ago
	tick(8*time.Hour, 1) // conn-2 is due
	tick(9*time.Hour, 0)

	if n, err := e.runner.Drain(ctx); err != nil || n != 2 {
		t.Fatalf("Drain = %d, %v; want both scheduled syncs to run", n, err)
	}
	if got, _ := e.tn.JobRun(ctx, run.ID); got.Status != store.JobSucceeded {
		t.Errorf("scheduled sync = %+v, want it to succeed like a manual one", got)
	}
	tick(10*time.Hour, 0) // both just finished
	tick(15*time.Hour, 2)
}

func TestScheduleFollowsTheStoredInterval(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// conn-1 last synced at t0, by hand.
	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("manual sync = %+v", run)
	}
	sched := &Schedule{
		Store: e.st, Catalog: e.svc,
		Clock: func() time.Time { return *e.now }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	tick := func(at time.Duration, want int) {
		t.Helper()
		*e.now = t0.Add(at)
		if n, err := sched.Tick(ctx); err != nil || n != want {
			t.Errorf("Tick at t0+%s = %d, %v; want %d queued", at, n, err, want)
		}
	}
	tick(time.Hour, 0) // the default six hours: not due yet
	if err := a.SetSyncInterval(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	tick(time.Hour, 1) // the new interval applies on the next tick
	if _, err := e.runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	tick(time.Hour+30*time.Minute, 0)
	tick(2*time.Hour, 1)
	if _, err := e.runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSyncInterval(ctx, 0); err != nil {
		t.Fatal(err)
	}
	tick(3*time.Hour, 0) // Off stops it
	tick(48*time.Hour, 0)
}
