package outputs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestEachOutputLogsAFailureAndGoesOn(t *testing.T) {
	tests := []struct {
		name    string
		failing string
		wantLog []string
	}{
		{name: "all succeed"},
		{name: "first fails", failing: "o1", wantLog: []string{"output=o1", "store read failed"}},
		{name: "middle fails", failing: "o2", wantLog: []string{"output=o2", "store read failed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			s := &Service{Logger: slog.New(slog.NewTextHandler(&buf, nil))}
			outs := []store.ManagedOutput{{ID: "o1"}, {ID: "o2"}, {ID: "o3"}}
			var seen []string
			s.eachOutput(context.Background(), outs, func(o store.ManagedOutput) error {
				seen = append(seen, o.ID)
				if o.ID == tt.failing {
					return errors.New("store read failed")
				}
				return nil
			})
			if want := []string{"o1", "o2", "o3"}; !slices.Equal(seen, want) {
				t.Errorf("checked %v, want %v", seen, want)
			}
			got := buf.String()
			if len(tt.wantLog) == 0 && got != "" {
				t.Errorf("logged %q, want nothing", got)
			}
			for _, w := range tt.wantLog {
				if !strings.Contains(got, w) {
					t.Errorf("log %q lacks %q", got, w)
				}
			}
		})
	}
}

func TestEachOutputWithoutALogger(t *testing.T) {
	s := &Service{}
	n := 0
	s.eachOutput(context.Background(), []store.ManagedOutput{{ID: "o1"}, {ID: "o2"}}, func(store.ManagedOutput) error {
		n++
		return errors.New("boom")
	})
	if n != 2 {
		t.Errorf("checked %d outputs, want 2", n)
	}
}
