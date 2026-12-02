package httpapi

import (
	"net/http"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

const trustedProxiesPath = "/api/v1/admin/trusted-proxies"

// newProxyEnv is an API test server with the public route limits on, so a
// budget shows which client address a request was counted as. fromEnv
// trusts those proxies as MITHRANDIR_SERVER_TRUSTED_PROXIES would.
func newProxyEnv(t *testing.T, fromEnv ...netip.Prefix) *authEnv {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	return newAuthEnvDeps(t, testOrigin, fx, func(d *Deps) {
		d.Limits = &Limits{}
		d.TrustedProxies = fromEnv
		d.TrustedProxiesFromEnvironment = len(fromEnv) > 0
	})
}

// getProxies is GET trusted-proxies as admin, through a peer that sent
// forwardedFor when it is set.
func (e *authEnv) getProxies(t *testing.T, admin auth.Started, forwardedFor string) map[string]any {
	t.Helper()
	resp, body := e.do(t, req{method: http.MethodGet, path: trustedProxiesPath, token: admin.Token, forwardedFor: forwardedFor})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d %v", trustedProxiesPath, resp.StatusCode, body)
	}
	return body
}

func proxiesOf(body map[string]any) []string {
	list, _ := body["proxies"].([]any)
	out := []string{}
	for _, p := range list {
		s, _ := p.(string)
		out = append(out, s)
	}
	return out
}

func TestSavingATrustedProxyChangesTheNextClientAddress(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)

	if body := e.getProxies(t, admin, ""); len(proxiesOf(body)) != 0 || body["lockedByEnvironment"] != false {
		t.Fatalf("GET on a new instance = %v, want no proxies, not locked", body)
	}

	// The test server's peer is loopback. Untrusted, every forwarded client
	// counts as the peer, so they share one budget.
	for range signInStartRate.burst {
		if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, "203.0.113.1"); resp.StatusCode != http.StatusCreated {
			t.Fatalf("start = %d, want 201", resp.StatusCode)
		}
	}
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, "203.0.113.2"); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("another forwarded client through an untrusted peer = %d, want 429", resp.StatusCode)
	}

	status, body := e.review(t, admin, http.MethodPut, trustedProxiesPath,
		map[string]any{"proxies": []string{"127.0.0.1", "10.1.2.3/8", "::ffff:127.0.0.1"}})
	if status != http.StatusOK {
		t.Fatalf("PUT = %d %v", status, body)
	}
	// Entries are stored in one form each: a bare address, or the masked CIDR.
	if want := []string{"127.0.0.1", "10.0.0.0/8"}; !reflect.DeepEqual(proxiesOf(body), want) {
		t.Errorf("PUT proxies = %v, want %v", proxiesOf(body), want)
	}
	if got, err := e.st.TrustedProxies(t.Context()); err != nil || !reflect.DeepEqual(got, []string{"127.0.0.1", "10.0.0.0/8"}) {
		t.Errorf("stored proxies = %v, %v", got, err)
	}

	// With no restart, the next request is counted as the forwarded client.
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, "203.0.113.2"); resp.StatusCode != http.StatusCreated {
		t.Errorf("forwarded client through the newly trusted peer = %d, want 201", resp.StatusCode)
	}

	// Clearing the list stops trusting it at once.
	if status, body := e.review(t, admin, http.MethodPut, trustedProxiesPath, map[string]any{"proxies": []string{}}); status != http.StatusOK || len(proxiesOf(body)) != 0 {
		t.Fatalf("PUT empty = %d %v", status, body)
	}
	if resp := e.post(t, "/api/v1/auth/plex/start", startLogin, "203.0.113.3"); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("forwarded client once the peer is untrusted again = %d, want 429", resp.StatusCode)
	}
}

func TestInvalidTrustedProxiesAreRefusedNamingTheEntry(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)
	if status, _ := e.review(t, admin, http.MethodPut, trustedProxiesPath, map[string]any{"proxies": []string{"10.0.0.1"}}); status != http.StatusOK {
		t.Fatalf("PUT valid = %d", status)
	}
	for _, bad := range []string{"proxy.local", "10.0.0.0/33", "", "10.0.0.1:8080"} {
		status, body := e.review(t, admin, http.MethodPut, trustedProxiesPath, map[string]any{"proxies": []string{"192.168.0.0/16", bad}})
		detail, _ := body["detail"].(string)
		if status != http.StatusUnprocessableEntity || !strings.Contains(detail, `"`+bad+`"`) {
			t.Errorf("PUT %q = %d %q, want 422 naming it", bad, status, detail)
		}
	}
	if got := proxiesOf(e.getProxies(t, admin, "")); !reflect.DeepEqual(got, []string{"10.0.0.1"}) {
		t.Errorf("proxies after refused saves = %v, want the earlier list kept", got)
	}
}

func TestTrustedProxiesFromTheEnvironmentAreReadOnly(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t, netip.MustParsePrefix("172.16.0.0/12"))
	admin := e.signIn(t, "plex-a", store.RoleAdmin)
	body := e.getProxies(t, admin, "203.0.113.1")
	if !reflect.DeepEqual(proxiesOf(body), []string{"172.16.0.0/12"}) || body["lockedByEnvironment"] != true {
		t.Errorf("GET = %v, want the variable's list, locked", body)
	}
	if _, ok := body["suggestion"]; ok {
		t.Errorf("GET suggests %v while the variable sets the list", body["suggestion"])
	}
	if status, _ := e.review(t, admin, http.MethodPut, trustedProxiesPath, map[string]any{"proxies": []string{"10.0.0.1"}}); status != http.StatusConflict {
		t.Errorf("PUT while the variable is set = %d, want 409", status)
	}
}

func TestTrustedProxiesSuggestAnUntrustedForwardingPeer(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)

	if body := e.getProxies(t, admin, ""); body["suggestion"] != nil {
		t.Errorf("GET without X-Forwarded-For suggests %v, want nothing", body["suggestion"])
	}
	if body := e.getProxies(t, admin, "203.0.113.1"); body["suggestion"] != "127.0.0.1" {
		t.Errorf("GET through an untrusted peer that forwarded = %v, want it suggested", body["suggestion"])
	}
	if status, _ := e.review(t, admin, http.MethodPut, trustedProxiesPath, map[string]any{"proxies": []string{"127.0.0.0/8"}}); status != http.StatusOK {
		t.Fatalf("PUT = %d", status)
	}
	if body := e.getProxies(t, admin, "203.0.113.1"); body["suggestion"] != nil {
		t.Errorf("GET through a trusted peer suggests %v, want nothing", body["suggestion"])
	}
}

func TestTrustedProxiesAreForAdminsOnly(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	member := e.signIn(t, "plex-m", store.RoleMember)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		if status, _ := e.review(t, member, method, trustedProxiesPath, map[string]any{"proxies": []string{}}); status != http.StatusNotFound {
			t.Errorf("%s as a member = %d, want 404", method, status)
		}
	}
}
