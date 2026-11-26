package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// as sends an admin API request with the session's cookie, Origin and CSRF
// token.
func (e *authEnv) as(t *testing.T, s auth.Started, method, path string) (int, map[string]any) {
	t.Helper()
	resp, body := e.do(t, req{method: method, path: path, token: s.Token, origin: testOrigin, csrf: s.CSRFToken})
	return resp.StatusCode, body
}

func (e *authEnv) userStatus(t *testing.T, admin auth.Started, id string) string {
	t.Helper()
	_, body := e.as(t, admin, "GET", "/api/v1/admin/users")
	users, _ := body["users"].([]any)
	for _, u := range users {
		if m, _ := u.(map[string]any); m["id"] == id {
			s, _ := m["status"].(string)
			return s
		}
	}
	return "absent"
}

func TestAdminRoutesHiddenFromMembers(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	member := e.signIn(t, "plex-member", store.RoleMember)
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/v1/admin/users"},
		{"POST", "/api/v1/admin/users/" + admin.Session.UserID + "/disable"},
		{"DELETE", "/api/v1/admin/users/" + admin.Session.UserID},
		{"GET", "/api/v1/admin/invitations"},
		{"POST", "/api/v1/admin/invitations"},
		{"DELETE", "/api/v1/admin/invitations/id-001"},
	} {
		if got, body := e.as(t, member, r.method, r.path); got != http.StatusNotFound {
			t.Errorf("member %s %s = %d %v, want 404", r.method, r.path, got, body)
		}
	}
	if got := e.userStatus(t, admin, admin.Session.UserID); got != "active" {
		t.Errorf("admin after member requests = %s, want active", got)
	}
}

func TestAdminInvitations(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	ctx := context.Background()
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)

	status, body := e.as(t, admin, "POST", "/api/v1/admin/invitations")
	if status != http.StatusCreated {
		t.Fatalf("create invitation = %d %v, want 201", status, body)
	}
	path, _ := body["path"].(string)
	capability, ok := strings.CutPrefix(path, "/invite#")
	if !ok || len(capability) < 40 {
		t.Fatalf("invitation path = %q, want /invite#<capability>", path)
	}
	if body["expiresAt"] != "2026-11-24T10:00:00Z" {
		t.Errorf("expiresAt = %v, want 24 hours from now", body["expiresAt"])
	}
	inv, err := e.st.InvitationByCapabilityHash(ctx, auth.HashCapability(capability))
	if err != nil || inv.Kind != "member" || inv.GrantedRole != store.RoleMember {
		t.Fatalf("stored invitation by capability hash = %+v, %v", inv, err)
	}
	if _, err := e.st.InvitationByCapabilityHash(ctx, []byte(capability)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("invitation found by its plain capability: %v", err)
	}
	if _, body := e.as(t, admin, "GET", "/api/v1/admin/invitations"); len(body["invitations"].([]any)) != 1 {
		t.Errorf("open invitations = %v, want 1", body)
	}

	// A member sign-in consumes it, after which it is no longer open.
	state := e.start(t, auth.KindMember, capability, "/servers")
	e.approve(t)
	e.signedInAs(t, state, store.RoleMember, "/servers")
	if _, body := e.as(t, admin, "GET", "/api/v1/admin/invitations"); len(body["invitations"].([]any)) != 0 {
		t.Errorf("open invitations after it was used = %v, want none", body)
	}
	if got, _ := e.as(t, admin, "DELETE", "/api/v1/admin/invitations/"+inv.ID); got != http.StatusNotFound {
		t.Errorf("revoke a used invitation = %d, want 404", got)
	}
}

func TestAdminInvitationEnds(t *testing.T) {
	t.Parallel()
	newInvite := func(t *testing.T) (*authEnv, auth.Started, string, string) {
		e := newAuthEnv(t, testOrigin)
		admin := e.signIn(t, "plex-admin", store.RoleAdmin)
		_, body := e.as(t, admin, "POST", "/api/v1/admin/invitations")
		id, _ := body["id"].(string)
		path, _ := body["path"].(string)
		return e, admin, id, strings.TrimPrefix(path, "/invite#")
	}
	startMember := func(e *authEnv, capability string) int {
		return e.call(t, "/api/v1/auth/plex/start", map[string]string{"kind": "member", "capability": capability}, "").status
	}

	t.Run("revoked", func(t *testing.T) {
		t.Parallel()
		e, admin, id, capability := newInvite(t)
		if got, body := e.as(t, admin, "DELETE", "/api/v1/admin/invitations/"+id); got != http.StatusNoContent {
			t.Fatalf("revoke = %d %v, want 204", got, body)
		}
		if got := startMember(e, capability); got != http.StatusNotFound {
			t.Errorf("start with a revoked invitation = %d, want 404", got)
		}
		if got, _ := e.as(t, admin, "DELETE", "/api/v1/admin/invitations/"+id); got != http.StatusNotFound {
			t.Errorf("revoke again = %d, want 404", got)
		}
	})
	t.Run("expired", func(t *testing.T) {
		t.Parallel()
		e, admin, _, capability := newInvite(t)
		e.advance(InvitationTTL)
		if got := startMember(e, capability); got != http.StatusNotFound {
			t.Errorf("start with an expired invitation = %d, want 404", got)
		}
		if _, body := e.as(t, admin, "GET", "/api/v1/admin/invitations"); len(body["invitations"].([]any)) != 0 {
			t.Errorf("open invitations after expiry = %v, want none", body)
		}
	})
}

func TestAdminDisableAndPurge(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	member := e.signIn(t, "plex-member", store.RoleMember)
	other := e.signIn(t, "plex-other", store.RoleMember)
	session := req{method: "GET", path: "/api/v1/auth/session"}

	disable := "/api/v1/admin/users/" + member.Session.UserID + "/disable"
	for range 2 { // disabling a disabled user changes nothing
		if got, body := e.as(t, admin, "POST", disable); got != http.StatusNoContent {
			t.Fatalf("disable member = %d %v, want 204", got, body)
		}
	}
	if got := e.userStatus(t, admin, member.Session.UserID); got != "disabled" {
		t.Errorf("member status = %s, want disabled", got)
	}
	session.token = member.Token
	if got := e.status(t, session); got != http.StatusUnauthorized {
		t.Errorf("disabled member's session = %d, want 401", got)
	}

	if got, body := e.as(t, admin, "DELETE", "/api/v1/admin/users/"+other.Session.UserID); got != http.StatusNoContent {
		t.Fatalf("purge member = %d %v, want 204", got, body)
	}
	if got := e.userStatus(t, admin, other.Session.UserID); got != "absent" {
		t.Errorf("purged member status = %s, want absent", got)
	}
	if _, err := e.st.UserByPlexUUID(context.Background(), "plex-other"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("purged user still stored: %v", err)
	}

	for _, r := range []struct{ method, path string }{
		{"POST", "/api/v1/admin/users/no-such-user/disable"},
		{"DELETE", "/api/v1/admin/users/no-such-user"},
		{"DELETE", "/api/v1/admin/users/" + other.Session.UserID},
	} {
		if got, _ := e.as(t, admin, r.method, r.path); got != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", r.method, r.path, got)
		}
	}
}

func TestAdminLastAdmin(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	first := e.signIn(t, "plex-first", store.RoleAdmin)
	disableSelf := "/api/v1/admin/users/" + first.Session.UserID + "/disable"
	purgeSelf := "/api/v1/admin/users/" + first.Session.UserID

	for _, path := range []string{disableSelf, purgeSelf} {
		method := map[bool]string{true: "POST", false: "DELETE"}[path == disableSelf]
		if got, body := e.as(t, first, method, path); got != http.StatusConflict {
			t.Errorf("only admin %s self = %d %v, want 409", method, got, body)
		}
	}

	// With a second admin, one may go; then the other is the last again.
	second := e.signIn(t, "plex-second", store.RoleAdmin)
	if got, body := e.as(t, first, "POST", "/api/v1/admin/users/"+second.Session.UserID+"/disable"); got != http.StatusNoContent {
		t.Fatalf("disable the other admin = %d %v, want 204", got, body)
	}
	if got, _ := e.as(t, first, "POST", disableSelf); got != http.StatusConflict {
		t.Errorf("disable self beside a disabled admin = %d, want 409", got)
	}
	if got, _ := e.as(t, first, "DELETE", "/api/v1/admin/users/"+second.Session.UserID); got != http.StatusNoContent {
		t.Errorf("purge a disabled admin = %d, want 204", got)
	}
	if got := e.userStatus(t, first, first.Session.UserID); got != "active" {
		t.Errorf("last admin = %s, want active", got)
	}
}

func TestAdminCannotChangeThemselves(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	first := e.signIn(t, "plex-first", store.RoleAdmin)
	second := e.signIn(t, "plex-second", store.RoleAdmin)

	// Another active admin exists, so this is not the last-admin rule: an
	// admin may never disable or remove their own account.
	for _, r := range []struct{ method, path string }{
		{"POST", "/api/v1/admin/users/" + first.Session.UserID + "/disable"},
		{"DELETE", "/api/v1/admin/users/" + first.Session.UserID},
	} {
		got, body := e.as(t, first, r.method, r.path)
		if got != http.StatusConflict {
			t.Errorf("%s self = %d %v, want 409", r.method, got, body)
		}
		if detail, _ := body["detail"].(string); !strings.Contains(detail, "yourself") {
			t.Errorf("%s self detail = %q, want it to say yourself", r.method, detail)
		}
	}
	if got := e.userStatus(t, second, first.Session.UserID); got != "active" {
		t.Errorf("admin after changing themselves = %s, want active", got)
	}
	// The other admin can still disable them.
	if got, body := e.as(t, second, "POST", "/api/v1/admin/users/"+first.Session.UserID+"/disable"); got != http.StatusNoContent {
		t.Errorf("other admin disables first = %d %v, want 204", got, body)
	}
}
