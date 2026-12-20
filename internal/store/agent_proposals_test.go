package store

import (
	"context"
	"errors"
	"testing"
)

func TestStageAgentProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta", "Gamma")

	pair := NewProposal{Type: "genre", Title: "Pair", Explanation: "Both fun.", Target: "playlist", ItemIDs: items[:2]}
	p, created, err := tn.StageAgentProposal(ctx, lib.ID, "Claude Code", pair)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	if p.State != "staged" || p.Title != "Pair" || p.Target != "playlist" || len(p.ItemIDs) != 2 || p.ItemIDs[0] != items[0] {
		t.Fatalf("StageAgentProposal = %+v", p)
	}
	run, err := tn.ProposalRun(ctx, p.RunID)
	if err != nil || run.Source != "chat" || run.Agent != "Claude Code" || run.LibraryID != lib.ID {
		t.Fatalf("its run = %+v, %v; want a chat run named for the agent", run, err)
	}
	var provider, model string
	if err := s.db.QueryRow(`SELECT provider, model FROM proposal_runs WHERE id = ?`, run.ID).Scan(&provider, &model); err != nil ||
		provider != "MCP" || model != "Claude Code" {
		t.Errorf("run drafted by %q %q, %v; want MCP and the agent", provider, model, err)
	}
	list, err := tn.LibraryProposals(ctx, lib.ID, ProposalFilter{State: "staged", Limit: 10})
	if err != nil || len(list) != 1 || list[0].Agent != "Claude Code" || list[0].Source != "chat" {
		t.Errorf("LibraryProposals = %+v, %v; want it with its agent", list, err)
	}
	all, err := tn.AllProposals(ctx, "", ProposalFilter{Limit: 10})
	if err != nil || len(all) != 1 || all[0].Agent != "Claude Code" {
		t.Errorf("AllProposals = %+v, %v; want it with its agent", all, err)
	}

	// The same proposal again, by title ignoring case, stages nothing new
	// while the first is in review; a collection of that title is another.
	pair.Title = "PAIR"
	if again, created, err := tn.StageAgentProposal(ctx, lib.ID, "Claude Code", pair); err != nil || created || again.ID != p.ID {
		t.Errorf("staging it again = %s, %v, %v; want the first, not created", again.ID, created, err)
	}
	pair.Target = "collection"
	if other, created, err := tn.StageAgentProposal(ctx, lib.ID, "Claude Code", pair); err != nil || !created || other.ID == p.ID {
		t.Errorf("a collection of the same title = %s, %v, %v; want a new proposal", other.ID, created, err)
	}
	if err := tn.SetProposalState(ctx, p.ID, "staged", "rejected"); err != nil {
		t.Fatal(err)
	}
	pair.Target = "playlist"
	if again, created, err := tn.StageAgentProposal(ctx, lib.ID, "Claude Code", pair); err != nil || !created || again.ID == p.ID {
		t.Errorf("staging it again once rejected = %s, %v, %v; want a new proposal", again.ID, created, err)
	}

	// An addition to a managed collection.
	syncAll(t, tn, lib.ID, "sync-2",
		CatalogItem{RatingKey: "a", MediaType: "movie", Title: "Alpha"},
		CatalogItem{RatingKey: "b", MediaType: "movie", Title: "Beta"},
		CatalogItem{RatingKey: "c", MediaType: "movie", Title: "Gamma"},
	)
	o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "70", Title: "Westerns", ItemRatingKeys: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	addition := NewProposal{Title: "Add Gamma to Westerns", ItemIDs: items[2:], OutputID: o.ID}
	add, _, err := tn.StageAgentProposal(ctx, lib.ID, "Cursor", addition)
	if err != nil || add.OutputID != o.ID || add.Target != "collection" || add.Type != "plex_collection" {
		t.Fatalf("StageAgentProposal of an addition = %+v, %v", add, err)
	}
	addition.Title = "Add Beta to Westerns"
	if again, created, err := tn.StageAgentProposal(ctx, lib.ID, "Cursor", addition); err != nil || created || again.ID != add.ID {
		t.Errorf("another addition to the same collection = %s, %v, %v; want the first, not created", again.ID, created, err)
	}

	for name, c := range map[string]struct {
		tn   *Tenant
		lib  string
		np   NewProposal
		want error
	}{
		"unknown item":       {tn, lib.ID, NewProposal{Type: "genre", Title: "X", Target: "playlist", ItemIDs: []string{"nope"}}, ErrUnknownItem},
		"unknown collection": {tn, lib.ID, NewProposal{Title: "X", ItemIDs: items[:1], OutputID: "nope"}, ErrUnknownOutput},
		"another's library":  {other, lib.ID, NewProposal{Type: "genre", Title: "X", Target: "playlist", ItemIDs: items[:1]}, ErrNotFound},
	} {
		if _, _, err := c.tn.StageAgentProposal(ctx, c.lib, "Claude Code", c.np); !errors.Is(err, c.want) {
			t.Errorf("%s: StageAgentProposal = %v, want %v", name, err, c.want)
		}
	}
	// A failed staging leaves no run behind.
	runs, err := tn.ProposalRuns(ctx, lib.ID)
	if err != nil || len(runs) != 4 {
		t.Errorf("runs = %d, %v; want the four that staged", len(runs), err)
	}
}
