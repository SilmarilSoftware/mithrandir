package loadtest

import (
	"fmt"
	"io"
	"slices"
	"time"
)

// Trend compares one run's timings with the median of earlier runs of the
// same library size, so the nightly perf suite can tell a real slowdown from
// a slow night. A night on a shared machine is noisy: with about 40 metrics,
// some are past any useful limit on most nights. A real slowdown stays, so a
// metric regresses only when several nights in a row are past the limit.
type Trend struct {
	// Window is how many of the latest runs before those nights make the
	// median.
	Window int
	// MinRuns is how many runs before those nights a metric needs before it
	// can regress.
	MinRuns int
	// Nights is how many runs in a row, this one included, must be past the
	// limit for a metric to regress.
	Nights int
	// MinSamples is how many samples a probe's p95 needs to count. The p95
	// of a few samples is only the slowest one. A probe whose calls outlasted
	// its beat counts with any number, or the slowest endpoints would be the
	// ones left out.
	MinSamples int
	// Worse is the fraction over the median that counts as slower, such as
	// 0.15.
	Worse float64
	// Phase and Probe are the least a phase or a probe's p95 must slow
	// down by to count, so a fast metric's jitter is never a regression.
	Phase, Probe time.Duration
}

// Metric is one timing of a run next to the median of the runs before it.
type Metric struct {
	Name   string
	Now    time.Duration
	Median time.Duration
	Runs   int
	// Slower is how many runs in a row, up to this one, were past the
	// limit. It counts up to Trend.Nights.
	Slower    int
	Regressed bool
}

// Change is how much slower Now is than Median, as a fraction.
func (m Metric) Change() float64 {
	if m.Median <= 0 {
		return 0
	}
	return float64(m.Now-m.Median) / float64(m.Median)
}

// Host is a run's host speed (Report.HostSpeed) next to the median of the
// runs before it that read one.
type Host struct {
	Now, Median float64
	Runs        int
	// Slow means the host ran more than Trend.Worse slower than usual, so
	// the run's timings say more about the host than about Mithrandir.
	Slow bool
}

// Change is how much longer the same work took on this run's host than on
// the median one, as a fraction.
func (h Host) Change() float64 {
	if h.Now <= 0 || h.Median <= 0 {
		return 0
	}
	return h.Median/h.Now - 1
}

// Compare lines up every phase and every probe's p95 in now with the same
// metric in history (oldest first) for runs of the same size. A run whose
// host ran slow (Host.Slow) never regresses, and an earlier one counts in
// neither the medians nor the nights in a row, so a busy shared machine
// neither fails a night nor moves the trend. Every run's host speed counts in
// the host's median, so if the machine itself changes, the baseline follows
// it.
func (t Trend) Compare(history []*Report, now *Report) (Host, []Metric) {
	var same []*Report
	for _, h := range history {
		if h.Movies == now.Movies && h.Shows == now.Shows && h.Embed == now.Embed {
			same = append(same, h)
		}
	}
	if most := t.Window + t.Nights - 1; len(same) > most {
		same = same[len(same)-most:]
	}
	host, same := t.host(same, now)
	var out []Metric
	add := func(name string, v time.Duration, floor time.Duration, past func(*Report) (time.Duration, bool)) {
		var vs []time.Duration
		for _, h := range same {
			if d, ok := past(h); ok {
				vs = append(vs, d)
			}
		}
		out = append(out, t.metric(name, v, vs, floor, !host.Slow))
	}
	for _, p := range now.Phases {
		add(p.Name, p.Took, t.Phase, func(h *Report) (time.Duration, bool) {
			for _, q := range h.Phases {
				if q.Name == p.Name {
					return q.Took, true
				}
			}
			return 0, false
		})
	}
	enough := func(p ProbeStats) bool { return p.Count >= t.MinSamples || p.fellBehind() }
	for _, p := range now.Probes {
		if !enough(p) {
			continue // The load test's own report still lists it.
		}
		add(p.Phase+" · "+p.Probe+" p95", p.P95, t.Probe, func(h *Report) (time.Duration, bool) {
			for _, q := range h.Probes {
				if q.Phase == p.Phase && q.Probe == p.Probe {
					return q.P95, enough(q)
				}
			}
			return 0, false
		})
	}
	return host, out
}

// metric compares now with the earlier values (oldest first), and when judge
// is set counts the runs in a row up to now that are past the limit. Those
// nights stay out of their own median.
func (t Trend) metric(name string, now time.Duration, earlier []time.Duration, floor time.Duration, judge bool) Metric {
	split := max(0, len(earlier)-(t.Nights-1))
	m := Metric{Name: name, Now: now, Median: median(earlier[:split]), Runs: split}
	if !judge || m.Runs < t.MinRuns {
		return m
	}
	for _, d := range slices.Backward(append(earlier[split:], now)) {
		if d-m.Median < floor || float64(d-m.Median) <= t.Worse*float64(m.Median) {
			break
		}
		m.Slower++
	}
	m.Regressed = m.Slower >= t.Nights
	return m
}

// host compares now's host speed with the median of the runs in window
// that read one, and returns the runs whose host was not slow.
func (t Trend) host(window []*Report, now *Report) (Host, []*Report) {
	var speeds []float64
	for _, h := range window {
		if h.HostSpeed > 0 {
			speeds = append(speeds, h.HostSpeed)
		}
	}
	host := Host{Now: now.HostSpeed, Median: medianOf(speeds), Runs: len(speeds)}
	slow := func(speed float64) bool {
		return host.Runs >= t.MinRuns && speed > 0 && host.Median/speed-1 > t.Worse
	}
	host.Slow = slow(now.HostSpeed)
	var usual []*Report
	for _, h := range window {
		if !slow(h.HostSpeed) {
			usual = append(usual, h)
		}
	}
	return host, usual
}

func median(vs []time.Duration) time.Duration {
	if len(vs) == 0 {
		return 0
	}
	s := slices.Clone(vs)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// TrendMarkdown writes the comparison as a table and marks what is slower and
// for how many runs in a row, or says the host ran slow.
func TrendMarkdown(w io.Writer, now *Report, host Host, ms []Metric) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }
	p("## Against earlier runs: %d movies, %d shows, %s embedder", now.Movies, now.Shows, now.Embed)
	p("")
	if host.Slow {
		p("The host itself ran %.0f%% slower than on earlier runs, so its shared machine was busy. This run is reported but not judged, and its timings stay out of later runs' medians.", 100*host.Change())
		p("")
	}
	p("| Metric | Now | Median | Runs | Change |")
	p("| --- | --- | --- | --- | --- |")
	if host.Now > 0 {
		change := "-"
		if host.Runs > 0 {
			change = fmt.Sprintf("%+.0f%%", 100*host.Change())
		}
		if host.Slow {
			change += " **slow host**"
		}
		p("| host speed | %.0f MiB/s | %.0f MiB/s | %d | %s |", host.Now, host.Median, host.Runs, change)
	}
	for _, m := range ms {
		change := "-"
		if m.Runs > 0 {
			change = fmt.Sprintf("%+.0f%%", 100*m.Change())
		}
		switch {
		case m.Regressed:
			change += fmt.Sprintf(" **slower, %d runs in a row**", m.Slower)
		case m.Slower > 0:
			change += fmt.Sprintf(" slower, run %d in a row", m.Slower)
		}
		p("| %s | %s | %s | %d | %s |", m.Name, m.Now.Round(time.Millisecond), m.Median.Round(time.Millisecond), m.Runs, change)
	}
}
