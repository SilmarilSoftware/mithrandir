package main

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai/builtinmodel"
)

func TestRetryRidesOutARefusedDownload(t *testing.T) {
	refused := errors.New("429 Too Many Requests")
	mismatch := fmt.Errorf("%w: model.onnx", builtinmodel.ErrMismatch)
	s := time.Second
	for name, tt := range map[string]struct {
		results []error // one per try; the last repeats
		want    error
		waits   []time.Duration
	}{
		"first try":           {[]error{nil}, nil, nil},
		"refused twice":       {[]error{refused, refused, nil}, nil, []time.Duration{15 * s, 30 * s}},
		"always refused":      {[]error{refused}, refused, []time.Duration{15 * s, 30 * s, 45 * s, 60 * s}},
		"a wrong file, final": {[]error{mismatch, nil}, builtinmodel.ErrMismatch, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var waits []time.Duration
			tries := 0
			err := retry(func() error {
				tries++
				return tt.results[min(tries, len(tt.results))-1]
			}, func(d time.Duration) { waits = append(waits, d) })
			if !errors.Is(err, tt.want) || !slices.Equal(waits, tt.waits) {
				t.Errorf("retry = %v after waits %v, want %v after %v", err, waits, tt.want, tt.waits)
			}
		})
	}
}
