package loadtest

import (
	"fmt"
	"io"
	"slices"
	"time"
)

// Trend compares one run's timings with the median of earlier runs of the
// same library size, so the nightly perf suite can tell a real slowdown from
// a slow night.
type Trend struct {
	// Window is how many of the latest earlier runs make the median.
	Window int
	// MinRuns is how many earlier runs a metric needs before it can regress.
	MinRuns int
	// Worse is the fraction over the median that counts as a regression,
	// such as 0.15.
	Worse float64
	// Phase and Probe are the least a phase or a probe's p95 must slow
	// down by to count, so a fast metric's jitter is never a regression.
	Phase, Probe time.Duration
}

// Metric is one timing of a run next to the median of the runs before it.
type Metric struct {
	Name      string
	Now       time.Duration
	Median    time.Duration
	Runs      int
	Regressed bool
}

// Change is how much slower Now is than Median, as a fraction.
func (m Metric) Change() float64 {
	if m.Median <= 0 {
		return 0
	}
	return float64(m.Now-m.Median) / float64(m.Median)
}

// Compare lines up every phase and every probe's p95 in now with the same
// metric in history (oldest first) for runs of the same size.
func (t Trend) Compare(history []*Report, now *Report) []Metric {
	var same []*Report
	for _, h := range history {
		if h.Movies == now.Movies && h.Shows == now.Shows && h.Embed == now.Embed {
			same = append(same, h)
		}
	}
	if len(same) > t.Window {
		same = same[len(same)-t.Window:]
	}
	var out []Metric
	add := func(name string, v time.Duration, floor time.Duration, past func(*Report) (time.Duration, bool)) {
		var vs []time.Duration
		for _, h := range same {
			if d, ok := past(h); ok {
				vs = append(vs, d)
			}
		}
		m := Metric{Name: name, Now: v, Median: median(vs), Runs: len(vs)}
		m.Regressed = m.Runs >= t.MinRuns && m.Now-m.Median >= floor && m.Change() > t.Worse
		out = append(out, m)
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
	for _, p := range now.Probes {
		add(p.Phase+" · "+p.Probe+" p95", p.P95, t.Probe, func(h *Report) (time.Duration, bool) {
			for _, q := range h.Probes {
				if q.Phase == p.Phase && q.Probe == p.Probe {
					return q.P95, true
				}
			}
			return 0, false
		})
	}
	return out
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

// TrendMarkdown writes the comparison as a table and marks what got slower.
func TrendMarkdown(w io.Writer, now *Report, ms []Metric) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }
	p("## Against earlier runs: %d movies, %d shows, %s embedder", now.Movies, now.Shows, now.Embed)
	p("")
	p("| Metric | Now | Median | Runs | Change |")
	p("| --- | --- | --- | --- | --- |")
	for _, m := range ms {
		change := "-"
		if m.Runs > 0 {
			change = fmt.Sprintf("%+.0f%%", 100*m.Change())
		}
		if m.Regressed {
			change += " **slower**"
		}
		p("| %s | %s | %s | %d | %s |", m.Name, m.Now.Round(time.Millisecond), m.Median.Round(time.Millisecond), m.Runs, change)
	}
}
