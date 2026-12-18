package loadtest

import (
	"strings"
	"testing"
	"time"
)

func rep(movies int, sync, browseP95 time.Duration) *Report {
	return &Report{
		Movies: movies, Embed: EmbedFake,
		Phases: []Phase{{Name: "sync", Took: sync}},
		Probes: []ProbeStats{{Phase: "sync", Probe: "browse", P95: browseP95}},
	}
}

func TestTrendFlagsOnlyRealSlowdowns(t *testing.T) {
	trend := Trend{Window: 3, MinRuns: 3, Worse: 0.15, Phase: 2 * time.Second, Probe: 50 * time.Millisecond}
	s, ms := time.Second, time.Millisecond
	steady := []*Report{
		rep(50_000, 999*s, 9*s), // outside the window of three
		rep(50_000, 100*s, 200*ms), rep(50_000, 110*s, 210*ms), rep(50_000, 90*s, 190*ms),
		rep(5_000, 1*s, 1*ms), // another size never counts
	}
	for name, tc := range map[string]struct {
		history      []*Report
		now          *Report
		sync, browse bool
		syncMedian   time.Duration
	}{
		"steady":                  {steady, rep(50_000, 105*s, 205*ms), false, false, 100 * s},
		"sync 20% slower":         {steady, rep(50_000, 120*s, 205*ms), true, false, 100 * s},
		"probe 50% slower":        {steady, rep(50_000, 100*s, 300*ms), false, true, 100 * s},
		"too few runs to judge":   {steady[1:3], rep(50_000, 300*s, 900*ms), false, false, 105 * s},
		"fast metric, tiny jump":  {[]*Report{rep(50_000, s, 10*ms), rep(50_000, s, 10*ms), rep(50_000, s, 10*ms)}, rep(50_000, 2*s, 40*ms), false, false, s},
		"faster is never flagged": {steady, rep(50_000, 10*s, 10*ms), false, false, 100 * s},
	} {
		t.Run(name, func(t *testing.T) {
			_, got := trend.Compare(tc.history, tc.now)
			if len(got) != 2 {
				t.Fatalf("metrics = %+v, want sync and browse", got)
			}
			if got[0].Regressed != tc.sync || got[1].Regressed != tc.browse {
				t.Errorf("regressed sync=%v browse=%v, want %v %v (%+v)", got[0].Regressed, got[1].Regressed, tc.sync, tc.browse, got)
			}
			if got[0].Median != tc.syncMedian {
				t.Errorf("sync median = %v, want %v", got[0].Median, tc.syncMedian)
			}
		})
	}
}

func TestTrendMarkdownMarksSlowerMetrics(t *testing.T) {
	var b strings.Builder
	now := rep(50_000, 120*time.Second, 0)
	TrendMarkdown(&b, now, Host{}, []Metric{
		{Name: "sync", Now: 120 * time.Second, Median: 100 * time.Second, Runs: 3, Regressed: true},
		{Name: "first", Now: time.Second},
	})
	for _, want := range []string{"50000 movies", "| sync | 2m0s | 1m40s | 3 | +20% **slower** |", "| first | 1s | 0s | 0 | - |"} {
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
	trend := Trend{Window: 14, MinRuns: 3, Worse: 0.15, Phase: 2 * time.Second, Probe: 50 * time.Millisecond}
	s := time.Second
	usual := []*Report{onHost(1000, 100*s), onHost(1010, 110*s), onHost(990, 90*s)}
	// A night on a busy host: slow, and no baseline for the others.
	withBusy := append([]*Report{onHost(600, 300*s)}, usual...)
	for name, tc := range map[string]struct {
		history    []*Report
		now        *Report
		slowHost   bool
		regressed  bool
		syncMedian time.Duration
	}{
		"usual host, slower sync":        {usual, onHost(1000, 130*s), false, true, 100 * s},
		"busy host, slower sync":         {usual, onHost(800, 130*s), true, false, 100 * s},
		"a little slower host is judged": {usual, onHost(900, 130*s), false, true, 100 * s},
		"a busy night stays out":         {withBusy, onHost(1000, 104*s), false, false, 100 * s},
		"no host reading is judged":      {usual, rep(50_000, 130*s, 200*time.Millisecond), false, true, 100 * s},
		"too few readings to set aside":  {[]*Report{rep(50_000, 100*s, 0), onHost(1000, 100*s), onHost(1000, 100*s), rep(50_000, 100*s, 0)}, onHost(500, 130*s), false, true, 100 * s},
		"the baseline follows a new machine": {
			[]*Report{onHost(1000, 100*s), onHost(700, 120*s), onHost(700, 120*s), onHost(700, 120*s)},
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
