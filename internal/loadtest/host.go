package loadtest

import (
	"crypto/sha256"
	"slices"
	"sync"
	"time"
)

// Railway's machines are shared. While other tenants keep one busy, the app
// on it runs well below its usual speed: on 2026-12-18 the nightly perf
// suite's API probes ran 2 to 5 times slower with no change of ours (#667).
// So a run also times a fixed piece of work of its own, the same on every
// run and machine, three times before the app starts and three times after
// it stops, and Report.HostSpeed keeps the median. perfcheck compares it
// with earlier runs and does not judge a run whose host ran slow
// (Trend.Compare).

// Host speed reading: hostWorkers goroutines at once each hash a buffer of
// hostBufMiB, larger than a core's own cache, hostRounds times. That takes
// a few tenths of a second.
const (
	hostWorkers = 4
	hostBufMiB  = 8
	hostRounds  = 64
)

// hostSpeed does the fixed work once and returns how many MiB a second the
// machine got through it.
func hostSpeed() float64 {
	buf := make([]byte, hostBufMiB<<20)
	for i := range buf {
		buf[i] = byte(i)
	}
	start := time.Now()
	var wg sync.WaitGroup
	for range hostWorkers {
		wg.Go(func() {
			h := sha256.New()
			for range hostRounds {
				_, _ = h.Write(buf)
			}
			_ = h.Sum(nil)
		})
	}
	wg.Wait()
	return hostWorkers * hostRounds * hostBufMiB / time.Since(start).Seconds()
}

// hostReadings reads the host's speed three times.
func hostReadings() []float64 {
	return []float64{hostSpeed(), hostSpeed(), hostSpeed()}
}

// medianOf returns the median of vs, or zero for none.
func medianOf(vs []float64) float64 {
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
