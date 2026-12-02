package httpapi

import (
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestAdminPicksTheSyncSchedule(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)
	const path = "/api/v1/admin/sync-settings"

	if status, body := e.review(t, admin, "GET", path, nil); status != http.StatusOK || body["intervalSeconds"] != float64(6*3600) {
		t.Fatalf("GET on a new instance = %d %v, want every 6 hours", status, body)
	}
	for _, secs := range []int{3600, 0} {
		if status, body := e.review(t, admin, "PUT", path, map[string]any{"intervalSeconds": secs}); status != http.StatusOK || body["intervalSeconds"] != float64(secs) {
			t.Errorf("PUT %d = %d %v", secs, status, body)
		}
	}
	for _, secs := range []int{600, 1, -3600, 31 * 24 * 3600} {
		if status, _ := e.review(t, admin, "PUT", path, map[string]any{"intervalSeconds": secs}); status != http.StatusUnprocessableEntity {
			t.Errorf("PUT %d = %d, want 422", secs, status)
		}
	}
	// Instance-wide: another admin sees the same setting.
	other := e.signIn(t, "plex-b", store.RoleAdmin)
	if status, body := e.review(t, other, "GET", path, nil); status != http.StatusOK || body["intervalSeconds"] != float64(0) {
		t.Errorf("another admin GET = %d %v, want the schedule off", status, body)
	}

	member := e.signIn(t, "plex-m", store.RoleMember)
	for _, m := range []string{"GET", "PUT"} {
		if status, _ := e.review(t, member, m, path, map[string]any{"intervalSeconds": 3600}); status != http.StatusNotFound {
			t.Errorf("member %s = %d, want 404", m, status)
		}
	}
	if _, body := e.review(t, admin, "GET", path, nil); body["intervalSeconds"] != float64(0) {
		t.Errorf("after the member's attempt = %v, want the schedule still off", body)
	}
}
