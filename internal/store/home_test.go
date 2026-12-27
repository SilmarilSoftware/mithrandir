package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

// Home reports the latest finished job of each type and payload it was asked
// for, whatever order the jobs were queued in, and only the user's own.
func TestHomeLastFinishedJobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)

	// queue records a job; finish ends it at t0 plus the minutes.
	queue := func(tn *Tenant, jobType, payload string) string {
		t.Helper()
		run, err := tn.EnqueueJob(ctx, jobType, []byte(payload))
		if err != nil {
			t.Fatal(err)
		}
		return run.ID
	}
	finish := func(id string, minutes int, failure string) {
		t.Helper()
		*now = t0.Add(time.Duration(minutes) * time.Minute)
		if err := s.FinishJob(ctx, id, failure); err != nil {
			t.Fatal(err)
		}
	}

	// Queued first, finished last: the finish decides.
	slow, quick := queue(tn, "index.library", "lib-1"), queue(tn, "index.library", "lib-1")
	finish(quick, 1, "")
	finish(slow, 5, "")
	// Another library's index, whose latest run failed.
	ok, failed := queue(tn, "index.library", "lib-2"), queue(tn, "index.library", "lib-2")
	finish(ok, 2, "")
	finish(failed, 3, "model offline")
	// Two that finished in the same millisecond: the higher ID wins.
	tieA, tieB := queue(tn, "plex.sync", "conn-1"), queue(tn, "plex.sync", "conn-1")
	finish(tieB, 4, "")
	finish(tieA, 4, "")
	// Never listed: a type not asked for, one still queued, and another
	// user's later run of the same type and payload.
	finish(queue(tn, "chat.turn", "conv-1"), 6, "")
	queued := queue(tn, "index.library", "lib-1")
	finish(queue(other, "index.library", "lib-1"), 7, "")

	h, err := tn.Home(ctx, "index.library", "plex.sync")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range h.LastFinished {
		got = append(got, r.ID)
	}
	if want := []string{failed, max(tieA, tieB), slow}; !slices.Equal(got, want) {
		t.Errorf("LastFinished = %v, want %v, oldest finish first", got, want)
	}
	if len(h.ActiveJobs) != 1 || h.ActiveJobs[0].ID != queued {
		t.Errorf("ActiveJobs = %+v, want only %s", h.ActiveJobs, queued)
	}

	h, err = tn.Home(ctx)
	if err != nil || len(h.LastFinished) != 0 {
		t.Errorf("Home asked for no types = %+v, %v; want no finished jobs", h.LastFinished, err)
	}
}
