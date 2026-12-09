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

func TestAdminPicksHowManyCollectionsARunChecks(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)
	const path = "/api/v1/admin/categorize-settings"

	if status, body := e.review(t, admin, "GET", path, nil); status != http.StatusOK || body["batchSize"] != float64(25) {
		t.Fatalf("GET on a new instance = %d %v, want batchSize 25", status, body)
	}
	if status, body := e.review(t, admin, "PUT", path, map[string]any{"batchSize": 10}); status != http.StatusOK ||
		body["batchSize"] != float64(10) || body["afterSync"] != false {
		t.Errorf("PUT batchSize 10 = %d %v, want 10 and afterSync still off", status, body)
	}
	// Changing one setting keeps the other.
	if status, body := e.review(t, admin, "PUT", path, map[string]any{"afterSync": true}); status != http.StatusOK ||
		body["batchSize"] != float64(10) || body["afterSync"] != true {
		t.Errorf("PUT afterSync true = %d %v, want afterSync on and batchSize still 10", status, body)
	}
	for _, bad := range []int{0, 101} {
		if status, _ := e.review(t, admin, "PUT", path, map[string]any{"batchSize": bad}); status != http.StatusUnprocessableEntity {
			t.Errorf("PUT batchSize %d = %d, want 422", bad, status)
		}
	}
	if _, body := e.review(t, admin, "GET", path, nil); body["batchSize"] != float64(10) {
		t.Errorf("after refused changes = %v, want batchSize 10", body)
	}

	member := e.signIn(t, "plex-m", store.RoleMember)
	if status, _ := e.review(t, member, "PUT", path, map[string]any{"batchSize": 50}); status != http.StatusNotFound {
		t.Errorf("member PUT = %d, want 404", status)
	}
	if _, body := e.review(t, admin, "GET", path, nil); body["batchSize"] != float64(10) {
		t.Errorf("after the member's attempt = %v, want batchSize 10", body)
	}
}
