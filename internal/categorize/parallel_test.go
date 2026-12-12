package categorize

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// gatedModel answers each group by its evidence and holds the first calls
// until hold of them are in flight at once, so a run that sends fewer at a
// time than hold never gets past them. most is how many were ever in flight
// at once.
type gatedModel struct {
	parallel, hold int
	answers        map[string]string

	mu             sync.Mutex
	inFlight, most int
	open           chan struct{}
	opened         bool
}

func (m *gatedModel) Capabilities() ai.Capabilities {
	return ai.Capabilities{ParallelCalls: m.parallel}
}

func (m *gatedModel) Chat(ctx context.Context, req ai.Request) (*ai.Response, error) {
	m.mu.Lock()
	m.inFlight++
	m.most = max(m.most, m.inFlight)
	if m.inFlight == m.hold && !m.opened {
		m.opened = true
		close(m.open)
	}
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.inFlight--; m.mu.Unlock() }()
	// Only a run that never sends hold calls at once reaches the timeout:
	// it guards the test from hanging, and the run then fails.
	select {
	case <-m.open:
	case <-time.After(10 * time.Second):
		return nil, errors.New("the calls were not sent in parallel")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	text := req.Messages[len(req.Messages)-1].Text
	for evidence, reply := range m.answers {
		if strings.Contains(text, evidence) {
			if err := json.Unmarshal([]byte(reply), req.Output); err != nil {
				return nil, errors.Join(ai.ErrInvalidOutput, err)
			}
			return &ai.Response{Text: reply}, nil
		}
	}
	return nil, errors.New("no answer for this group")
}

func TestACloudModelJudgesGroupsInParallelAndALocalOneInTurn(t *testing.T) {
	answers := map[string]string{
		harbor:  `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`,
		glimmer: dropped, dev: dropped, eli: dropped,
		tide:    `{"keep": true, "members": [1, 2, 3], "title": "Tidewater Films", "type": "studio", "reason": "One studio."}`,
		rewatch: dropped,
	}
	want := []string{
		"Harbor Watch [series] Harbor Watch, Harbor Watch 2, Harbor Watch III, Harbor Watch: The Reckoning",
		"Tidewater Films [studio] Low Tide, Night Ferry, Salt Road",
	}
	for _, tc := range []struct {
		name           string
		parallel, most int
	}{
		{"cloud", 4, 4},
		{"local", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setup(t, store.PlexRoleOwner)
			m := &gatedModel{parallel: tc.parallel, hold: tc.most, answers: answers, open: make(chan struct{})}
			e.svc.Model = func(context.Context) (ai.Model, error) { return m, nil }
			e.sync(t)

			runs := e.categorizeRuns(t)
			if len(runs) != 1 || runs[0].Status != store.JobSucceeded || runs[0].ProgressDone != 6 || runs[0].ProgressTotal != 6 {
				t.Fatalf("categorize runs = %+v, want one that judged 6 of 6 groups", runs)
			}
			if m.most != tc.most {
				t.Errorf("at most %d calls were in flight at once, want %d", m.most, tc.most)
			}
			if got := e.staged(t); !slices.Equal(got, want) {
				t.Errorf("staged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}
