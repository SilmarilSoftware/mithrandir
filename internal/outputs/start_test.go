package outputs

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

// startEnv is a store with one admin and an outputs service over it. Its
// clock moves on a second each time it is read, so job runs created one
// after another have increasing CreatedAt.
func startEnv(t *testing.T) (*Service, *store.Tenant) {
	t.Helper()
	ctx := context.Background()
	var mu sync.Mutex
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(time.Second)
		return now
	}
	st := storetest.Open(t, filepath.Join(t.TempDir(), "mithrandir.db"), store.Options{Clock: clock})
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st}, tn
}

// TestResyncWaitsForAnUpdateOrDeleteOfTheOutput checks which error a
// re-sync gets while each kind of job is active for the same output, and
// that another output's jobs do not block it.
func TestResyncWaitsForAnUpdateOrDeleteOfTheOutput(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, tn := startEnv(t)
	tests := []struct {
		name    string
		active  string // the job type already queued for the output
		payload string // the output it is queued for
		want    error
	}{
		{name: "update", active: UpdateJobType, payload: "o1", want: ErrUpdateRunning},
		{name: "delete", active: DeleteJobType, payload: "o2", want: ErrDeleteRunning},
		{name: "another output's delete", active: DeleteJobType, payload: "other", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tn.EnqueueJob(ctx, tt.active, []byte(tt.payload)); err != nil {
				t.Fatal(err)
			}
			id := tt.payload
			if tt.want == nil {
				id = "o3"
			}
			_, started, err := s.StartResync(ctx, tn, id)
			if !errors.Is(err, tt.want) || started != (tt.want == nil) {
				t.Errorf("StartResync = %v, %v; want started %v, %v", started, err, tt.want == nil, tt.want)
			}
		})
	}
}

// TestResyncNeverQueuesBehindADelete races a re-sync against a delete of
// the same output (issue #439). Either may win, but a re-sync must never be
// queued after the delete: the check for the delete and the enqueue share
// one transaction.
func TestResyncNeverQueuesBehindADelete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, tn := startEnv(t)
	for i := range 40 {
		id := fmt.Sprintf("o%d", i)
		var wg sync.WaitGroup
		var resyncErr, deleteErr error
		wg.Add(2)
		go func() { defer wg.Done(); _, _, resyncErr = s.StartResync(ctx, tn, id) }()
		go func() { defer wg.Done(); _, _, deleteErr = s.StartDelete(ctx, tn, id) }()
		wg.Wait()
		if deleteErr != nil {
			t.Fatalf("StartDelete = %v", deleteErr)
		}
		if errors.Is(resyncErr, ErrDeleteRunning) {
			continue
		}
		if resyncErr != nil {
			t.Fatalf("StartResync = %v", resyncErr)
		}
		resync, err := tn.ActiveJobRun(ctx, ResyncJobType, []byte(id))
		if err != nil {
			t.Fatal(err)
		}
		del, err := tn.ActiveJobRun(ctx, DeleteJobType, []byte(id))
		if err != nil {
			t.Fatal(err)
		}
		if !resync.CreatedAt.Before(del.CreatedAt) {
			t.Fatalf("output %s: re-sync queued at %v, after the delete at %v", id, resync.CreatedAt, del.CreatedAt)
		}
	}
}

// TestOutputJobsShareOneQueue guards what lets an update or delete be queued
// while a re-sync of the same output is queued or running: every output job
// waits on one queue, so the runner runs them one at a time, in the order
// queued, and they never write to Plex side by side (#439, #499).
func TestOutputJobsShareOneQueue(t *testing.T) {
	want := store.JobQueue(ResyncJobType)
	for _, typ := range []string{UpdateJobType, DeleteJobType, ApplyJobType, PullJobType} {
		if got := store.JobQueue(typ); got != want {
			t.Errorf("%s waits on queue %q, want %q with the re-sync", typ, got, want)
		}
	}
}

// TestPullWaitsForEveryOtherJobOfTheOutput checks which error a sync from
// Plex gets while each kind of job is active for the same output, and that
// a pull it can start wakes the runner.
func TestPullWaitsForEveryOtherJobOfTheOutput(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, tn := startEnv(t)
	woken := 0
	s.Wake = func() { woken++ }
	tests := []struct {
		active, payload string
		want            error
	}{
		{UpdateJobType, "o1", ErrUpdateRunning},
		{DeleteJobType, "o2", ErrDeleteRunning},
		{ResyncJobType, "o3", ErrResyncRunning},
	}
	for _, tt := range tests {
		if _, err := tn.EnqueueJob(ctx, tt.active, []byte(tt.payload)); err != nil {
			t.Fatal(err)
		}
		if _, started, err := s.StartPull(ctx, tn, tt.payload); !errors.Is(err, tt.want) || started {
			t.Errorf("StartPull during %s = %v, %v; want %v", tt.active, started, err, tt.want)
		}
	}
	if woken != 0 {
		t.Errorf("woke the runner %d times for refused pulls", woken)
	}
	if _, started, err := s.StartPull(ctx, tn, "o4"); err != nil || !started || woken != 1 {
		t.Fatalf("StartPull = %v, %v, woke %d; want started and one wake", started, err, woken)
	}
	if _, _, err := s.StartResync(ctx, tn, "o4"); !errors.Is(err, ErrPullRunning) {
		t.Errorf("StartResync during a pull = %v, want ErrPullRunning", err)
	}
}

func TestStartErrorWrapsAnythingElse(t *testing.T) {
	boom := errors.New("boom")
	if err := startError("start sync from Plex", boom); !errors.Is(err, boom) || err.Error() != "start sync from Plex: boom" {
		t.Errorf("startError = %v", err)
	}
}
