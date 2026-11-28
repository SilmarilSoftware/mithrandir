package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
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
	return e.signInWithPlexToken(t, plexUUID, fakeAccountToken)
}

// signInWithPlexToken is signInWithPlex for the Plex account with this
// token, such as a friend the server is shared with.
func (e *authEnv) signInWithPlexToken(t *testing.T, plexUUID, accountToken string) auth.Started {
	t.Helper()
	return e.signInWithPlexTokenAs(t, plexUUID, accountToken, store.RoleMember)
}

// signInWithPlexTokenAs is signInWithPlexToken for a user with the given
// Mithrandir role.
func (e *authEnv) signInWithPlexTokenAs(t *testing.T, plexUUID, accountToken string, role store.Role) auth.Started {
	t.Helper()
	ctx := context.Background()
	s := e.signIn(t, plexUUID, role)
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := e.sealer.Seal([]byte(accountToken), auth.PlexTokenAD(s.Session.UserID))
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

	tn, err := e.st.Tenant(context.Background(), s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if conns, err := tn.PlexConnections(context.Background()); err != nil || len(conns) != 0 {
		t.Errorf("connections after failures = %v, %v, want none", conns, err)
	}
}

// A Plex 401 on the account token, from any plex.tv call, revokes the stored
// credential and every one of the user's sessions.
func TestPlexUnauthorizedSignsOut(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		call func(t *testing.T, e *authEnv, s auth.Started) result
	}{
		{"list servers", func(t *testing.T, e *authEnv, s auth.Started) result {
			resp, _ := e.do(t, req{method: "GET", path: "/api/v1/servers", token: s.Token})
			return resp
		}},
		{"connect", func(t *testing.T, e *authEnv, s auth.Started) result {
			resp, _ := e.do(t, req{
				method: "POST", path: "/api/v1/servers/" + ownedServer + "/connect",
				token: s.Token, origin: testOrigin, csrf: s.CSRFToken,
			})
			return resp
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newAuthEnv(t, testOrigin)
			s := e.signInWithPlex(t, "plex-a")
			other := e.secondSession(t, s)
			e.plex.Fail("GET /api/v2/resources", fakeplex.Unauthorized)
			e.wantSignedOut(t, tt.call(t, e, s), s, other)
		})
	}
}

// A 401 from a Plex Media Server is about its server token, not the user's
// plex.tv account: it fails that call but keeps the credential and sessions.
func TestServerUnauthorizedKeepsSignIn(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	s := e.signInWithPlex(t, "plex-a")
	other := e.secondSession(t, s)

	// Connecting checks /identity with the server token.
	e.plex.Fail("GET /identity", fakeplex.Unauthorized)
	e.plex.Fail("GET /servers/{machineID}/identity", fakeplex.Unauthorized)
	if status, body := e.connect(t, s, ownedServer); status != http.StatusBadGateway {
		t.Errorf("connect with the server refusing its token = %d %v, want 502", status, body)
	}
	e.plex.Fail("GET /identity", fakeplex.None)
	e.plex.Fail("GET /servers/{machineID}/identity", fakeplex.None)

	// A sync job reads the libraries with the server token.
	if status, body := e.connect(t, s, ownedServer); status != http.StatusOK {
		t.Fatalf("connect = %d %v", status, body)
	}
	e.plex.Fail("GET /library/sections", fakeplex.Unauthorized)
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(catalog.SyncJobType, e.catalog.Sync)
	if n, err := runner.Drain(ctx); err != nil || n != 1 {
		t.Fatalf("drain = %d, %v, want one sync run", n, err)
	}
	_, body := e.do(t, req{method: "GET", path: "/api/v1/libraries", token: s.Token})
	if libs, _ := body["libraries"].([]any); len(libs) != 0 {
		t.Errorf("libraries after a refused sync = %v, want none", libs)
	}

	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tn.PlexCredential(ctx); err != nil {
		t.Errorf("plex credential after a server 401 = %v, want kept", err)
	}
	for _, sess := range []auth.Started{s, other} {
		if got := e.status(t, req{method: "GET", path: "/api/v1/auth/session", token: sess.Token}); got != http.StatusOK {
			t.Errorf("session %s after a server 401 = %d, want 200", sess.Session.ID, got)
		}
	}
	if got := e.status(t, req{method: "GET", path: "/api/v1/servers", token: s.Token}); got != http.StatusOK {
		t.Errorf("GET servers after a server 401 = %d, want 200", got)
	}
}

// secondSession starts another session for s's user, as from another browser.
func (e *authEnv) secondSession(t *testing.T, s auth.Started) auth.Started {
	t.Helper()
	tn, err := e.st.Tenant(context.Background(), s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.sessions.Start(context.Background(), tn)
	if err != nil {
		t.Fatal(err)
	}
	return other
}

// wantSignedOut checks a response to a refused Plex token: 401 with the
// cookie cleared, the credential gone and every session revoked.
func (e *authEnv) wantSignedOut(t *testing.T, resp result, sessions ...auth.Started) {
	t.Helper()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	cleared := false
	for _, c := range resp.Cookies() {
		cleared = cleared || (c.Name == e.cookies.SessionName() && c.Value == "" && c.MaxAge < 0)
	}
	if !cleared {
		t.Errorf("cookies = %v, want the session cookie cleared", resp.Cookies())
	}
	tn, err := e.st.Tenant(context.Background(), sessions[0].Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tn.PlexCredential(context.Background()); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("plex credential after 401 = %v, want ErrNotFound", err)
	}
	for _, s := range sessions {
		if got := e.status(t, req{method: "GET", path: "/api/v1/auth/session", token: s.Token}); got != http.StatusUnauthorized {
			t.Errorf("session %s after 401 = %d, want 401", s.Session.ID, got)
		}
	}
}

func TestEntitlementRevalidation(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	s := e.signInWithPlex(t, "plex-a")
	_, body := e.connect(t, s, ownedServer)
	id, _ := body["id"].(string)
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	get := func() (result, map[string]any) {
		return e.do(t, req{method: "GET", path: "/api/v1/connections/" + id, token: s.Token})
	}

	// Pretend the stored role is stale, so a fresh check shows up as a
	// refreshed role.
	c, err := tn.PlexConnection(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	c.Role = store.PlexRoleShared
	if _, err := tn.SavePlexConnection(ctx, c); err != nil {
		t.Fatal(err)
	}

	// Within 15 minutes the last check stands, so Plex is not asked.
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unavailable)
	e.advance(connections.EntitlementTTL - time.Second)
	if resp, body := get(); resp.StatusCode != http.StatusOK || body["role"] != "shared" {
		t.Errorf("GET fresh connection = %d %v, want 200 without a check", resp.StatusCode, body)
	}

	// At 15 minutes it checks again and fails closed when Plex cannot answer.
	e.advance(time.Second)
	if resp, body := get(); resp.StatusCode != http.StatusBadGateway {
		t.Errorf("GET stale connection with plex.tv down = %d %v, want 502", resp.StatusCode, body)
	}

	// A good check refreshes the role and the check time.
	e.plex.Fail("GET /api/v2/resources", fakeplex.None)
	if resp, body := get(); resp.StatusCode != http.StatusOK || body["role"] != "owner" ||
		body["verifiedAt"] != e.clock().UTC().Format(time.RFC3339) {
		t.Errorf("GET after a good check = %d %v, want role owner checked now", resp.StatusCode, body)
	}
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unavailable)
	if resp, _ := get(); resp.StatusCode != http.StatusOK {
		t.Errorf("GET just after a good check = %d, want 200", resp.StatusCode)
	}
	e.plex.Fail("GET /api/v2/resources", fakeplex.None)

	// A server plex.tv no longer lists for the user is 404.
	gone, err := tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "gone", MachineIdentifier: "gone-server", Name: "Gone", Role: store.PlexRoleShared,
		BaseURL: e.plexURL, EndpointKind: store.EndpointRemote, ServerTokenSealed: c.ServerTokenSealed,
		VerifiedAt: e.clock().Add(-connections.EntitlementTTL),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.status(t, req{method: "GET", path: "/api/v1/connections/" + gone.ID, token: s.Token}); got != http.StatusNotFound {
		t.Errorf("GET connection to a server no longer shared = %d, want 404", got)
	}

	// A 401 from plex.tv on the check signs the user out everywhere.
	other := e.secondSession(t, s)
	bystander := e.signInWithPlex(t, "plex-b")
	e.advance(connections.EntitlementTTL)
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unauthorized)
	resp, _ := get()
	e.wantSignedOut(t, resp, s, other)
	if got := e.status(t, req{method: "GET", path: "/api/v1/auth/session", token: bystander.Token}); got != http.StatusOK {
		t.Errorf("another user's session after the 401 = %d, want 200", got)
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
