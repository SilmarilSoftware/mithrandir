package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// The account in testdata/fakeplex/small.json.
const (
	fakeAccountUUID  = "fake-user-0001"
	fakeAccountToken = "fake-account-token"
	pinRoute         = "GET /api/v2/pins/{id}"
)

type signInCall struct {
	status int
	body   map[string]any
	// cookies the response set, by name.
	cookies map[string]*http.Cookie
}

// call posts a JSON body to a sign-in route from the public origin, with the
// sign-in state cookie when state is set.
func (e *authEnv) call(t *testing.T, path string, body any, state string) signInCall {
	t.Helper()
	b, _ := json.Marshal(body)
	r, err := http.NewRequest(http.MethodPost, e.srv.URL+path, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", e.origin)
	if state != "" {
		r.AddCookie(&http.Cookie{Name: e.cookies.SignInName(), Value: state})
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out := signInCall{status: resp.StatusCode, cookies: map[string]*http.Cookie{}}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	for _, c := range resp.Cookies() {
		out.cookies[c.Name] = c
	}
	return out
}

// start begins a sign-in and returns its state cookie value.
func (e *authEnv) start(t *testing.T, kind, capability, returnTo string) string {
	t.Helper()
	c := e.call(t, "/api/v1/auth/plex/start", map[string]string{"kind": kind, "capability": capability, "returnTo": returnTo}, "")
	if c.status != http.StatusCreated {
		t.Fatalf("start %s = %d %v, want 201", kind, c.status, c.body)
	}
	// A __Host- cookie must use Path=/; a plain one stays on the sign-in routes.
	wantPath := "/api/v1/auth/plex"
	if e.cookies.HostPrefixed() {
		wantPath = "/"
	}
	// A plain-HTTP LAN address drops Secure, which browsers refuse there.
	wantSecure := e.cookies.Session("", time.Time{}).Secure
	cookie := c.cookies[e.cookies.SignInName()]
	if cookie == nil || cookie.Value == "" || !cookie.HttpOnly || cookie.Secure != wantSecure || cookie.Path != wantPath {
		t.Fatalf("start set sign-in cookie %+v, want HttpOnly, Secure %v, on %s", cookie, wantSecure, wantPath)
	}
	authURL, _ := c.body["authUrl"].(string)
	if !strings.HasPrefix(authURL, auth.PlexAuthURL+"#?") || !strings.Contains(authURL, "clientID=test-client") || !strings.Contains(authURL, "code=FAKEPIN") {
		t.Errorf("authUrl = %q", authURL)
	}
	return cookie.Value
}

func (e *authEnv) poll(t *testing.T, state string) signInCall {
	t.Helper()
	return e.call(t, "/api/v1/auth/plex/poll", map[string]string{}, state)
}

// approve is the person approving the test's only PIN on plex.tv.
func (e *authEnv) approve(t *testing.T) {
	t.Helper()
	if err := e.plex.AuthorizePIN(1); err != nil {
		t.Fatal(err)
	}
}

// signedInAs polls a sign-in whose PIN was approved and checks the session
// it starts belongs to a user with role.
func (e *authEnv) signedInAs(t *testing.T, state string, role store.Role, returnTo string) store.User {
	t.Helper()
	c := e.poll(t, state)
	if c.status != http.StatusOK || c.body["status"] != "signedIn" || c.body["returnTo"] != returnTo {
		t.Fatalf("poll after approval = %d %v, want 200 signedIn to %s", c.status, c.body, returnTo)
	}
	session := c.cookies[e.cookies.SessionName()]
	if session == nil || session.Value == "" {
		t.Fatalf("poll set no session cookie: %v", c.cookies)
	}
	if cleared := c.cookies[e.cookies.SignInName()]; cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("poll did not clear the sign-in cookie: %+v", cleared)
	}
	resp, body := e.do(t, req{method: "GET", path: "/api/v1/auth/session", token: session.Value})
	user, _ := body["user"].(map[string]any)
	u, err := e.st.UserByPlexUUID(context.Background(), fakeAccountUUID)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || user["role"] != string(role) || user["id"] != u.ID {
		t.Fatalf("session after sign-in = %d %v, want %s %s", resp.StatusCode, body, role, u.ID)
	}
	return u
}

func TestPlexSignInSetup(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	link, err := e.setup.IssueLink(ctx, testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	_, capability, _ := strings.Cut(link, "#")

	state := e.start(t, auth.KindSetup, capability, "/library?page=2")
	if c := e.poll(t, state); c.status != http.StatusAccepted || c.body["status"] != "pending" {
		t.Fatalf("poll before approval = %d %v, want 202 pending", c.status, c.body)
	}
	e.approve(t)
	u := e.signedInAs(t, state, store.RoleAdmin, "/library?page=2")
	if u.Username != "demo-owner" || u.DisplayName != "Demo Owner" {
		t.Errorf("new user = %q %q, want the Plex account's names", u.Username, u.DisplayName)
	}

	// The Plex token is stored sealed and bound to the user.
	tn, err := e.st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	cred, err := tn.PlexCredential(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(cred.AccountTokenSealed, []byte(fakeAccountToken)) {
		t.Error("plex token stored in plaintext")
	}
	if got, err := e.sealer.Open(cred.AccountTokenSealed, auth.PlexTokenAD(u.ID)); err != nil || string(got) != fakeAccountToken {
		t.Errorf("open sealed plex token = %q, %v", got, err)
	}

	// The flow and the setup link are both used up.
	if c := e.poll(t, state); c.status != http.StatusNotFound {
		t.Errorf("second poll = %d %v, want 404", c.status, c.body)
	}
	if c := e.call(t, "/api/v1/auth/plex/start", map[string]string{"kind": "setup", "capability": capability}, ""); c.status != http.StatusNotFound {
		t.Errorf("start with a claimed setup link = %d %v, want 404", c.status, c.body)
	}
}

// Without an HTTPS public URL the cookies keep their plain names, the
// sign-in cookie stays on the sign-in routes, and on a LAN name they drop
// Secure.
func TestPlexSignInOverPlainHTTP(t *testing.T) {
	t.Parallel()
	const origin = "http://mithrandir.local:8080"
	e := newAuthEnv(t, origin)
	if e.cookies.SessionName() != auth.CookieName {
		t.Fatalf("session cookie name = %q, want %q", e.cookies.SessionName(), auth.CookieName)
	}
	link, err := e.setup.IssueLink(context.Background(), origin)
	if err != nil {
		t.Fatal(err)
	}
	_, capability, _ := strings.Cut(link, "#")
	state := e.start(t, auth.KindSetup, capability, "/")
	e.approve(t)
	e.signedInAs(t, state, store.RoleAdmin, "/")
}

func TestPlexSignInLogin(t *testing.T) {
	t.Parallel()

	t.Run("existing user", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		e.signIn(t, fakeAccountUUID, store.RoleMember)
		state := e.start(t, auth.KindLogin, "", "")
		e.approve(t)
		e.signedInAs(t, state, store.RoleMember, "/")
	})
	t.Run("unknown account", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		e.signIn(t, "someone-else", store.RoleAdmin)
		state := e.start(t, auth.KindLogin, "", "")
		e.approve(t)
		if c := e.poll(t, state); c.status != http.StatusForbidden || c.cookies[e.cookies.SessionName()] != nil {
			t.Errorf("poll = %d %v, want 403 and no session", c.status, c.body)
		}
		if _, err := e.st.UserByPlexUUID(context.Background(), fakeAccountUUID); err == nil {
			t.Error("a login created a user")
		}
	})
	t.Run("disabled user", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		e.signIn(t, fakeAccountUUID, store.RoleMember)
		u, _ := e.st.UserByPlexUUID(context.Background(), fakeAccountUUID)
		if err := e.st.DisableUser(context.Background(), u.ID); err != nil {
			t.Fatal(err)
		}
		state := e.start(t, auth.KindLogin, "", "")
		e.approve(t)
		if c := e.poll(t, state); c.status != http.StatusForbidden {
			t.Errorf("poll = %d %v, want 403", c.status, c.body)
		}
	})
}

// In demo mode the demo Plex owner's login makes them the first admin, so a
// hosted demo needs no setup link from its logs. Nobody else gets that.
func TestPlexSignInDemoOwner(t *testing.T) {
	t.Parallel()
	demoEnv := func(t *testing.T, owner string) *authEnv {
		t.Helper()
		fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
		if err != nil {
			t.Fatal(err)
		}
		return newAuthEnvWith(t, testOrigin, fx, func(p *auth.PlexSignIn) { p.DemoOwnerUUID = owner })
	}

	t.Run("owner on a new instance becomes the admin", func(t *testing.T) {
		t.Parallel()
		e := demoEnv(t, fakeAccountUUID)
		state := e.start(t, auth.KindLogin, "", "")
		e.approve(t)
		u := e.signedInAs(t, state, store.RoleAdmin, "/")
		if u.DisplayName != "Demo Owner" {
			t.Errorf("new admin = %q, want the Plex account's name", u.DisplayName)
		}
		// Signing in again finds the same user.
		state = e.start(t, auth.KindLogin, "", "")
		if err := e.plex.AuthorizePIN(2); err != nil {
			t.Fatal(err)
		}
		if again := e.signedInAs(t, state, store.RoleAdmin, "/"); again.ID != u.ID {
			t.Errorf("second sign-in = %s, want %s", again.ID, u.ID)
		}
	})
	t.Run("owner once someone else is admin", func(t *testing.T) {
		t.Parallel()
		e := demoEnv(t, fakeAccountUUID)
		e.signIn(t, "someone-else", store.RoleAdmin)
		state := e.start(t, auth.KindLogin, "", "")
		e.approve(t)
		if c := e.poll(t, state); c.status != http.StatusForbidden {
			t.Errorf("poll = %d %v, want 403", c.status, c.body)
		}
	})
	t.Run("another account on a new instance", func(t *testing.T) {
		t.Parallel()
		e := demoEnv(t, "fake-user-9999")
		state := e.start(t, auth.KindLogin, "", "")
		e.approve(t)
		if c := e.poll(t, state); c.status != http.StatusForbidden {
			t.Errorf("poll = %d %v, want 403", c.status, c.body)
		}
		if has, _ := e.st.HasUsers(context.Background()); has {
			t.Error("a login by someone other than the demo owner created a user")
		}
	})
}

func TestPlexSignInMember(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	e.signIn(t, "the-admin", store.RoleAdmin)
	admin, _ := e.st.UserByPlexUUID(ctx, "the-admin")
	tn, _ := e.st.Tenant(ctx, admin.ID)
	if _, err := tn.CreateMemberInvitation(ctx, auth.HashCapability("invite-cap"), t0.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	for _, capability := range []string{"", "wrong-cap"} {
		c := e.call(t, "/api/v1/auth/plex/start", map[string]string{"kind": "member", "capability": capability}, "")
		if c.status != http.StatusNotFound {
			t.Errorf("start member with capability %q = %d %v, want 404", capability, c.status, c.body)
		}
	}
	state := e.start(t, auth.KindMember, "invite-cap", "/servers")
	e.approve(t)
	if u := e.signedInAs(t, state, store.RoleMember, "/servers"); u.Username != "demo-owner" {
		t.Errorf("new member username = %q", u.Username)
	}
	if c := e.call(t, "/api/v1/auth/plex/start", map[string]string{"kind": "member", "capability": "invite-cap"}, ""); c.status != http.StatusNotFound {
		t.Errorf("start with a used invitation = %d %v, want 404", c.status, c.body)
	}
}

func TestPlexSignInRefused(t *testing.T) {
	t.Parallel()

	t.Run("denied PIN", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		state := e.start(t, auth.KindLogin, "", "")
		e.plex.Fail(pinRoute, fakeplex.Unauthorized)
		if c := e.poll(t, state); c.status != http.StatusNotFound {
			t.Fatalf("poll a denied PIN = %d %v, want 404", c.status, c.body)
		}
		// The flow is over even if Plex would answer now.
		e.plex.Fail(pinRoute, fakeplex.None)
		e.approve(t)
		if c := e.poll(t, state); c.status != http.StatusNotFound {
			t.Errorf("poll after a denial = %d %v, want 404", c.status, c.body)
		}
	})
	t.Run("expired flow", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		e.signIn(t, fakeAccountUUID, store.RoleMember)
		state := e.start(t, auth.KindLogin, "", "")
		e.approve(t)
		e.advance(auth.SignInTTL)
		if c := e.poll(t, state); c.status != http.StatusNotFound || c.cookies[e.cookies.SessionName()] != nil {
			t.Errorf("poll an expired flow = %d %v, want 404 and no session", c.status, c.body)
		}
	})
	t.Run("no or unknown state", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		for _, state := range []string{"", "made-up"} {
			if c := e.poll(t, state); c.status != http.StatusNotFound {
				t.Errorf("poll with state %q = %d %v, want 404", state, c.status, c.body)
			}
		}
	})
	t.Run("plex unavailable", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		e.plex.Fail("POST /api/v2/pins", fakeplex.Unavailable)
		if c := e.call(t, "/api/v1/auth/plex/start", map[string]string{"kind": "login"}, ""); c.status != http.StatusBadGateway {
			t.Errorf("start = %d %v, want 502", c.status, c.body)
		}
	})
	t.Run("setup without a live link", func(t *testing.T) {
		t.Parallel()
		e := newAuthEnv(t, testOrigin)
		if c := e.call(t, "/api/v1/auth/plex/start", map[string]string{"kind": "setup", "capability": "nope"}, ""); c.status != http.StatusNotFound {
			t.Errorf("start = %d %v, want 404", c.status, c.body)
		}
	})
}

func TestPlexSignInReturnTo(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	for _, bad := range []string{
		"https://evil.example/", "//evil.example/", "/\\evil.example", "evil", "javascript:alert(1)", "/a\nb",
	} {
		c := e.call(t, "/api/v1/auth/plex/start", map[string]string{"kind": "login", "returnTo": bad}, "")
		if c.status != http.StatusUnprocessableEntity {
			t.Errorf("returnTo %q = %d %v, want 422", bad, c.status, c.body)
		}
	}
	if len(e.plex.Writes()) != 0 {
		t.Error("a refused start created a PIN")
	}
}
