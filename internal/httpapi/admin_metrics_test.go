package httpapi

import (
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

const metricsSettingsPath = "/api/v1/admin/metrics-settings"

// newMetricsEnv is an API test server that records metrics, as the app
// always does, with the stored settings deciding whether /metrics serves.
func newMetricsEnv(t *testing.T) *authEnv {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	return newAuthEnvDeps(t, testOrigin, fx, func(d *Deps) {
		d.Metrics = metrics.New("dev", metrics.Gauges{}, nil)
	})
}

// scrape GETs /metrics from loopback with authorization, if set.
func (e *authEnv) scrape(t *testing.T, authorization string) int {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, e.srv.URL+MetricsPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	resp, err := e.srv.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestAdminTurnsMetricsOnAndOffWithNoRestart(t *testing.T) {
	t.Parallel()
	e := newMetricsEnv(t)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)

	if status, body := e.review(t, admin, "GET", metricsSettingsPath, nil); status != http.StatusOK ||
		body["enabled"] != false || body["hasToken"] != false {
		t.Fatalf("GET on a new instance = %d %v, want off with no token", status, body)
	}
	if got := e.scrape(t, ""); got != http.StatusNotFound {
		t.Errorf("GET /metrics before turning it on = %d, want 404", got)
	}

	if status, body := e.review(t, admin, "PUT", metricsSettingsPath, map[string]any{"enabled": true}); status != http.StatusOK || body["enabled"] != true {
		t.Fatalf("PUT on = %d %v", status, body)
	}
	if got := e.scrape(t, ""); got != http.StatusOK {
		t.Errorf("GET /metrics from loopback after turning it on = %d, want 200", got)
	}
	// Instance-wide: another admin sees it on.
	other := e.signIn(t, "plex-b", store.RoleAdmin)
	if _, body := e.review(t, other, "GET", metricsSettingsPath, nil); body["enabled"] != true {
		t.Errorf("another admin GET = %v, want on", body)
	}

	if status, body := e.review(t, admin, "PUT", metricsSettingsPath, map[string]any{"enabled": false}); status != http.StatusOK || body["enabled"] != false {
		t.Fatalf("PUT off = %d %v", status, body)
	}
	if got := e.scrape(t, ""); got != http.StatusNotFound {
		t.Errorf("GET /metrics after turning it off = %d, want 404", got)
	}
}

func TestMetricsTokenIsShownOnceAndReplacingItRetiresTheOld(t *testing.T) {
	t.Parallel()
	e := newMetricsEnv(t)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)
	e.review(t, admin, "PUT", metricsSettingsPath, map[string]any{"enabled": true})

	status, body := e.review(t, admin, "POST", metricsSettingsPath+"/token", nil)
	first, _ := body["token"].(string)
	if status != http.StatusOK || len(first) < 40 || body["hasToken"] != true || body["enabled"] != true {
		t.Fatalf("POST token = %d %v, want a new token", status, body)
	}
	if _, body := e.review(t, admin, "GET", metricsSettingsPath, nil); body["hasToken"] != true || body["token"] != nil {
		t.Errorf("GET after making a token = %v, want hasToken and no token", body)
	}
	// The token is now required, even from loopback.
	for _, auth := range []string{"", "Bearer wrong", "Basic " + first} {
		if got := e.scrape(t, auth); got != http.StatusUnauthorized {
			t.Errorf("GET /metrics with %q = %d, want 401", auth, got)
		}
	}
	if got := e.scrape(t, "Bearer "+first); got != http.StatusOK {
		t.Errorf("GET /metrics with the token = %d, want 200", got)
	}

	_, body = e.review(t, admin, "POST", metricsSettingsPath+"/token", nil)
	second, _ := body["token"].(string)
	if second == "" || second == first {
		t.Fatalf("replacing the token gave %q, want a different one", second)
	}
	if got := e.scrape(t, "Bearer "+first); got != http.StatusUnauthorized {
		t.Errorf("GET /metrics with the old token after replacing it = %d, want 401", got)
	}
	if got := e.scrape(t, "Bearer "+second); got != http.StatusOK {
		t.Errorf("GET /metrics with the new token = %d, want 200", got)
	}

	if status, body := e.review(t, admin, "DELETE", metricsSettingsPath+"/token", nil); status != http.StatusOK || body["hasToken"] != false {
		t.Fatalf("DELETE token = %d %v", status, body)
	}
	// Back to loopback and the trusted proxies only.
	if got := e.scrape(t, ""); got != http.StatusOK {
		t.Errorf("GET /metrics from loopback after removing the token = %d, want 200", got)
	}
	if got := e.scrape(t, "Bearer "+second); got != http.StatusOK {
		t.Errorf("GET /metrics from loopback with a removed token = %d, want 200", got)
	}
}

func TestMetricsSettingsAreAdminOnly(t *testing.T) {
	t.Parallel()
	e := newMetricsEnv(t)
	member := e.signIn(t, "plex-m", store.RoleMember)
	for _, c := range []struct{ method, path string }{
		{"GET", metricsSettingsPath},
		{"PUT", metricsSettingsPath},
		{"POST", metricsSettingsPath + "/token"},
		{"DELETE", metricsSettingsPath + "/token"},
	} {
		if status, _ := e.review(t, member, c.method, c.path, map[string]any{"enabled": true}); status != http.StatusNotFound {
			t.Errorf("member %s %s = %d, want 404", c.method, c.path, status)
		}
	}
	if got := e.scrape(t, ""); got != http.StatusNotFound {
		t.Errorf("GET /metrics after the member's attempts = %d, want 404 (still off)", got)
	}
}
