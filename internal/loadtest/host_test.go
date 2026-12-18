package loadtest

import (
	"strings"
	"testing"
)

func TestHostReadingsTimeTheFixedWork(t *testing.T) {
	rs := hostReadings()
	if len(rs) != 3 {
		t.Fatalf("readings = %v, want three", rs)
	}
	for _, r := range rs {
		if r <= 0 {
			t.Errorf("reading = %v MiB/s, want a speed", r)
		}
	}
}

func TestMedianOf(t *testing.T) {
	for _, tc := range []struct {
		in   []float64
		want float64
	}{
		{nil, 0},
		{[]float64{900}, 900},
		{[]float64{1000, 600, 990}, 990},
		{[]float64{600, 1000, 1010, 990}, 995},
	} {
		if got := medianOf(tc.in); got != tc.want {
			t.Errorf("medianOf(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestMarkdownNamesTheHostSpeed(t *testing.T) {
	for _, tc := range []struct {
		speed float64
		want  string
	}{
		{812.4, "Started 0001-01-01T00:00:00Z. The host hashed 812 MiB/s."},
		{0, "Started 0001-01-01T00:00:00Z.\n"},
	} {
		var b strings.Builder
		Markdown(&b, []*Report{{Movies: 50_000, Embed: EmbedFake, HostSpeed: tc.speed}})
		if !strings.Contains(b.String(), tc.want) {
			t.Errorf("speed %v: markdown lacks %q:\n%s", tc.speed, tc.want, b.String())
		}
	}
}
