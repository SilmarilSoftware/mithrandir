package httpapi

import (
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestAdminTurnsCategorizingAfterSyncOnAndOff(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)
	const path = "/api/v1/admin/categorize-settings"

	if status, body := e.review(t, admin, "GET", path, nil); status != http.StatusOK || body["afterSync"] != false {
		t.Fatalf("GET on a new instance = %d %v, want afterSync off", status, body)
	}
	if status, body := e.review(t, admin, "PUT", path, map[string]any{"afterSync": true}); status != http.StatusOK || body["afterSync"] != true {
		t.Errorf("PUT afterSync true = %d %v", status, body)
	}
	// Instance-wide: another admin sees the same setting.
	other := e.signIn(t, "plex-b", store.RoleAdmin)
	if status, body := e.review(t, other, "GET", path, nil); status != http.StatusOK || body["afterSync"] != true {
		t.Errorf("another admin GET = %d %v, want afterSync on", status, body)
	}

	member := e.signIn(t, "plex-m", store.RoleMember)
	for _, m := range []string{"GET", "PUT"} {
		if status, _ := e.review(t, member, m, path, map[string]any{"afterSync": false}); status != http.StatusNotFound {
			t.Errorf("member %s = %d, want 404", m, status)
		}
	}
	if _, body := e.review(t, admin, "GET", path, nil); body["afterSync"] != true {
		t.Errorf("after the member's attempt = %v, want afterSync still on", body)
	}
}
