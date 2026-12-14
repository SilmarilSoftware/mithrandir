package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Everything the candidate engine reads of a library moves its inputs
// count, whichever path writes it; other writes leave it alone.
func TestCategorizeInputsMoveWithWhatDiscoverReads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta", "Gamma")
	other, err := tn.SaveLibrary(ctx, lib.ConnectionID, "2", "Other", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	inputs := func() int64 {
		t.Helper()
		n, err := tn.CategorizeInputs(ctx, lib.ID)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	check := func(what string, moves bool, write func() error) {
		t.Helper()
		before := inputs()
		if err := write(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if moved := inputs() != before; moved != moves {
			t.Errorf("%s: inputs moved = %v, want %v", what, moved, moves)
		}
	}

	check("saving a page mid-sync", false, func() error {
		// mustLibraryItems saved its films under sync-1, so this page joins it.
		_, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{{RatingKey: "z", MediaType: "movie", Title: "Zeta"}})
		return err
	})
	check("finishing a sync", true, func() error {
		_, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, nil)
		return err
	})
	run, err := tn.CreateProposalRun(ctx, lib.ID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	var p Proposal
	check("creating a proposal", true, func() (err error) {
		p, err = tn.CreateProposal(ctx, NewProposal{RunID: run.ID, Type: "genre", Title: "Pair", Target: "collection", ItemIDs: items[:2]})
		return err
	})
	check("changing its items", true, func() error { return tn.SetProposalItems(ctx, p.ID, items[1:]) })
	renamed := "Renamed"
	check("renaming it", true, func() error { return tn.EditProposal(ctx, p.ID, ProposalEdit{Title: &renamed}) })
	check("rejecting it", true, func() error { return tn.SetProposalState(ctx, p.ID, "staged", "rejected") })
	check("deleting it", true, func() error { return tn.DeleteRejectedProposal(ctx, p.ID) })

	check("judging groups, before the run stages", false, func() error {
		return tn.SaveCategorizeResult(ctx, CategorizeResult{LibraryID: lib.ID, JobID: "job-1", GroupKey: "director:x", Outcome: CategorizeDropped})
	})
	check("staging the run, which remembers its verdicts", true, func() error {
		_, _, err := tn.StageCategorizeRun(ctx, lib.ID, "job-1", CategorizeStage{
			Groups: map[string][]string{"director:x": items[:2]}, Pick: func(rs []CategorizeResult) []CategorizeResult { return rs },
		})
		return err
	})

	var out ManagedOutput
	check("adopting a collection", true, func() (err error) {
		out, err = tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "900", Title: "Mine", ItemRatingKeys: []string{"a", "b"}})
		return err
	})
	check("recording a re-sync of it", false, func() error { return tn.FinishOutputResync(ctx, out.ID, true, FilmChange{}) })
	check("deleting it", true, func() error { return tn.MarkOutputDeleted(ctx, out.ID) })

	check("another library's proposal", false, func() error {
		r, err := tn.CreateProposalRun(ctx, other.ID, "chat")
		if err != nil {
			return err
		}
		_, err = tn.CreateProposal(ctx, NewProposal{RunID: r.ID, Type: "genre", Title: "Elsewhere", Target: "collection"})
		return err
	})
}

// A summary is fresh until its library's inputs move on.
func TestCategorizeSummaryIsStaleOnceItsInputsChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleAdmin)
	lib, _ := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta")

	if got, err := tn.CategorizeSummary(ctx, lib.ID); err != nil || !got.Stale || got.Unjudged != 0 {
		t.Fatalf("summary before any = %+v, %v; want stale and empty", got, err)
	}
	n, err := tn.CategorizeInputs(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := CategorizeSummary{Unjudged: 7, JudgedBefore: 3, Next: []byte(`[{"key":"g"}]`), ComputedAt: t0}
	if err := tn.SaveCategorizeSummary(ctx, lib.ID, n, want); err != nil {
		t.Fatal(err)
	}
	got, err := tn.CategorizeSummary(ctx, lib.ID)
	if err != nil || got.Stale || got.Unjudged != 7 || got.JudgedBefore != 3 || string(got.Next) != string(want.Next) || !got.ComputedAt.Equal(t0) {
		t.Fatalf("summary = %+v, %v; want %+v", got, err, want)
	}
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := tn.CategorizeSummary(ctx, lib.ID); err != nil || !got.Stale || got.Unjudged != 7 {
		t.Errorf("summary after a sync = %+v, %v; want the same counts, stale", got, err)
	}
	if _, err := other.CategorizeSummary(ctx, lib.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's read = %v, want ErrNotFound", err)
	}
	if err := other.SaveCategorizeSummary(ctx, lib.ID, n, want); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's save = %v, want ErrNotFound", err)
	}
}
