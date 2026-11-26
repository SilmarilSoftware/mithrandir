package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// TestReviewQueueRows checks what the Review page's queue needs from the
// list: each row's source and the first four of its films for the poster
// stack, in order.
func TestReviewQueueRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	run, err := r.tn.CreateProposalRun(ctx, r.libraryID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	big, err := r.tn.CreateProposal(ctx, store.NewProposal{
		RunID: run.ID, Type: "genre", Title: "Six films", Target: "collection", ItemIDs: r.items[:6],
	})
	if err != nil {
		t.Fatal(err)
	}

	status, body := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/proposals", nil)
	if status != http.StatusOK {
		t.Fatalf("list proposals = %d %v", status, body)
	}
	rows := map[string]map[string]any{}
	for _, p := range body["proposals"].([]any) {
		p := p.(map[string]any)
		rows[p["id"].(string)] = p
	}
	tests := []struct {
		id, source string
		posters    []string
	}{
		{big.ID, "chat", r.items[:4]},
		{r.collection, "auto", r.items[:2]},
	}
	for _, tt := range tests {
		row := rows[tt.id]
		if row["source"] != tt.source {
			t.Errorf("row %s source = %v, want %s", tt.id, row["source"], tt.source)
		}
		posters, _ := row["posters"].([]any)
		got := []string{}
		for _, p := range posters {
			p := p.(map[string]any)
			if p["title"] == "" || p["title"] == nil {
				t.Errorf("row %s poster %v has no title", tt.id, p)
			}
			got = append(got, p["id"].(string))
		}
		if len(got) != len(tt.posters) {
			t.Errorf("row %s posters = %v, want %v", tt.id, got, tt.posters)
			continue
		}
		for i := range got {
			if got[i] != tt.posters[i] {
				t.Errorf("row %s posters = %v, want %v", tt.id, got, tt.posters)
				break
			}
		}
	}
}

// TestEditProposalDescription checks that the description (the proposal's
// explanation) can be edited in place, alone or with the title, and only
// while the proposal is under review.
func TestEditProposalDescription(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection

	status, body := e.review(t, r.s, "PATCH", path, map[string]any{"explanation": "Keaton's own silent features."})
	if status != http.StatusOK || body["explanation"] != "Keaton's own silent features." || body["title"] != "A collection" {
		t.Fatalf("PATCH explanation = %d %v", status, body)
	}
	why, _ := body["why"].(map[string]any)
	if why["explanation"] != "Keaton's own silent features." {
		t.Errorf("why after PATCH = %v, want the new explanation", why)
	}
	status, body = e.review(t, r.s, "PATCH", path, map[string]any{"title": "Keaton", "explanation": ""})
	if status != http.StatusOK || body["title"] != "Keaton" || body["explanation"] != "" {
		t.Errorf("PATCH title and empty explanation = %d %v", status, body)
	}
	if status, _ := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "rejected"}); status != http.StatusOK {
		t.Fatalf("reject = %d", status)
	}
	if status, _ := e.review(t, r.s, "PATCH", path, map[string]any{"explanation": "Late"}); status != http.StatusConflict {
		t.Errorf("PATCH explanation of a rejected proposal = %d, want 409", status)
	}
}
