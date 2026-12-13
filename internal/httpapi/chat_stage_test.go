package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// saveDraft starts a conversation in the reviewer's library and saves draft
// as if an assistant message produced it. It returns the draft's ID and the
// conversation's ID.
func (r reviewer) saveDraft(t *testing.T, draft map[string]any) (string, string) {
	t.Helper()
	ctx := context.Background()
	conv, err := r.tn.CreateConversation(ctx, r.libraryID, "")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := r.tn.AppendChatMessage(ctx, store.NewChatMessage{ConversationID: conv.ID, Role: "assistant"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(draft)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.tn.SaveChatDraft(ctx, conv.ID, msg.ID, raw)
	if err != nil {
		t.Fatal(err)
	}
	return d.ID, conv.ID
}

func stagePath(draftID string) string { return "/api/v1/chat-drafts/" + draftID + "/stage" }

func TestStageChatDraft(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)

	draftID, convID := r.saveDraft(t, map[string]any{
		"title": "Heists", "type": "genre", "items": r.items[:3], "explanation": "Crews and vaults.", "target": "collection",
	})
	status, staged := e.review(t, r.s, "POST", stagePath(draftID), nil)
	proposalID, _ := staged["id"].(string)
	runID, _ := staged["runId"].(string)
	if status != http.StatusCreated || proposalID == "" || staged["title"] != "Heists" || staged["type"] != "genre" ||
		staged["target"] != "collection" || staged["state"] != "staged" || staged["explanation"] != "Crews and vaults." ||
		staged["itemCount"] != 3.0 || staged["libraryId"] != r.libraryID {
		t.Fatalf("stage = %d %v", status, staged)
	}
	if items, _ := staged["items"].([]any); len(items) != 3 {
		t.Errorf("staged items = %v, want 3", staged["items"])
	}
	if status, run := e.review(t, r.s, "GET", "/api/v1/proposal-runs/"+runID, nil); status != http.StatusOK ||
		run["source"] != "chat" || run["libraryId"] != r.libraryID || len(proposalIDs(run)) != 1 || proposalIDs(run)[0] != proposalID {
		t.Errorf("GET staged run = %d %v, want a chat run with the one proposal", status, run)
	}

	// Staging again answers with the same proposal.
	status, again := e.review(t, r.s, "POST", stagePath(draftID), nil)
	if status != http.StatusOK || again["id"] != proposalID || again["runId"] != runID {
		t.Errorf("stage again = %d %v, want 200 with proposal %s", status, again, proposalID)
	}
	if _, body := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/proposals?runId="+runID, nil); len(proposalIDs(body)) != 1 {
		t.Errorf("staging twice made %d proposals, want 1", len(proposalIDs(body)))
	}
	_, conv := e.review(t, r.s, "GET", "/api/v1/conversations/"+convID, nil)
	drafts, _ := conv["drafts"].([]any)
	if len(drafts) != 1 || drafts[0].(map[string]any)["proposalId"] != proposalID {
		t.Errorf("conversation drafts = %v, want the draft linked to %s", drafts, proposalID)
	}

	// A playlist draft stages as a playlist proposal, which can be applied.
	playlistDraft, _ := r.saveDraft(t, map[string]any{"title": "Late night", "type": "genre", "items": r.items[:2], "target": "playlist"})
	status, pl := e.review(t, r.s, "POST", stagePath(playlistDraft), nil)
	plID, _ := pl["id"].(string)
	if status != http.StatusCreated || pl["target"] != "playlist" || pl["itemCount"] != 2.0 {
		t.Fatalf("stage playlist = %d %v", status, pl)
	}
	if status, body := e.review(t, r.s, "POST", "/api/v1/proposals/"+plID+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatalf("approve playlist = %d %v", status, body)
	}
	if status, body := e.review(t, r.s, "POST", "/api/v1/proposals/"+plID+"/apply", nil); status != http.StatusAccepted || body["started"] != true {
		t.Errorf("apply playlist = %d %v, want 202 started", status, body)
	}

	// An item outside the library is 422 and stages nothing.
	foreignItem, _ := r.saveDraft(t, map[string]any{"title": "Odd", "type": "genre", "items": []string{r.items[0], "no-such-item"}, "target": "collection"})
	if status, body := e.review(t, r.s, "POST", stagePath(foreignItem), nil); status != http.StatusUnprocessableEntity {
		t.Errorf("stage with an outside item = %d %v, want 422", status, body)
	}
	if _, body := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/proposals?limit=200", nil); len(proposalIDs(body)) != 4 {
		t.Errorf("proposals after a refused stage = %v, want the 2 from setup and 2 staged", proposalIDs(body))
	}

	// Unknown and foreign drafts are 404.
	if status, _ := e.review(t, r.s, "POST", stagePath("no-such-draft"), nil); status != http.StatusNotFound {
		t.Errorf("stage unknown draft = %d, want 404", status)
	}
	other := e.signInWithPlex(t, "plex-b")
	fresh, _ := r.saveDraft(t, map[string]any{"title": "Mine", "type": "genre", "items": r.items[:2], "target": "playlist"})
	for _, id := range []string{draftID, fresh} {
		if status, _ := e.review(t, other, "POST", stagePath(id), nil); status != http.StatusNotFound {
			t.Errorf("another user stages %s = %d, want 404", id, status)
		}
	}

	// The library needs a fresh entitlement.
	e.advance(connections.EntitlementTTL)
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unavailable)
	if status, _ := e.review(t, r.s, "POST", stagePath(fresh), nil); status != http.StatusBadGateway {
		t.Errorf("stale stage = %d, want 502", status)
	}
}

func TestStageChatDraftCollectionNeedsTheServerOwner(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-friend", "fake-friend-token")

	col, _ := r.saveDraft(t, map[string]any{"title": "Heists", "type": "genre", "items": r.items[:2], "target": "collection"})
	if status, body := e.review(t, r.s, "POST", stagePath(col), nil); status != http.StatusNotFound {
		t.Errorf("shared user stages a collection draft = %d %v, want 404", status, body)
	}
	pl, _ := r.saveDraft(t, map[string]any{"title": "Late night", "type": "genre", "items": r.items[:2], "target": "playlist"})
	if status, body := e.review(t, r.s, "POST", stagePath(pl), nil); status != http.StatusCreated || body["target"] != "playlist" {
		t.Errorf("shared user stages a playlist draft = %d %v, want 201", status, body)
	}
}

func TestConversationDraftsCarryTheirLiveItems(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)

	_, convID := r.saveDraft(t, map[string]any{
		"title": "Heists", "type": "genre", "items": []string{r.items[2], "gone", r.items[0]}, "target": "collection",
	})
	status, conv := e.review(t, r.s, "GET", "/api/v1/conversations/"+convID, nil)
	drafts, _ := conv["drafts"].([]any)
	if status != http.StatusOK || len(drafts) != 1 {
		t.Fatalf("GET conversation = %d %v", status, conv)
	}
	items, _ := drafts[0].(map[string]any)["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["id"] != r.items[2] || items[1].(map[string]any)["id"] != r.items[0] ||
		items[0].(map[string]any)["title"] == "" {
		t.Errorf("draft items = %v, want the two live items in draft order with titles", items)
	}
}

func TestStageChatAdditionDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	stored, err := r.tn.LibraryItems(ctx, r.libraryID)
	if err != nil || len(stored) < 3 {
		t.Fatalf("LibraryItems = %v %v", stored, err)
	}
	col, err := r.tn.AdoptOutput(ctx, store.Adoption{
		LibraryID: r.libraryID, Kind: "collection", RatingKey: "70", Title: "Heists", ItemRatingKeys: []string{stored[2].RatingKey},
	})
	if err != nil {
		t.Fatal(err)
	}
	addition := map[string]any{
		"title": "Add 2 films to Heists", "type": "plex_collection", "items": r.items[:2], "explanation": "More crews.",
		"target": "collection", "outputId": col.ID, "collection": "Heists",
	}

	draftID, _ := r.saveDraft(t, addition)
	status, staged := e.review(t, r.s, "POST", stagePath(draftID), nil)
	if status != http.StatusCreated || staged["outputId"] != col.ID || staged["outputTitle"] != "Heists" || staged["target"] != "collection" ||
		staged["type"] != "plex_collection" || staged["title"] != "Add 2 films to Heists" || staged["itemCount"] != 2.0 {
		t.Fatalf("stage addition = %d %v, want an add proposal for %s", status, staged, col.ID)
	}
	// The review page shows what the collection holds now beside the films to add.
	held, _ := staged["outputPosters"].([]any)
	if staged["outputItemCount"] != 1.0 || len(held) != 1 || held[0].(map[string]any)["id"] != stored[2].ID {
		t.Errorf("staged addition's collection = %v %v, want its one film %s", staged["outputItemCount"], held, stored[2].ID)
	}
	// So does its row in the review list, by name.
	rowTitle := func() any {
		_, list := e.review(t, r.s, "GET", "/api/v1/proposals?limit=200", nil)
		rows, _ := list["proposals"].([]any)
		for _, row := range rows {
			if m := row.(map[string]any); m["id"] == staged["id"] {
				return m["outputTitle"]
			}
		}
		return "missing"
	}
	if got := rowTitle(); got != "Heists" {
		t.Errorf("addition row outputTitle = %v, want Heists", got)
	}

	// A collection that is no longer managed is 422 and stages nothing.
	gone, _ := r.saveDraft(t, addition)
	if err := r.tn.MarkOutputDeleted(ctx, col.ID); err != nil {
		t.Fatal(err)
	}
	if status, body := e.review(t, r.s, "POST", stagePath(gone), nil); status != http.StatusUnprocessableEntity {
		t.Errorf("stage an addition to a deleted collection = %d %v, want 422", status, body)
	}
	if got := rowTitle(); got != nil {
		t.Errorf("addition row outputTitle after the collection went = %v, want none", got)
	}
	if d, _, err := r.tn.ChatDraft(ctx, gone); err != nil || d.ProposalID != "" {
		t.Errorf("refused draft = %+v %v, want it unstaged", d, err)
	}
}

func TestStageChatAdditionDraftNeedsTheServerOwner(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-friend", "fake-friend-token")

	id, _ := r.saveDraft(t, map[string]any{
		"title": "Add 2 films to Heists", "type": "plex_collection", "items": r.items[:2], "target": "collection", "outputId": "some-output",
	})
	if status, body := e.review(t, r.s, "POST", stagePath(id), nil); status != http.StatusNotFound {
		t.Errorf("shared user stages an addition = %d %v, want 404", status, body)
	}
}

func TestStageChatDraftRefusesARevisedDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)

	old, convID := r.saveDraft(t, map[string]any{"title": "Fourth of July", "type": "genre", "items": r.items[:2], "target": "collection"})
	msg, err := r.tn.AppendChatMessage(ctx, store.NewChatMessage{ConversationID: convID, Role: "assistant"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"title": "Fourth of July", "type": "genre", "items": r.items[:3], "target": "collection", "replaces": old})
	revised, err := r.tn.SaveChatDraft(ctx, convID, msg.ID, raw)
	if err != nil {
		t.Fatal(err)
	}

	_, conv := e.review(t, r.s, "GET", "/api/v1/conversations/"+convID, nil)
	drafts, _ := conv["drafts"].([]any)
	replaced := map[any]any{}
	for _, d := range drafts {
		replaced[d.(map[string]any)["id"]] = d.(map[string]any)["replaced"]
	}
	if len(drafts) != 2 || replaced[old] != true || replaced[revised.ID] != nil {
		t.Errorf("conversation drafts = %v, want only the first one replaced", drafts)
	}
	if status, body := e.review(t, r.s, "POST", stagePath(old), nil); status != http.StatusConflict {
		t.Errorf("stage a replaced draft = %d %v, want 409", status, body)
	}
	if status, body := e.review(t, r.s, "POST", stagePath(revised.ID), nil); status != http.StatusCreated || body["itemCount"] != 3.0 {
		t.Errorf("stage the revision = %d %v, want 201 with 3 films", status, body)
	}
}
