package index

import (
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestRemaining(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	running := func(done, total int64) *store.JobRun {
		return &store.JobRun{Status: store.JobRunning, StartedAt: start, ProgressDone: done, ProgressTotal: total}
	}
	queued := running(10, 100)
	queued.Status = store.JobQueued
	unstarted := running(10, 100)
	unstarted.StartedAt = time.Time{}
	for _, tc := range []struct {
		name    string
		run     *store.JobRun
		elapsed time.Duration
		want    time.Duration
	}{
		{"no job", nil, time.Minute, 0},
		{"queued", queued, time.Minute, 0},
		{"no start time", unstarted, time.Minute, 0},
		{"nothing embedded yet", running(0, 100), time.Minute, 0},
		{"too soon to tell", running(10, 100), 9 * time.Second, 0},
		{"all embedded", running(100, 100), time.Minute, 0},
		{"half done", running(50, 100), 100 * time.Second, 100 * time.Second},
		{"a tenth done", running(10, 100), time.Minute, 9 * time.Minute},
		{"rounded to the second", running(3, 10), 10 * time.Second, 23 * time.Second},
	} {
		if got := Remaining(tc.run, start.Add(tc.elapsed)); got != tc.want {
			t.Errorf("%s: Remaining = %v, want %v", tc.name, got, tc.want)
		}
	}
}
