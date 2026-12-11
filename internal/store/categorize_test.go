package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestCategorizeResultsStageOneRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta", "Gamma")

	save := func(tn *Tenant, r CategorizeResult) error {
		r.LibraryID = lib.ID
		return tn.SaveCategorizeResult(ctx, r)
	}
	for _, r := range []CategorizeResult{
		{JobID: "job-1", GroupKey: "series:b", Position: 1, Outcome: CategorizeKept, Type: "series", Title: "B", Reason: "why b", ItemIDs: []string{items[1], items[2]}},
		{JobID: "job-1", GroupKey: "director:x", Position: 2, Outcome: CategorizeDropped, Reason: "coincidence"},
		{JobID: "job-1", GroupKey: "collection:a", Position: 0, Outcome: CategorizeKept, Type: "plex_collection", Title: "A", ItemIDs: []string{items[0], items[1]}},
		{JobID: "job-1", GroupKey: "series:b", Position: 1, Outcome: CategorizeSkipped, Reason: "a second save is ignored"},
	} {
		if err := save(tn, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := save(other, CategorizeResult{JobID: "job-x", GroupKey: "k", Outcome: CategorizeKept}); !errors.Is(err, ErrNotFound) {
		t.Errorf("save to another user's library = %v, want ErrNotFound", err)
	}

	// A later job adopts the rows of the failed one.
	if err := tn.AdoptCategorizeResults(ctx, lib.ID, "job-2"); err != nil {
		t.Fatal(err)
	}
	if got, _ := tn.CategorizeResults(ctx, "job-1"); len(got) != 0 {
		t.Errorf("job-1 still has %d results after adoption", len(got))
	}
	got, err := tn.CategorizeResults(ctx, "job-2")
	if err != nil || len(got) != 3 || got[0].GroupKey != "collection:a" || got[1].Reason != "why b" || got[2].ItemIDs == nil {
		t.Fatalf("CategorizeResults = %+v, %v", got, err)
	}
	if judged, kept, err := tn.CategorizeProgress(ctx, lib.ID); err != nil || judged != 3 || kept != 2 {
		t.Errorf("CategorizeProgress = %d, %d, %v; want 3, 2", judged, kept, err)
	}
	if got, _ := other.CategorizeResults(ctx, "job-2"); len(got) != 0 {
		t.Errorf("another user sees %d results", len(got))
	}

	// The run still finds two of the three judged groups.
	all := func(groups map[string][]string) CategorizeStage {
		return CategorizeStage{Groups: groups, Pick: func(rs []CategorizeResult) []CategorizeResult { return rs }}
	}
	run, staged, err := tn.StageCategorizeRun(ctx, lib.ID, "job-2", all(map[string][]string{"series:b": items, "director:x": items[:2]}))
	if err != nil || staged != 2 || run.Source != "auto" || run.LibraryID != lib.ID {
		t.Fatalf("StageCategorizeRun = %+v, %d, %v", run, staged, err)
	}
	ps, err := tn.Proposals(ctx, run.ID)
	if err != nil || len(ps) != 2 {
		t.Fatalf("Proposals = %+v, %v", ps, err)
	}
	titles := []string{ps[0].Title, ps[1].Title}
	slices.Sort(titles)
	for _, p := range ps {
		if p.State != "staged" || p.Target != "collection" {
			t.Errorf("proposal = %+v", p)
		}
		if p.Title == "B" && (p.Explanation != "why b" || !slices.Equal(p.ItemIDs, []string{items[1], items[2]})) {
			t.Errorf("proposal B = %+v", p)
		}
	}
	if !slices.Equal(titles, []string{"A", "B"}) {
		t.Errorf("titles = %v", titles)
	}
	if judged, _, _ := tn.CategorizeProgress(ctx, lib.ID); judged != 0 {
		t.Errorf("%d results left after staging", judged)
	}
	existing, err := tn.LibraryProposalItems(ctx, lib.ID)
	if err != nil || len(existing) != 2 || len(existing[0].ItemIDs) != 2 || existing[0].State != "staged" || existing[0].Target != "collection" || existing[0].Title == "" {
		t.Errorf("LibraryProposalItems = %+v, %v", existing, err)
	}

	// Staging clears the work rows and remembers each judged group the run
	// still finds, with the items the group has.
	verdicts, err := tn.CategorizeVerdicts(ctx, lib.ID)
	if err != nil || len(verdicts) != 2 || !slices.Equal(verdicts["series:b"], items) || !slices.Equal(verdicts["director:x"], items[:2]) {
		t.Errorf("CategorizeVerdicts = %v, %v", verdicts, err)
	}
	if got, _ := other.CategorizeVerdicts(ctx, lib.ID); len(got) != 0 {
		t.Errorf("another user sees %d verdicts", len(got))
	}
	if n, err := tn.AutoProposalsInReview(ctx, lib.ID); err != nil || n != 2 {
		t.Errorf("AutoProposalsInReview = %d, %v; want 2", n, err)
	}
	if n, _ := other.AutoProposalsInReview(ctx, lib.ID); n != 0 {
		t.Errorf("another user counts %d proposals in review", n)
	}

	// A later run judges director:x again, which replaces its verdict, and
	// keeps a result that belongs to proposal B: its item is added to B, at
	// the end, and nothing new is staged.
	var b Proposal
	for _, p := range ps {
		if p.Title == "B" {
			b = p
		}
	}
	for _, r := range []CategorizeResult{
		{JobID: "job-2b", GroupKey: "director:x", Outcome: CategorizeDropped},
		{JobID: "job-2b", GroupKey: "series:b", Outcome: CategorizeKept, Type: "series", Title: "B again", ItemIDs: []string{items[0], items[1]}},
	} {
		if err := save(tn, r); err != nil {
			t.Fatal(err)
		}
	}
	into := CategorizeStage{Groups: map[string][]string{"director:x": items}, Pick: func(rs []CategorizeResult) []CategorizeResult {
		rs[0].ProposalID = b.ID
		return rs
	}}
	if run, staged, err := tn.StageCategorizeRun(ctx, lib.ID, "job-2b", into); err != nil || staged != 0 || run.ID != "" {
		t.Errorf("StageCategorizeRun that only adds to a proposal = %+v, %d, %v", run, staged, err)
	}
	if got, err := tn.Proposal(ctx, b.ID); err != nil || !slices.Equal(got.ItemIDs, []string{items[1], items[2], items[0]}) {
		t.Errorf("proposal B after adding = %+v, %v", got, err)
	}
	if verdicts, _ = tn.CategorizeVerdicts(ctx, lib.ID); !slices.Equal(verdicts["director:x"], items) {
		t.Errorf("verdict after a second judging = %v", verdicts["director:x"])
	}
	// A proposal that left review takes nothing more.
	if err := tn.SetProposalState(ctx, b.ID, "staged", "approved"); err != nil {
		t.Fatal(err)
	}
	if err := tn.SetProposalItems(ctx, b.ID, []string{items[1]}); err != nil {
		t.Fatal(err)
	}
	if err := save(tn, CategorizeResult{JobID: "job-2c", GroupKey: "series:b", Outcome: CategorizeKept, Type: "series", Title: "B", ItemIDs: []string{items[2]}}); err != nil {
		t.Fatal(err)
	}
	if _, staged, err := tn.StageCategorizeRun(ctx, lib.ID, "job-2c", into); err != nil || staged != 0 {
		t.Errorf("StageCategorizeRun into an approved proposal = %d, %v", staged, err)
	}
	if got, _ := tn.Proposal(ctx, b.ID); !slices.Equal(got.ItemIDs, []string{items[1]}) {
		t.Errorf("approved proposal B changed to %v", got.ItemIDs)
	}
	if err := tn.SetProposalState(ctx, b.ID, "approved", "staged"); err != nil {
		t.Fatal(err)
	}

	// Nothing kept: no run, and the rows are still cleared.
	if err := save(tn, CategorizeResult{JobID: "job-3", GroupKey: "g", Outcome: CategorizeSkipped}); err != nil {
		t.Fatal(err)
	}
	if run, staged, err := tn.StageCategorizeRun(ctx, lib.ID, "job-3", all(nil)); err != nil || staged != 0 || run.ID != "" {
		t.Errorf("StageCategorizeRun with nothing kept = %+v, %d, %v", run, staged, err)
	}
	if runs, _ := tn.ProposalRuns(ctx, lib.ID); len(runs) != 1 {
		t.Errorf("%d runs, want 1", len(runs))
	}
}
