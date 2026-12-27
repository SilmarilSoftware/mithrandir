package loadtest

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestQuantile(t *testing.T) {
	ms := func(ns ...int) []time.Duration {
		out := make([]time.Duration, len(ns))
		for i, n := range ns {
			out[i] = time.Duration(n) * time.Millisecond
		}
		return out
	}
	tests := []struct {
		name   string
		sorted []time.Duration
		q      float64
		want   time.Duration
	}{
		{"empty", nil, 0.5, 0},
		{"one", ms(7), 0.95, 7 * time.Millisecond},
		{"median of ten", ms(1, 2, 3, 4, 5, 6, 7, 8, 9, 10), 0.5, 5 * time.Millisecond},
		{"p95 of twenty", ms(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20), 0.95, 19 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quantile(tt.sorted, tt.q); got != tt.want {
				t.Errorf("quantile = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRecorderStats(t *testing.T) {
	rec := newRecorder()
	ctx := context.Background()
	rec.setPhase("sync")
	rec.beats["home"] = 2 * time.Second
	rec.time(ctx, "home", func() error { return nil })
	rec.time(ctx, "home", func() error { return errors.New("status 500") })
	rec.setPhase("index")
	rec.time(ctx, "home", func() error { return nil })
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	rec.time(cancelled, "home", func() error { return cancelled.Err() })

	got := rec.stats()
	if len(got) != 2 {
		t.Fatalf("stats = %+v, want one row per phase; the call cut off by shutdown is left out", got)
	}
	if s := got[0]; s.Phase != "sync" || s.Every != 2*time.Second || s.Count != 2 || s.Errors != 1 || s.FirstErrorText != "status 500" {
		t.Errorf("sync row = %+v", s)
	}
	if s := got[1]; s.Phase != "index" || s.Count != 1 || s.Errors != 0 || s.FirstErrorText != "" {
		t.Errorf("index row = %+v", s)
	}
}
