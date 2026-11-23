package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// The servers in testdata/fakeplex/small.json.
const (
	ownedServer  = "fake-pms-0001"
	sharedServer = "fake-pms-0002"
)

// signInWithPlex signs in a member whose sealed plex.tv token is saved, as
// after a real Plex sign-in.
func (e *authEnv) signInWithPlex(t *testing.T, plexUUID string) auth.Started {
	t.Helper()
	ctx := context.Background()
	s := e.signIn(t, plexUUID, store.RoleMember)
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := e.sealer.Seal([]byte(fakeAccountToken), auth.PlexTokenAD(s.Session.UserID))
	if err != nil {
		t.Fatal(err)
	}
	if err := tn.SavePlexCredential(ctx, store.PlexCredential{AccountTokenSealed: sealed, VerifiedAt: e.clock()}); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *authEnv) connect(t *testing.T, s auth.Started, machineID string) (int, map[string]any) {
	t.Helper()
	resp, body := e.do(t, req{
		method: "POST", path: "/api/v1/servers/" + machineID + "/connect",
		token: s.Token, origin: testOrigin, csrf: s.CSRFToken,
	})
	return resp.StatusCode, body
}

func TestListAndConnectServers(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	s := e.signInWithPlex(t, "plex-a")

	resp, body := e.do(t, req{method: "GET", path: "/api/v1/servers", token: s.Token})
	servers, _ := body["servers"].([]any)
	if resp.StatusCode != http.StatusOK || len(servers) != 2 {
		t.Fatalf("GET servers = %d %v, want 200 with the owned and the shared server", resp.StatusCode, body)
	}
	for i, want := range []map[string]any{
		{"machineIdentifier": ownedServer, "name": "Demo Plex Server", "role": "owner", "connectionId": nil},
		{"machineIdentifier": sharedServer, "name": "Friend's Plex", "role": "shared", "connectionId": nil},
	} {
		got, _ := servers[i].(map[string]any)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("server %d %s = %v, want %v", i, k, got[k], v)
			}
		}
	}

	tests := []struct {
		machineID, role, kind, endpoint, token string
	}{
		// The owned server's only endpoint is local direct.
		{ownedServer, "owner", "local", e.plexURL, "fake-server-token"},
		// The shared server lists a relay first and a stale local address
		// that answers as another server: identity rejects the local one and
		// remote direct wins over the relay.
		{sharedServer, "shared", "remote", e.plexURL + "/servers/" + sharedServer, "fake-shared-server-token"},
	}
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, tt := range tests {
		status, body := e.connect(t, s, tt.machineID)
		if status != http.StatusOK || body["machineIdentifier"] != tt.machineID || body["role"] != tt.role ||
			body["endpointKind"] != tt.kind || body["endpoint"] != tt.endpoint {
			t.Fatalf("connect %s = %d %v, want %s via %s %s", tt.machineID, status, body, tt.role, tt.kind, tt.endpoint)
		}
		id, _ := body["id"].(string)
		ids[tt.machineID] = id
		c, err := tn.PlexConnection(ctx, id)
		if err != nil {
			t.Fatalf("stored connection %s: %v", id, err)
		}
		if bytes.Contains(c.ServerTokenSealed, []byte(tt.token)) {
			t.Error("server token stored in plaintext")
		}
		if got, err := e.sealer.Open(c.ServerTokenSealed, connections.ServerTokenAD(id)); err != nil || string(got) != tt.token {
			t.Errorf("open sealed server token = %q, %v, want %q", got, err, tt.token)
		}
		if raw, _ := json.Marshal(body); bytes.Contains(raw, []byte(tt.token)) {
			t.Error("connection response carries the server token")
		}
		resp, got := e.do(t, req{method: "GET", path: "/api/v1/connections/" + id, token: s.Token})
		if resp.StatusCode != http.StatusOK || got["id"] != id || got["role"] != tt.role {
			t.Errorf("GET connection %s = %d %v", id, resp.StatusCode, got)
		}
	}

	// Connecting again refreshes the same connection.
	if status, body := e.connect(t, s, ownedServer); status != http.StatusOK || body["id"] != ids[ownedServer] {
		t.Errorf("reconnect = %d %v, want the same connection %s", status, body, ids[ownedServer])
	}
	_, body = e.do(t, req{method: "GET", path: "/api/v1/servers", token: s.Token})
	servers, _ = body["servers"].([]any)
	for _, sv := range servers {
		sv, _ := sv.(map[string]any)
		if id, _ := sv["machineIdentifier"].(string); sv["connectionId"] != ids[id] {
			t.Errorf("server %s connectionId = %v, want %s", id, sv["connectionId"], ids[id])
		}
	}
	_, body = e.do(t, req{method: "GET", path: "/api/v1/connections", token: s.Token})
	if list, _ := body["connections"].([]any); len(list) != 2 {
		t.Errorf("GET connections = %v, want both", body)
	}

	if status, _ := e.connect(t, s, "not-a-server"); status != http.StatusNotFound {
		t.Errorf("connect unknown server = %d, want 404", status)
	}

	// Another user sees none of it: foreign connection IDs are 404.
	other := e.signInWithPlex(t, "plex-b")
	for _, id := range ids {
		if got := e.status(t, req{method: "GET", path: "/api/v1/connections/" + id, token: other.Token}); got != http.StatusNotFound {
			t.Errorf("GET another user's connection = %d, want 404", got)
		}
	}
	_, body = e.do(t, req{method: "GET", path: "/api/v1/connections", token: other.Token})
	if list, _ := body["connections"].([]any); len(list) != 0 {
		t.Errorf("other user's connections = %v, want none", body)
	}
}

func TestConnectServerFailures(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	s := e.signInWithPlex(t, "plex-a")

	if got := e.status(t, req{method: "GET", path: "/api/v1/servers"}); got != http.StatusUnauthorized {
		t.Errorf("GET servers signed out = %d, want 401", got)
	}
	if got := e.status(t, req{method: "POST", path: "/api/v1/servers/" + ownedServer + "/connect", token: s.Token, origin: testOrigin}); got != http.StatusForbidden {
		t.Errorf("connect without CSRF token = %d, want 403", got)
	}

	// No endpoint answers as the server.
	e.plex.Fail("GET /identity", fakeplex.Unavailable)
	if status, body := e.connect(t, s, ownedServer); status != http.StatusBadGateway {
		t.Errorf("connect with no answering endpoint = %d %v, want 502", status, body)
	}
	e.plex.Fail("GET /identity", fakeplex.None)

	// plex.tv refuses the account token.
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unauthorized)
	if got := e.status(t, req{method: "GET", path: "/api/v1/servers", token: s.Token}); got != http.StatusBadGateway {
		t.Errorf("GET servers when plex.tv refuses = %d, want 502", got)
	}
	if status, _ := e.connect(t, s, ownedServer); status != http.StatusBadGateway {
		t.Errorf("connect when plex.tv refuses = %d, want 502", status)
	}
	tn, err := e.st.Tenant(context.Background(), s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if conns, err := tn.PlexConnections(context.Background()); err != nil || len(conns) != 0 {
		t.Errorf("connections after failures = %v, %v, want none", conns, err)
	}
}

func TestConnectQueuesOneSync(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	s := e.signInWithPlex(t, "plex-a")
	status, body := e.connect(t, s, ownedServer)
	if status != http.StatusOK {
		t.Fatalf("connect = %d %v", status, body)
	}
	id, _ := body["id"].(string)
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tn.JobRuns(ctx, 10)
	if err != nil || len(runs) != 1 || runs[0].Type != catalog.SyncJobType || string(runs[0].Payload) != id {
		t.Fatalf("job runs after connect = %+v, %v, want one sync of %s", runs, err, id)
	}

	// Asking again while it is queued reports the same job.
	sync := req{method: "POST", path: "/api/v1/connections/" + id + "/sync", token: s.Token, origin: testOrigin, csrf: s.CSRFToken}
	resp, body := e.do(t, sync)
	job, _ := body["job"].(map[string]any)
	if resp.StatusCode != http.StatusAccepted || body["started"] != false || job["id"] != runs[0].ID || job["status"] != "queued" {
		t.Errorf("POST sync = %d %v, want 202 reporting job %s", resp.StatusCode, body, runs[0].ID)
	}
	if runs, _ := tn.JobRuns(ctx, 10); len(runs) != 1 {
		t.Errorf("job runs = %d, want still one", len(runs))
	}

	other := e.signInWithPlex(t, "plex-b")
	sync.token, sync.csrf = other.Token, other.CSRFToken
	if got := e.status(t, sync); got != http.StatusNotFound {
		t.Errorf("POST sync of another user's connection = %d, want 404", got)
	}
}
