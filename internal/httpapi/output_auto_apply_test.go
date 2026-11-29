package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func autoApplyPath(libraryID, outputID string) string {
	return "/api/v1/libraries/" + libraryID + "/outputs/" + outputID + "/auto-apply"
}

func TestAutoApplyRuleIsForTheCollectionsOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	col := e.applyCollection(t, r)
	e.advance(time.Minute)
	pl := recordPlaylist(t, r, "playlist-1")
	path := autoApplyPath(r.libraryID, col.ID)
	on, off := map[string]any{"enabled": true}, map[string]any{"enabled": false}

	status, body := e.review(t, r.s, "PUT", path, on)
	if status != http.StatusOK || body["autoApply"] != true || body["autoApplySetAt"] != e.clock().UTC().Format(time.RFC3339) {
		t.Fatalf("PUT on = %d %v", status, body)
	}
	_, list := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/outputs", nil)
	for _, o := range list["outputs"].([]any) {
		o := o.(map[string]any)
		if want := o["id"] == col.ID; o["autoApply"] != want {
			t.Errorf("listed %v autoApply = %v, want %v", o["kind"], o["autoApply"], want)
		}
	}
	if status, body := e.review(t, r.s, "PUT", path, off); status != http.StatusOK || body["autoApply"] != false || body["autoApplyOff"] != nil {
		t.Errorf("PUT off = %d %v", status, body)
	}

	// A playlist, another user's output and the wrong library are 404.
	if status, _ := e.review(t, r.s, "PUT", autoApplyPath(r.libraryID, pl.ID), on); status != http.StatusNotFound {
		t.Errorf("PUT on a playlist = %d, want 404", status)
	}
	other := e.newReviewer(t, "plex-friend", "fake-friend-token")
	if status, _ := e.review(t, other.s, "PUT", path, on); status != http.StatusNotFound {
		t.Errorf("another user PUT = %d, want 404", status)
	}
	if status, _ := e.review(t, other.s, "PUT", autoApplyPath(other.libraryID, col.ID), on); status != http.StatusNotFound {
		t.Errorf("another user PUT through their own library = %d, want 404", status)
	}

	// Plex stops reporting them as the owner: the rule turns off, and only
	// the owner may set it.
	if status, _ := e.review(t, r.s, "PUT", path, on); status != http.StatusOK {
		t.Fatal("PUT on")
	}
	conns, err := r.tn.PlexConnections(ctx)
	if err != nil || len(conns) != 1 {
		t.Fatalf("PlexConnections = %v, %v", conns, err)
	}
	conns[0].Role = store.PlexRoleShared
	if _, err := r.tn.SavePlexConnection(ctx, conns[0]); err != nil {
		t.Fatal(err)
	}
	if o, _ := r.tn.ManagedOutput(ctx, col.ID); o.AutoApply || o.AutoApplyOffReason != store.AutoApplyOffLostAccess {
		t.Errorf("after losing the owner role = %+v, want the rule off for lost_access", o)
	}
	status, body = e.review(t, r.s, "PUT", path, on)
	if detail, _ := body["detail"].(string); status != http.StatusConflict || !strings.HasPrefix(detail, "server_owner_required") {
		t.Errorf("shared user PUT = %d %v, want 409 server_owner_required", status, body)
	}
}

func TestAutoApplyRuleTurnsOffWhenTheCollectionDrifts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	col := e.applyCollection(t, r)
	e.syncThenAfterSync(t, r)
	if status, _ := e.review(t, r.s, "PUT", autoApplyPath(r.libraryID, col.ID), map[string]any{"enabled": true}); status != http.StatusOK {
		t.Fatal("PUT on")
	}

	// A sync with no change leaves it on.
	e.syncThenAfterSync(t, r)
	if _, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+col.ID, nil); body["autoApply"] != true {
		t.Fatalf("after an unchanged sync = %v, want on", body)
	}

	// Someone removes a film in Plex; the next sync sees it.
	keys := ratingKeys(t, r, r.items[0])
	if err := e.plexWriter(t, r).RemoveFromCollection(ctx, col.RatingKey, keys[0]); err != nil {
		t.Fatal(err)
	}
	e.syncThenAfterSync(t, r)
	_, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+col.ID, nil)
	off, _ := body["autoApplyOff"].(map[string]any)
	if body["autoApply"] != false || off["reason"] != "drifted" || off["at"] != e.clock().UTC().Format(time.RFC3339) {
		t.Errorf("after Plex changed = %v, want off because it drifted", body)
	}
}

func TestAutoApplyRuleTurnsOffWhenTheServerIsGone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	conns, err := r.tn.PlexConnections(ctx)
	if err != nil || len(conns) != 1 {
		t.Fatalf("PlexConnections = %v, %v", conns, err)
	}
	// A server plex.tv no longer lists for the user, due for a check.
	gone, err := r.tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "gone", MachineIdentifier: "gone-server", Name: "Gone", Role: store.PlexRoleOwner,
		BaseURL: e.plexURL, EndpointKind: store.EndpointRemote, ServerTokenSealed: conns[0].ServerTokenSealed,
		VerifiedAt: e.clock().Add(-connections.EntitlementTTL),
	})
	if err != nil {
		t.Fatal(err)
	}
	lib, err := r.tn.SaveLibrary(ctx, gone.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	col, err := r.tn.AdoptOutput(ctx, store.Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "70", Title: "Westerns"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.tn.SetAutoApply(ctx, col.ID, true); err != nil {
		t.Fatal(err)
	}

	if status, _ := e.review(t, r.s, "GET", "/api/v1/libraries/"+lib.ID+"/outputs", nil); status != http.StatusNotFound {
		t.Errorf("GET outputs on a server no longer shared = %d, want 404", status)
	}
	if o, _ := r.tn.ManagedOutput(ctx, col.ID); o.AutoApply || o.AutoApplyOffReason != store.AutoApplyOffLostAccess {
		t.Errorf("after the check = %+v, want the rule off for lost_access", o)
	}
}
