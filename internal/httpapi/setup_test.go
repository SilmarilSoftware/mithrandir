package httpapi

import (
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestSetupStatus(t *testing.T) {
	t.Parallel()
	status := func(t *testing.T, e *authEnv, host string) map[string]any {
		t.Helper()
		c, _ := e.via(t, hostCall{method: http.MethodGet, path: "/api/v1/setup", host: host})
		if c.status != http.StatusOK {
			t.Fatalf("GET setup status at %s = %d %v", host, c.status, c.body)
		}
		return c.body
	}

	t.Run("unclaimed, by address", func(t *testing.T) {
		t.Parallel()
		e, _ := newAddressEnv(t, "")
		for host, want := range map[string]bool{
			"192.168.1.10:8484": true, "tower.local": true, "unraid:8484": true,
			"mithrandir.example.com": false,
		} {
			if got := status(t, e, host); got["claimed"] != false || got["claimableHere"] != want {
				t.Errorf("setup status at %s = %v, want unclaimed, claimable here %v", host, got, want)
			}
		}
	})
	t.Run("a public URL can be set up at its name", func(t *testing.T) {
		t.Parallel()
		e, _ := newAddressEnv(t, testOrigin)
		if got := status(t, e, "mithrandir.example"); got["claimableHere"] != true {
			t.Errorf("setup status at the public URL = %v, want claimable here", got)
		}
	})
	t.Run("claimed", func(t *testing.T) {
		t.Parallel()
		e, _ := newAddressEnv(t, "")
		e.signIn(t, "plex-admin", store.RoleAdmin)
		if got := status(t, e, "192.168.1.10:8484"); got["claimed"] != true || got["claimableHere"] != false {
			t.Errorf("setup status once claimed = %v, want claimed and not claimable", got)
		}
	})
}
