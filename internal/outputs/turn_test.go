package outputs

import (
	"context"
	"errors"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestTurnIsHeldByOneAtATime(t *testing.T) {
	t.Parallel()
	var tr turn
	ctx := context.Background()
	done, err := tr.take(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A second taker waits; one whose context has ended gives up.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := tr.take(gone); !errors.Is(err, errNoTurn) || !errors.Is(err, context.Canceled) {
		t.Errorf("take while held = %v, want errNoTurn wrapping context.Canceled", err)
	}
	waited := make(chan error, 1)
	go func() {
		again, err := tr.take(ctx)
		if err == nil {
			again()
		}
		waited <- err
	}()
	done()
	if err := <-waited; err != nil {
		t.Errorf("take after the holder was done = %v", err)
	}
	if again, err := tr.take(ctx); err != nil {
		t.Errorf("take once free = %v", err)
	} else {
		again()
	}
}

// Whatever reads an output's record and then writes it to Plex, or judges
// its drift, waits for its turn before it does anything else. The service
// here has no store, so a step that went ahead without the turn would panic.
func TestOutputWritesWaitForTheirTurn(t *testing.T) {
	t.Parallel()
	s := &Service{}
	done, err := s.writes.take(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	gone, cancel := context.WithCancel(context.Background())
	cancel()

	steps := map[string]func() error{
		"apply":     func() error { return s.Apply(gone, &jobs.Job{}) },
		"reconcile": func() error { return s.Reconcile(gone, &jobs.Job{}) },
		"update":    func() error { return s.Update(gone, &jobs.Job{}) },
		"delete":    func() error { return s.Delete(gone, &jobs.Job{}) },
		"re-sync":   func() error { return s.Resync(gone, &jobs.Job{}) },
		"the check after a sync": func() error {
			return s.afterSyncOutput(gone, nil, store.Library{}, "output-1")
		},
		"an auto-apply addition": func() error {
			_, err := (&placer{s: s}).autoAdd(gone, "output-1", newItem{})
			return err
		},
	}
	for name, step := range steps {
		if err := step(); !errors.Is(err, errNoTurn) {
			t.Errorf("%s while another holds the turn = %v, want errNoTurn", name, err)
		}
	}
}
