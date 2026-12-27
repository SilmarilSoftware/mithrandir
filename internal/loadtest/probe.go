package loadtest

import (
	"context"
	"slices"
	"sync"
	"time"
)

// sample is one timed call of a probe.
type sample struct {
	probe, phase string
	took         time.Duration
	failed       bool
}

// recorder keeps every probe sample, labelled with the phase it started in.
type recorder struct {
	mu      sync.Mutex
	phase   string
	samples []sample
	errs    map[string]string        // first error of each probe
	beats   map[string]time.Duration // how often each probe calls
}

func newRecorder() *recorder {
	return &recorder{errs: map[string]string{}, beats: map[string]time.Duration{}}
}

func (r *recorder) setPhase(p string) {
	r.mu.Lock()
	r.phase = p
	r.mu.Unlock()
}

func (r *recorder) currentPhase() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.phase
}

// time runs fn and records how long it took. A call that ctx cut off is
// not recorded.
func (r *recorder) time(ctx context.Context, probe string, fn func() error) {
	phase := r.currentPhase()
	start := time.Now()
	err := fn()
	took := time.Since(start)
	if ctx.Err() != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.samples = append(r.samples, sample{probe: probe, phase: phase, took: took, failed: err != nil})
	if err != nil && r.errs[probe] == "" {
		r.errs[probe] = err.Error()
	}
}

// probe calls the API on a fixed beat. A call that takes longer than the
// beat delays the next, so a slow endpoint shows as slow samples and never
// as a pile of calls.
type probe struct {
	name  string
	every time.Duration
	call  func(ctx context.Context) error
}

// runProbes runs each probe until ctx is done, and returns once all stop.
func runProbes(ctx context.Context, rec *recorder, probes []probe) (wait func()) {
	var wg sync.WaitGroup
	for _, p := range probes {
		rec.mu.Lock()
		rec.beats[p.name] = p.every
		rec.mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				next := time.Now().Add(p.every)
				rec.time(ctx, p.name, func() error { return p.call(ctx) })
				select {
				case <-ctx.Done():
				case <-time.After(time.Until(next)):
				}
			}
		}()
	}
	return wg.Wait
}

// ProbeStats summarizes one probe's samples in one phase.
type ProbeStats struct {
	Phase, Probe  string
	Count, Errors int
	P50, P95, Max time.Duration
	// Every is the beat the probe calls on. Reports from before it was
	// recorded have none.
	Every          time.Duration `json:",omitempty"`
	FirstErrorText string        `json:",omitempty"`
}

// fellBehind reports whether the probe's calls mostly took longer than its
// beat, so it has few samples because the endpoint is slow, not because the
// phase was short.
func (s ProbeStats) fellBehind() bool { return s.Every > 0 && s.P50 > s.Every }

// stats summarizes the samples by phase and probe, in the order phases and
// probes were first seen.
func (r *recorder) stats() []ProbeStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	type key struct{ phase, probe string }
	var order []key
	by := map[key][]sample{}
	for _, s := range r.samples {
		k := key{s.phase, s.probe}
		if _, ok := by[k]; !ok {
			order = append(order, k)
		}
		by[k] = append(by[k], s)
	}
	out := make([]ProbeStats, 0, len(order))
	for _, k := range order {
		ss := by[k]
		ds := make([]time.Duration, 0, len(ss))
		st := ProbeStats{Phase: k.phase, Probe: k.probe, Count: len(ss), Every: r.beats[k.probe]}
		for _, s := range ss {
			if s.failed {
				st.Errors++
			}
			ds = append(ds, s.took)
		}
		slices.Sort(ds)
		st.P50, st.P95, st.Max = quantile(ds, 0.5), quantile(ds, 0.95), ds[len(ds)-1]
		if st.Errors > 0 {
			st.FirstErrorText = r.errs[k.probe]
		}
		out = append(out, st)
	}
	return out
}

// quantile is the q-quantile of sorted durations, by nearest rank.
func quantile(sorted []time.Duration, q float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	i := int(q*float64(len(sorted))+0.5) - 1
	return sorted[max(0, min(i, len(sorted)-1))]
}
