package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// mustProposal creates a proposal in a new run of lib, moved to state.
func mustProposal(t *testing.T, tn *Tenant, libID, target, state string, items []string) Proposal {
	t.Helper()
	ctx := context.Background()
	run, err := tn.CreateProposalRun(ctx, libID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	p, err := tn.CreateProposal(ctx, NewProposal{RunID: run.ID, Type: "genre", Title: "P", Target: target, ItemIDs: items})
	if err != nil {
		t.Fatal(err)
	}
	if state != "staged" {
		if err := tn.SetProposalState(ctx, p.ID, "staged", state); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestDeleteRejectedProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, items := mustLibraryItems(t, a, "conn-a", "Alpha", "Beta")

	for _, state := range []string{"staged", "approved"} {
		p := mustProposal(t, a, lib.ID, "collection", state, items)
		if err := a.DeleteRejectedProposal(ctx, p.ID); !errors.Is(err, ErrStateChanged) {
			t.Errorf("DeleteRejectedProposal while %s = %v, want ErrStateChanged", state, err)
		}
		if _, err := a.Proposal(ctx, p.ID); err != nil {
			t.Errorf("a refused delete removed the %s proposal: %v", state, err)
		}
	}

	rejected := mustProposal(t, a, lib.ID, "collection", "rejected", items)
	if err := b.DeleteRejectedProposal(ctx, rejected.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteRejectedProposal of a foreign proposal = %v, want ErrNotFound", err)
	}
	if err := a.DeleteRejectedProposal(ctx, rejected.ID); err != nil {
		t.Fatalf("DeleteRejectedProposal = %v", err)
	}
	if _, err := a.Proposal(ctx, rejected.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Proposal after delete = %v, want ErrNotFound", err)
	}
	if got, _ := a.ProposalItems(ctx, rejected.ID); len(got) != 0 {
		t.Errorf("items outlived their proposal: %+v", got)
	}
	if err := a.DeleteRejectedProposal(ctx, rejected.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second DeleteRejectedProposal = %v, want ErrNotFound", err)
	}
}

func TestDeletingAProposalKeepsTheChatDraftStagedAsIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta")
	conv, err := tn.CreateConversation(ctx, lib.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := tn.AppendChatMessage(ctx, NewChatMessage{ConversationID: conv.ID, Role: "assistant", Text: "Here"})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := tn.SaveChatDraft(ctx, conv.ID, msg.ID, json.RawMessage(`{"title":"Pair"}`))
	if err != nil {
		t.Fatal(err)
	}
	np := NewProposal{Type: "genre", Title: "Pair", Target: "playlist", ItemIDs: items}
	p, _, err := tn.StageChatDraft(ctx, draft.ID, np)
	if err != nil {
		t.Fatal(err)
	}
	if err := tn.SetProposalState(ctx, p.ID, "staged", "rejected"); err != nil {
		t.Fatal(err)
	}
	if err := tn.DeleteRejectedProposal(ctx, p.ID); err != nil {
		t.Fatalf("DeleteRejectedProposal of a staged chat draft = %v", err)
	}
	got, _, err := tn.ChatDraft(ctx, draft.ID)
	if err != nil || got.ProposalID != "" || !got.ProposalDeleted {
		t.Fatalf("draft after its proposal was deleted = %+v, %v, want kept, unlinked and marked", got, err)
	}

	// Staged again, it gets a new proposal and loses the mark.
	again, created, err := tn.StageChatDraft(ctx, draft.ID, np)
	if err != nil || !created || again.ID == p.ID {
		t.Fatalf("StageChatDraft again = %+v, %v, %v, want a new proposal", again, created, err)
	}
	drafts, err := tn.ChatDrafts(ctx, conv.ID)
	if err != nil || len(drafts) != 1 || drafts[0].ProposalID != again.ID || drafts[0].ProposalDeleted {
		t.Errorf("ChatDrafts = %+v, %v, want the draft linked to %s", drafts, err, again.ID)
	}
}

func TestDeleteRejectedProposalsByLibrary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	libA, itemsA := mustLibraryItems(t, a, "conn-a", "Alpha")
	libB, itemsB := mustLibraryItems(t, a, "conn-b", "Beta")
	libOther, itemsOther := mustLibraryItems(t, b, "conn-c", "Gamma")

	inA := []Proposal{
		mustProposal(t, a, libA.ID, "collection", "rejected", itemsA),
		mustProposal(t, a, libA.ID, "playlist", "rejected", itemsA),
	}
	staged := mustProposal(t, a, libA.ID, "collection", "staged", itemsA)
	inB := mustProposal(t, a, libB.ID, "playlist", "rejected", itemsB)
	foreign := mustProposal(t, b, libOther.ID, "playlist", "rejected", itemsOther)

	if n, err := a.DeleteRejectedProposals(ctx, libA.ID, "playlist"); err != nil || n != 1 {
		t.Fatalf("DeleteRejectedProposals(A, playlist) = %d, %v, want 1", n, err)
	}
	if _, err := a.Proposal(ctx, inA[1].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the rejected playlist in A survived: %v", err)
	}
	if n, err := a.DeleteRejectedProposals(ctx, libA.ID, ""); err != nil || n != 1 {
		t.Fatalf("DeleteRejectedProposals(A) = %d, %v, want 1", n, err)
	}
	if _, err := a.Proposal(ctx, inB.ID); err != nil {
		t.Errorf("deleting A's rejected proposals took B's: %v", err)
	}
	if n, err := a.DeleteRejectedProposals(ctx, "", ""); err != nil || n != 1 {
		t.Fatalf("DeleteRejectedProposals() = %d, %v, want 1", n, err)
	}
	for _, p := range []Proposal{inA[0], inB} {
		if _, err := a.Proposal(ctx, p.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("rejected proposal %s survived: %v", p.ID, err)
		}
	}
	if _, err := a.Proposal(ctx, staged.ID); err != nil {
		t.Errorf("the staged proposal went too: %v", err)
	}
	if _, err := b.Proposal(ctx, foreign.ID); err != nil {
		t.Errorf("another user's rejected proposal went too: %v", err)
	}
}
