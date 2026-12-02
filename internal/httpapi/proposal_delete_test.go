package httpapi

import (
	"context"
	"net/http"
	"slices"
	"testing"
)

func TestDeleteRejectedProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.playlist

	// Waiting, approved and applying proposals cannot be deleted.
	if status, _ := e.review(t, r.s, "DELETE", path, nil); status != http.StatusConflict {
		t.Errorf("DELETE a staged proposal = %d, want 409", status)
	}
	for _, step := range [][2]string{{"staged", "approved"}, {"approved", "applying"}, {"applying", "apply_pending"}, {"apply_pending", "applied"}} {
		if err := r.tn.SetProposalState(ctx, r.collection, step[0], step[1]); err != nil {
			t.Fatal(err)
		}
		if status, _ := e.review(t, r.s, "DELETE", "/api/v1/proposals/"+r.collection, nil); status != http.StatusConflict {
			t.Errorf("DELETE a %s proposal = %d, want 409", step[1], status)
		}
	}

	if status, body := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "rejected"}); status != http.StatusOK {
		t.Fatalf("reject = %d %v", status, body)
	}
	// Another user's proposal is 404, and stays.
	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "DELETE", path, nil); status != http.StatusNotFound {
		t.Errorf("another user DELETE = %d, want 404", status)
	}
	if status, body := e.review(t, r.s, "DELETE", path, nil); status != http.StatusNoContent {
		t.Fatalf("DELETE a rejected proposal = %d %v, want 204", status, body)
	}
	if status, _ := e.review(t, r.s, "GET", path, nil); status != http.StatusNotFound {
		t.Errorf("GET after delete = %d, want 404", status)
	}
	if status, _ := e.review(t, r.s, "DELETE", path, nil); status != http.StatusNotFound {
		t.Errorf("second DELETE = %d, want 404", status)
	}
	if _, run := e.review(t, r.s, "GET", "/api/v1/proposal-runs/"+r.runID, nil); !slices.Equal(proposalIDs(run), []string{r.collection}) {
		t.Errorf("run after delete = %v, want only the collection", proposalIDs(run))
	}
}

func TestDeleteAllRejectedProposals(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	u := e.newAllLibrariesUser(t, "plex-a", fakeAccountToken)
	other := e.newAllLibrariesUser(t, "plex-b", fakeAccountToken)
	for _, user := range []allLibrariesUser{u, other} {
		for _, id := range user.newest[1:] {
			if status, body := e.review(t, user.s, "POST", "/api/v1/proposals/"+id+"/state", map[string]any{"state": "rejected"}); status != http.StatusOK {
				t.Fatalf("reject = %d %v", status, body)
			}
		}
	}
	movies := u.libs["Movies"]
	rejectedIn := func(lib string) []string {
		_, body := e.review(t, u.s, "GET", "/api/v1/proposals?state=rejected&library="+lib, nil)
		return proposalIDs(body)
	}
	shorts := rejectedIn(u.libs["Shorts"])

	if status, _ := e.review(t, u.s, "DELETE", "/api/v1/proposals", nil); status != http.StatusUnprocessableEntity {
		t.Errorf("DELETE proposals without state=rejected = %d, want 422", status)
	}
	if status, _ := e.review(t, u.s, "DELETE", "/api/v1/proposals?state=staged", nil); status != http.StatusUnprocessableEntity {
		t.Errorf("DELETE proposals?state=staged = %d, want 422", status)
	}
	if status, _ := e.review(t, u.s, "DELETE", "/api/v1/proposals?state=rejected&library="+other.libs["Movies"], nil); status != http.StatusNotFound {
		t.Errorf("DELETE rejected of another user's library = %d, want 404", status)
	}

	status, body := e.review(t, u.s, "DELETE", "/api/v1/proposals?state=rejected&library="+movies, nil)
	if status != http.StatusOK || body["deleted"] != float64(2) {
		t.Fatalf("DELETE rejected in Movies = %d %v, want 2 deleted", status, body)
	}
	if got := rejectedIn(movies); len(got) != 0 {
		t.Errorf("rejected in Movies after delete = %v, want none", got)
	}
	if got := rejectedIn(u.libs["Shorts"]); !slices.Equal(got, shorts) || len(got) != 1 {
		t.Errorf("rejected in Shorts after deleting Movies' = %v, want %v", got, shorts)
	}
	if _, body := e.review(t, u.s, "GET", "/api/v1/proposals?state=staged", nil); !slices.Equal(proposalIDs(body), u.newest[:1]) {
		t.Errorf("staged after delete = %v, want %v", proposalIDs(body), u.newest[:1])
	}

	status, body = e.review(t, u.s, "DELETE", "/api/v1/proposals?state=rejected", nil)
	if status != http.StatusOK || body["deleted"] != float64(1) {
		t.Errorf("DELETE every rejected = %d %v, want 1 deleted", status, body)
	}
	if _, body := e.review(t, other.s, "GET", "/api/v1/proposals?state=rejected", nil); len(proposalIDs(body)) != 3 {
		t.Errorf("another user's rejected proposals = %v, want their 3", proposalIDs(body))
	}
}
