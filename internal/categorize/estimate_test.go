package categorize

import (
	"context"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestStatusEstimatesTheNextRunAndReportsTheLast(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner,
		answer(harbor, `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`),
		answer(glimmer, dropped), answer(dev, dropped), answer(eli, dropped),
		answer(tide, dropped), answer(rewatch, dropped),
	)
	e.svc.BatchSize = 4
	price := &ai.Price{Input: 2, Output: 10}
	e.svc.Quote = func(context.Context) (ai.RoleQuote, error) { return ai.RoleQuote{Price: price}, nil }
	e.sync(t)
	lib := e.library(t)

	st, err := e.status(t, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs := e.categorizeRuns(t)
	if st.Last == nil || st.Last.JobID != runs[0].ID || st.Last.Status != store.JobSucceeded || st.Last.Calls != 4 {
		t.Errorf("Last = %+v, want the first run with its 4 calls", st.Last)
	}
	next := st.Next
	if next == nil || next.Groups != 2 || next.Price != price {
		t.Fatalf("Next = %+v, want the 2 remaining groups at the model's price", next)
	}
	if next.InputHigh <= 2*next.InputLow || next.OutputHigh != 2*next.OutputLow || next.OutputLow <= 0 {
		t.Errorf("Next = %+v, want the high end to retry every group", next)
	}
	low, high, ok := next.Cost()
	if !ok || low != price.Cost(next.InputLow, next.OutputLow) || high <= low {
		t.Errorf("Cost = %v, %v, %v", low, high, ok)
	}

	// The estimate is the size of the prompts the next run sends.
	before := len(e.llm.Requests())
	if _, _, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	sent := 0
	for _, req := range e.llm.Requests()[before:] {
		var all strings.Builder
		for _, m := range req.Messages {
			all.WriteString(m.Text + "\n")
		}
		sent += candidates.EstimateTokens(all.String())
	}
	if sent < next.InputLow*9/10 || sent > next.InputLow*11/10 {
		t.Errorf("the run sent about %d tokens, estimated %d", sent, next.InputLow)
	}
	if st, err := e.status(t, lib.ID); err != nil || st.Next != nil || st.Last == nil || st.Last.Calls != 2 {
		t.Errorf("after the last batch: Next = %+v, Last = %+v, %v; want no estimate and the 2 calls", st.Next, st.Last, err)
	}
}

func TestTheAdminsBatchSizeLimitsARunAndItsEstimate(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner,
		answer(harbor, `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`),
	)
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetCategorizeBatchSize(ctx, 1); err != nil {
		t.Fatal(err)
	}
	e.svc.Quote = func(context.Context) (ai.RoleQuote, error) { return ai.RoleQuote{}, nil }
	e.sync(t)

	// A run judges only the strongest group and proposes at most one
	// collection.
	runs := e.categorizeRuns(t)
	if len(runs) != 1 || runs[0].ProgressDone != 1 || runs[0].ProgressTotal != 1 {
		t.Fatalf("categorize runs = %+v, want one that judged 1 of 1 groups", runs)
	}
	lib := e.library(t)
	st, err := e.status(t, lib.ID)
	if err != nil || st.Remaining != 5 || st.Next == nil || st.Next.Groups != 1 {
		t.Fatalf("Status = %+v, %v; want 5 remaining and a next run of 1 group", st, err)
	}

	// Raising it counts the library again, so the estimate covers the
	// bigger batch.
	if err := a.SetCategorizeBatchSize(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if st, err := e.svc.Status(ctx, e.tn, lib.ID); err != nil || !st.Stale {
		t.Fatalf("Status after raising the batch = %+v, %v; want a recount", st, err)
	}
	if st, err = e.status(t, lib.ID); err != nil || st.Next == nil || st.Next.Groups != 4 {
		t.Errorf("Status after the recount = %+v, %v; want a next run of 4 groups", st, err)
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
}

func TestEstimateSkipsGroupsThatDoNotFit(t *testing.T) {
	t.Parallel()
	items := map[string]candidates.Item{}
	g := candidates.Group{Key: "k", Type: "series", Evidence: "title root 'x'"}
	for _, id := range []string{"a", "b", "c"} {
		items[id] = candidates.Item{ID: id, Title: strings.Repeat("Long Title ", 200), Year: 2000}
		g.Items = append(g.Items, id)
	}
	if e := estimate(promptsFor(media.Movie.Type), []candidates.Group{g}, items, 1024); e.Groups != 0 || e.InputHigh != 0 {
		t.Errorf("estimate = %+v, want a group too big for the window skipped", e)
	}
	if e := estimate(promptsFor(media.Movie.Type), []candidates.Group{g}, items, 200000); e.Groups != 1 || e.InputLow == 0 {
		t.Errorf("estimate = %+v, want the group counted on a large window", e)
	}
}
