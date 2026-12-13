package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Disconnecting a server deletes the user's connection and everything
// under it, writes nothing to Plex, leaves another user of the server as
// they were, and does not come back on its own.
func TestDisconnectServer(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	a := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	collection := e.applyCollection(t, a)
	_, b, libsB := e.syncedUser(t, "plex-b", fakeAccountToken, store.RoleMember)
	lib, err := a.tn.Library(ctx, a.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	connID := lib.ConnectionID
	del := func(s reviewer, id string) int {
		t.Helper()
		status, _ := e.send(t, s.s, "DELETE", "/api/v1/connections/"+id, "")
		return status
	}

	// Another user's connection is not found, and stays.
	if got := del(reviewer{s: e.signInWithPlex(t, "plex-c")}, connID); got != http.StatusNotFound {
		t.Errorf("DELETE another user's connection = %d, want 404", got)
	}

	// A sync queued before the disconnect cannot bring the server back.
	if _, _, err := e.catalog.StartSync(ctx, a.tn, connID); err != nil {
		t.Fatal(err)
	}
	writes := len(e.plex.Writes())
	if got := del(a, connID); got != http.StatusNoContent {
		t.Fatalf("DELETE connection = %d, want 204", got)
	}
	e.drainSyncs(t)
	if w := e.writesSince(writes); len(w) != 0 {
		t.Errorf("Plex writes after a disconnect = %v, want none", w)
	}
	if libs, err := a.tn.Libraries(ctx); err != nil || len(libs) != 0 {
		t.Errorf("libraries after disconnect = %+v, %v, want none", libs, err)
	}
	for _, path := range []string{
		"/api/v1/connections/" + connID,
		"/api/v1/libraries/" + a.libraryID,
		"/api/v1/proposals/" + a.playlist,
		"/api/v1/outputs/" + collection.ID,
	} {
		if got, _ := e.as(t, a.s, "GET", path); got != http.StatusNotFound {
			t.Errorf("GET %s after disconnect = %d, want 404", path, got)
		}
	}
	if got := del(a, connID); got != http.StatusNotFound {
		t.Errorf("second DELETE = %d, want 404", got)
	}
	// The other user of the server keeps their libraries.
	if libs, err := b.Libraries(ctx); err != nil || len(libs) != len(libsB) {
		t.Errorf("other user's libraries = %+v, %v, want their %d", libs, err, len(libsB))
	}

	// The server is listed to connect again, not connected.
	_, body := e.as(t, a.s, "GET", "/api/v1/servers")
	for _, sv := range body["servers"].([]any) {
		sv := sv.(map[string]any)
		if sv["machineIdentifier"] == ownedServer && (sv["connectionId"] != nil || sv["listed"] != true) {
			t.Errorf("server after disconnect = %v, want listed and not connected", sv)
		}
	}
}

// A connected server plex.tv no longer lists is still listed, so it can be
// disconnected, and disconnecting needs no check with plex.tv.
func TestDisconnectServerPlexNoLongerLists(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	s := e.signInWithPlex(t, "plex-a")
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	gone, err := tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "gone", MachineIdentifier: "gone-server", Name: "Gone", Role: store.PlexRoleShared,
		BaseURL: e.plexURL, EndpointKind: store.EndpointRemote, ServerTokenSealed: []byte("sealed"),
		VerifiedAt: e.clock().Add(-connections.EntitlementTTL),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, body := e.as(t, s, "GET", "/api/v1/servers")
	servers, _ := body["servers"].([]any)
	if len(servers) != 3 {
		t.Fatalf("servers = %v, want plex.tv's two and the one it no longer lists", servers)
	}
	last, _ := servers[2].(map[string]any)
	if last["machineIdentifier"] != "gone-server" || last["name"] != "Gone" || last["role"] != "shared" ||
		last["connectionId"] != gone.ID || last["listed"] != false {
		t.Errorf("unlisted server = %v", last)
	}
	for _, sv := range servers[:2] {
		if sv.(map[string]any)["listed"] != true {
			t.Errorf("server plex.tv lists = %v, want listed", sv)
		}
	}

	e.plex.Fail("GET /api/v2/resources", fakeplex.Unavailable)
	if got, _ := e.send(t, s, "DELETE", "/api/v1/connections/"+gone.ID, ""); got != http.StatusNoContent {
		t.Errorf("DELETE with plex.tv down = %d, want 204", got)
	}
	if _, err := tn.PlexConnection(ctx, gone.ID); err == nil {
		t.Error("connection still stored after disconnect")
	}
}
