package loadtest

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func rep(movies int, sync, browseP95 time.Duration) *Report {
	return &Report{
		Movies: movies, Embed: EmbedFake,
		Phases: []Phase{{Name: "sync", Took: sync}},
		Probes: []ProbeStats{{Phase: "sync", Probe: "browse", Count: 20, P95: browseP95}},
	}
}

func TestTrendFlagsOnlyLastingSlowdowns(t *testing.T) {
	trend := Trend{Window: 3, MinRuns: 3, Nights: 3, MinSamples: 20, Worse: 0.15, Phase: 2 * time.Second, Probe: 50 * time.Millisecond}
	s, ms := time.Second, time.Millisecond
	steady := []*Report{
		rep(50_000, 999*s, 9*s), // outside the window of three
		rep(50_000, 100*s, 200*ms), rep(50_000, 110*s, 210*ms), rep(50_000, 90*s, 190*ms),
		rep(5_000, 1*s, 1*ms), // another size never counts
	}
	after := func(nights ...*Report) []*Report { return append(slices.Clone(steady), nights...) }
	few := func(p95 time.Duration) *Report {
		r := rep(50_000, 100*s, p95)
		r.Probes[0].Count = 19
		return r
	}
	fast := []*Report{rep(50_000, s, 10*ms), rep(50_000, s, 10*ms), rep(50_000, s, 10*ms), rep(50_000, 2*s, 40*ms), rep(50_000, 2*s, 40*ms)}
	for name, tc := range map[string]struct {
		history      []*Report
		now          *Report
		sync, browse int // nights in a row past the limit; three regress
		syncMedian   time.Duration
	}{
		"steady":                       {after(rep(50_000, 105*s, 205*ms), rep(50_000, 95*s, 205*ms)), rep(50_000, 105*s, 205*ms), 0, 0, 100 * s},
		"one slow night":               {after(rep(50_000, 105*s, 205*ms), rep(50_000, 95*s, 205*ms)), rep(50_000, 300*s, 900*ms), 1, 1, 100 * s},
		"two slow nights":              {after(rep(50_000, 105*s, 205*ms), rep(50_000, 120*s, 300*ms)), rep(50_000, 120*s, 300*ms), 2, 2, 100 * s},
		"sync slower three nights":     {after(rep(50_000, 120*s, 205*ms), rep(50_000, 120*s, 205*ms)), rep(50_000, 120*s, 205*ms), 3, 0, 100 * s},
		"probe slower three nights":    {after(rep(50_000, 100*s, 300*ms), rep(50_000, 100*s, 300*ms)), rep(50_000, 100*s, 300*ms), 0, 3, 100 * s},
		"a usual night breaks the run": {after(rep(50_000, 120*s, 300*ms), rep(50_000, 100*s, 200*ms)), rep(50_000, 120*s, 300*ms), 1, 1, 100 * s},
		"too few runs to judge":        {after(rep(50_000, 300*s, 900*ms))[2:], rep(50_000, 300*s, 900*ms), 0, 0, 110 * s},
		"fast metric, tiny jump":       {fast, rep(50_000, 2*s, 40*ms), 0, 0, s},
		"faster is never flagged":      {after(rep(50_000, 10*s, 10*ms), rep(50_000, 10*s, 10*ms)), rep(50_000, 10*s, 10*ms), 0, 0, 100 * s},
	} {
		t.Run(name, func(t *testing.T) {
			_, got := trend.Compare(tc.history, tc.now)
			if len(got) != 2 {
				t.Fatalf("metrics = %+v, want sync and browse", got)
			}
			if got[0].Slower != tc.sync || got[1].Slower != tc.browse {
				t.Errorf("slower nights sync=%d browse=%d, want %d %d (%+v)", got[0].Slower, got[1].Slower, tc.sync, tc.browse, got)
			}
			if got[0].Regressed != (tc.sync == 3) || got[1].Regressed != (tc.browse == 3) {
				t.Errorf("regressed sync=%v browse=%v after %d and %d nights (%+v)", got[0].Regressed, got[1].Regressed, tc.sync, tc.browse, got)
			}
			if got[0].Median != tc.syncMedian {
				t.Errorf("sync median = %v, want %v", got[0].Median, tc.syncMedian)
			}
		})
	}
	// A p95 of too few samples is no night in a row, and is never judged.
	trend.Window = 4
	_, got := trend.Compare(after(rep(50_000, 100*s, 900*ms), few(900*ms)), rep(50_000, 100*s, 900*ms))
	if b := got[1]; b.Slower != 2 || b.Regressed {
		t.Errorf("browse = %+v, want two slower nights and no regression", b)
	}
	if _, got := trend.Compare(steady, few(900*ms)); len(got) != 1 {
		t.Errorf("metrics = %+v, want sync alone: this run's browse p95 has 19 samples", got)
	}
}

// An endpoint slow enough to make few calls is judged on them: 20 samples
// every 2 seconds shrink to 4 when each call takes 10.
func TestTrendJudgesAProbeThatFellBehind(t *testing.T) {
	trend := Trend{Window: 14, MinRuns: 3, Nights: 3, MinSamples: 20, Worse: 0.15, Phase: 2 * time.Second, Probe: 50 * time.Millisecond}
	night := func(count int, took time.Duration) *Report {
		r := rep(50_000, 100*time.Second, took)
		r.Probes[0].Count, r.Probes[0].P50, r.Probes[0].Every = count, took, 2*time.Second
		return r
	}
	usual := 200 * time.Millisecond
	steady := []*Report{night(28, usual), night(28, usual), night(28, usual)}
	for name, tc := range map[string]struct {
		slow   *Report
		judged bool
	}{
		"calls outlast the beat": {night(4, 10*time.Second), true},
		"a short phase":          {night(4, 1900*time.Millisecond), false},
	} {
		t.Run(name, func(t *testing.T) {
			_, got := trend.Compare(append(slices.Clone(steady), tc.slow, tc.slow), tc.slow)
			if judged := len(got) == 2; judged != tc.judged {
				t.Fatalf("metrics = %+v, want browse judged = %v", got, tc.judged)
			}
			if tc.judged && !got[1].Regressed {
				t.Errorf("browse = %+v, want a regression on the third slow night", got[1])
			}
		})
	}
}

func TestTrendMarkdownMarksSlowerMetrics(t *testing.T) {
	var b strings.Builder
	now := rep(50_000, 120*time.Second, 0)
	TrendMarkdown(&b, now, Host{}, []Metric{
		{Name: "sync", Now: 120 * time.Second, Median: 100 * time.Second, Runs: 3, Slower: 3, Regressed: true},
		{Name: "index", Now: 120 * time.Second, Median: 100 * time.Second, Runs: 3, Slower: 1},
		{Name: "first", Now: time.Second},
	})
	for _, want := range []string{"50000 movies", "| sync | 2m0s | 1m40s | 3 | +20% **slower, 3 runs in a row** |", "| index | 2m0s | 1m40s | 3 | +20% slower, run 1 in a row |", "| first | 1s | 0s | 0 | - |"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("markdown lacks %q:\n%s", want, b.String())
		}
	}
}

// onHost is a run whose host read speed MiB/s (Report.HostSpeed).
func onHost(speed float64, sync time.Duration) *Report {
	r := rep(50_000, sync, 200*time.Millisecond)
	r.HostSpeed = speed
	return r
}

func TestTrendSetsSlowHostRunsAside(t *testing.T) {
	trend := Trend{Window: 14, MinRuns: 3, Nights: 2, MinSamples: 20, Worse: 0.15, Phase: 2 * time.Second, Probe: 50 * time.Millisecond}
	s := time.Second
	usual := []*Report{onHost(1000, 100*s), onHost(1010, 110*s), onHost(990, 90*s)}
	// The night before was slower too, so a slower one now regresses.
	slower := append(slices.Clone(usual), onHost(1000, 130*s))
	steady := append(slices.Clone(usual), onHost(1000, 100*s))
	// Nights on a busy host: slow, and neither a baseline for the others nor
	// the first of two slower nights.
	withBusy := append([]*Report{onHost(600, 300*s)}, steady...)
	thenBusy := append(slices.Clone(steady), onHost(600, 300*s))
	noReading := rep(50_000, 130*s, 200*time.Millisecond)
	for name, tc := range map[string]struct {
		history    []*Report
		now        *Report
		slowHost   bool
		regressed  bool
		syncMedian time.Duration
	}{
		"usual host, slower sync":        {slower, onHost(1000, 130*s), false, true, 100 * s},
		"busy host, slower sync":         {slower, onHost(800, 130*s), true, false, 100 * s},
		"a little slower host is judged": {slower, onHost(900, 130*s), false, true, 100 * s},
		"a busy night stays out":         {withBusy, onHost(1000, 104*s), false, false, 100 * s},
		"a busy night is not the first":  {thenBusy, onHost(1000, 130*s), false, false, 100 * s},
		"a busy night breaks no run":     {append(slices.Clone(slower), onHost(600, 300*s)), onHost(1000, 130*s), false, true, 100 * s},
		"no host reading is judged":      {append(slices.Clone(usual), noReading), noReading, false, true, 100 * s},
		"too few readings to set aside":  {[]*Report{rep(50_000, 100*s, 0), onHost(1000, 100*s), onHost(1000, 100*s), rep(50_000, 100*s, 0), rep(50_000, 130*s, 0)}, onHost(500, 130*s), false, true, 100 * s},
		"the baseline follows a new machine": {
			[]*Report{onHost(1000, 100*s), onHost(700, 120*s), onHost(700, 120*s), onHost(700, 120*s), onHost(700, 125*s)},
			onHost(700, 125*s), false, false, 120 * s,
		},
	} {
		t.Run(name, func(t *testing.T) {
			host, got := trend.Compare(tc.history, tc.now)
			if host.Slow != tc.slowHost {
				t.Errorf("slow host = %v, want %v (%+v)", host.Slow, tc.slowHost, host)
			}
			if got[0].Regressed != tc.regressed {
				t.Errorf("sync regressed = %v, want %v (%+v)", got[0].Regressed, tc.regressed, got[0])
			}
			if got[0].Median != tc.syncMedian {
				t.Errorf("sync median = %v, want %v", got[0].Median, tc.syncMedian)
			}
		})
	}
}

func TestTrendMarkdownSaysTheHostRanSlow(t *testing.T) {
	var b strings.Builder
	TrendMarkdown(&b, onHost(800, 130*time.Second), Host{Now: 800, Median: 1000, Runs: 3, Slow: true},
		[]Metric{{Name: "sync", Now: 130 * time.Second, Median: 100 * time.Second, Runs: 3}})
	for _, want := range []string{
		"The host itself ran 25% slower than on earlier runs",
		"| host speed | 800 MiB/s | 1000 MiB/s | 3 | +25% **slow host** |",
		"| sync | 2m10s | 1m40s | 3 | +30% |",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("markdown lacks %q:\n%s", want, b.String())
		}
	}
}
