package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// newAddressEnv serves the API with the instance addresses read from the
// store, as the app wires them, and publicOrigin as the configured public URL.
func newAddressEnv(t *testing.T, publicOrigin string) (*authEnv, *auth.Addresses) {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	var addrs *auth.Addresses
	e := newAuthEnvDeps(t, publicOrigin, fx, func(d *Deps) {
		d.Addresses = auth.NewAddresses(publicOrigin, d.PlexSignIn.Store.InstanceAddresses, nil)
		if err := d.Addresses.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		d.PlexSignIn.Addresses = d.Addresses
		addrs = d.Addresses
	})
	return e, addrs
}

// hostCall is a request as it reaches Mithrandir through a proxy: this Host
// and Origin, these cookies, and the proxy's forwarding headers.
type hostCall struct {
	method, path, host, origin string
	cookies                    []*http.Cookie
	body                       any
}

func (e *authEnv) via(t *testing.T, c hostCall) (signInCall, http.Header) {
	t.Helper()
	var body *bytes.Reader
	if c.body != nil {
		b, _ := json.Marshal(c.body)
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	r, err := http.NewRequest(c.method, e.srv.URL+c.path, body)
	if err != nil {
		t.Fatal(err)
	}
	r.Host = c.host
	if c.body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if c.origin != "" {
		r.Header.Set("Origin", c.origin)
	}
	// Cloudflare Tunnel's headers. The scheme must never come from them.
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	r.Header.Set("X-Forwarded-Proto", "http")
	for _, ck := range c.cookies {
		r.AddCookie(ck)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out := signInCall{status: resp.StatusCode, cookies: map[string]*http.Cookie{}}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	for _, ck := range resp.Cookies() {
		out.cookies[ck.Name] = ck
	}
	return out, resp.Header
}

func (e *authEnv) addressKnown(t *testing.T, host string) any {
	t.Helper()
	c, _ := e.via(t, hostCall{method: http.MethodGet, path: "/api/v1/auth/address", host: host})
	if c.status != http.StatusOK {
		t.Fatalf("GET address status at %s = %d %v", host, c.status, c.body)
	}
	return c.body["addressKnown"]
}

func setupCapability(t *testing.T, e *authEnv) string {
	t.Helper()
	link, err := e.setup.IssueLink(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	path, capability, _ := strings.Cut(link, "#")
	if path != "/setup" {
		t.Fatalf("setup link without a public URL = %q, want the path /setup#…", link)
	}
	return capability
}

// A Cloudflare Tunnel talks plain HTTP to Mithrandir with the public Host,
// the browser's HTTPS Origin and X-Forwarded-For. Claiming setup there
// stores the HTTPS address, whose scheme gives __Host- Secure cookies.
func TestSetupClaimLearnsTheAddress(t *testing.T) {
	t.Parallel()
	e, _ := newAddressEnv(t, "")
	const host, origin = "mithrandir.example.com", "https://mithrandir.example.com"
	if got := e.addressKnown(t, "anything.example"); got != true {
		t.Errorf("before the claim addressKnown = %v, want true", got)
	}

	start, _ := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/start", host: host, origin: origin,
		body: map[string]string{"kind": auth.KindSetup, "capability": setupCapability(t, e)}})
	state := start.cookies[auth.SignInCookieName]
	if start.status != http.StatusCreated || state == nil {
		t.Fatalf("start = %d %v %v, want 201 with the plain sign-in cookie", start.status, start.body, start.cookies)
	}
	e.approve(t)
	poll, _ := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/poll", host: host, origin: origin,
		cookies: []*http.Cookie{state}, body: map[string]string{}})
	session := poll.cookies[auth.HostPrefix+auth.CookieName]
	if poll.status != http.StatusOK || session == nil || !session.Secure || session.Value == "" {
		t.Fatalf("poll = %d %v %v, want 200 with a __Host- Secure session cookie", poll.status, poll.body, poll.cookies)
	}
	if got, err := e.st.InstanceAddresses(context.Background()); err != nil || !reflect.DeepEqual(got, []string{origin}) {
		t.Errorf("addresses after the claim = %v, %v; want [%s]", got, err, origin)
	}

	got, header := e.via(t, hostCall{method: http.MethodGet, path: "/api/v1/auth/session", host: host,
		cookies: []*http.Cookie{{Name: session.Name, Value: session.Value}}})
	if got.status != http.StatusOK || header.Get("Strict-Transport-Security") == "" {
		t.Errorf("session at the address = %d, HSTS %q; want 200 with HSTS", got.status, header.Get("Strict-Transport-Security"))
	}
	if got := e.addressKnown(t, host); got != true {
		t.Errorf("addressKnown at the address = %v, want true", got)
	}

	// Another host loads, but cannot sign in until an admin adds it.
	const other = "192.168.1.5:8080"
	if got := e.addressKnown(t, other); got != false {
		t.Errorf("addressKnown at an unlisted host = %v, want false", got)
	}
	refused, header := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/start", host: other,
		origin: "http://" + other, body: map[string]string{"kind": auth.KindLogin}})
	if refused.status != http.StatusForbidden || header.Get("Strict-Transport-Security") != "" {
		t.Errorf("sign-in from an unlisted host = %d, HSTS %q; want 403 without HSTS", refused.status, header.Get("Strict-Transport-Security"))
	}
}

// A homelab opens Mithrandir at its LAN IP over plain HTTP, with no proxy.
// Browsers drop Secure cookies there, so the whole journey uses plain
// cookies without Secure, and no HSTS.
func TestSetupClaimOverPlainHTTPOnTheLAN(t *testing.T) {
	t.Parallel()
	e, _ := newAddressEnv(t, "")
	const host, origin = "192.168.1.10:8080", "http://192.168.1.10:8080"
	start, _ := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/start", host: host, origin: origin,
		body: map[string]string{"kind": auth.KindSetup, "capability": setupCapability(t, e)}})
	state := start.cookies[auth.SignInCookieName]
	if start.status != http.StatusCreated || state == nil || state.Secure {
		t.Fatalf("start = %d %v %+v, want 201 with a plain sign-in cookie without Secure", start.status, start.body, state)
	}
	e.approve(t)
	poll, header := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/poll", host: host, origin: origin,
		cookies: []*http.Cookie{state}, body: map[string]string{}})
	session := poll.cookies[auth.CookieName]
	if poll.status != http.StatusOK || session == nil || session.Secure || session.Value == "" {
		t.Fatalf("poll = %d %v %v, want 200 with a plain session cookie without Secure", poll.status, poll.body, poll.cookies)
	}
	if cleared := poll.cookies[auth.SignInCookieName]; cleared == nil || cleared.MaxAge >= 0 || cleared.Secure {
		t.Errorf("poll cleared the sign-in cookie with %+v, want an expired cookie without Secure", cleared)
	}
	if header.Get("Strict-Transport-Security") != "" {
		t.Errorf("poll sent HSTS %q over plain HTTP", header.Get("Strict-Transport-Security"))
	}
	if got, err := e.st.InstanceAddresses(context.Background()); err != nil || !reflect.DeepEqual(got, []string{origin}) {
		t.Errorf("addresses after the claim = %v, %v; want [%s]", got, err, origin)
	}

	got, header := e.via(t, hostCall{method: http.MethodGet, path: "/api/v1/auth/session", host: host,
		cookies: []*http.Cookie{{Name: session.Name, Value: session.Value}}})
	if got.status != http.StatusOK || header.Get("Strict-Transport-Security") != "" {
		t.Fatalf("session at the LAN address = %d, HSTS %q; want 200 without HSTS", got.status, header.Get("Strict-Transport-Security"))
	}
	csrf, _ := got.body["csrfToken"].(string)
	r, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/v1/auth/logout", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Host = host
	r.Header.Set("Origin", origin)
	r.Header.Set("X-CSRF-Token", csrf)
	r.AddCookie(&http.Cookie{Name: session.Name, Value: session.Value})
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	var cleared *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == auth.CookieName {
			cleared = c
		}
	}
	if resp.StatusCode != http.StatusNoContent || cleared == nil || cleared.MaxAge >= 0 || cleared.Secure {
		t.Errorf("logout = %d with %+v, want 204 and an expired session cookie without Secure", resp.StatusCode, cleared)
	}
}

// Before the claim, a page whose Origin matches its Host passes the origin
// check, as a DNS-rebinding page would. Without the setup capability it can
// neither claim the instance nor store its address.
func TestNoCapabilityNoAddress(t *testing.T) {
	t.Parallel()
	e, _ := newAddressEnv(t, "")
	_ = setupCapability(t, e)
	const host, origin = "evil.example:8080", "http://evil.example:8080"
	bad, _ := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/start", host: host, origin: origin,
		body: map[string]string{"kind": auth.KindSetup, "capability": "guessed"}})
	if bad.status != http.StatusNotFound {
		t.Errorf("setup start with a wrong capability = %d %v, want 404", bad.status, bad.body)
	}
	start, _ := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/start", host: host, origin: origin,
		body: map[string]string{"kind": auth.KindLogin}})
	if start.status != http.StatusCreated {
		t.Fatalf("login start = %d %v", start.status, start.body)
	}
	e.approve(t)
	poll, _ := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/poll", host: host, origin: origin,
		cookies: []*http.Cookie{start.cookies[auth.SignInCookieName]}, body: map[string]string{}})
	if poll.status != http.StatusForbidden {
		t.Errorf("login with no users = %d %v, want 403", poll.status, poll.body)
	}
	ctx := context.Background()
	if got, err := e.st.InstanceAddresses(ctx); err != nil || len(got) != 0 {
		t.Errorf("addresses = %v, %v; want none", got, err)
	}
	if has, err := e.st.HasUsers(ctx); err != nil || has {
		t.Errorf("HasUsers = %v, %v; want no users", has, err)
	}
}

// A configured public URL is the only address: the stored list is ignored.
func TestPublicURLIgnoresStoredAddresses(t *testing.T) {
	t.Parallel()
	e, addrs := newAddressEnv(t, testOrigin)
	ctx := context.Background()
	if _, err := e.st.RotateSetupInvitation(ctx, auth.HashCapability("cap"), t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	const stored = "https://stored.example"
	if _, err := e.st.ClaimSetupInvitation(ctx, auth.HashCapability("cap"), store.NewUser{PlexUUID: "plex-a"}, stored); err != nil {
		t.Fatal(err)
	}
	if err := addrs.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	c, _ := e.via(t, hostCall{method: http.MethodPost, path: "/api/v1/auth/plex/start", host: "stored.example",
		origin: stored, body: map[string]string{"kind": auth.KindLogin}})
	if c.status != http.StatusForbidden {
		t.Errorf("sign-in from a stored address with a public URL set = %d %v, want 403", c.status, c.body)
	}
	if got := e.addressKnown(t, "stored.example"); got != false {
		t.Errorf("addressKnown at a stored address with a public URL set = %v, want false", got)
	}
	if got := e.addressKnown(t, "mithrandir.example"); got != true {
		t.Errorf("addressKnown at the public URL = %v, want true", got)
	}
}

// adminAt sends an admin request from the browser origin from, with the
// session's cookie and CSRF token.
func (e *authEnv) adminAt(t *testing.T, s auth.Started, from, method, path string, body any) (int, map[string]any) {
	t.Helper()
	rq := req{method: method, path: path, token: s.Token}
	if method != http.MethodGet {
		rq.origin, rq.csrf = from, s.CSRFToken
	}
	if body != nil {
		b, _ := json.Marshal(body)
		rq.body = string(b)
	}
	resp, out := e.do(t, rq)
	return resp.StatusCode, out
}

func origins(body map[string]any) []string {
	out := []string{}
	list, _ := body["addresses"].([]any)
	for _, a := range list {
		m, _ := a.(map[string]any)
		o, _ := m["origin"].(string)
		out = append(out, o)
	}
	return out
}

// An admin adds a second address, which can sign in at once, and removes
// it again; the address in use and the last address stay.
func TestAdminManagesAddresses(t *testing.T) {
	t.Parallel()
	e, _ := newAddressEnv(t, "")
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	here := e.srv.URL // http://127.0.0.1:port, where every request below arrives
	const path = "/api/v1/admin/addresses"

	// The first address, added before there is any, as setup would store it.
	if status, body := e.adminAt(t, admin, here, "POST", path, map[string]string{"origin": here + "/"}); status != http.StatusOK || !reflect.DeepEqual(origins(body), []string{here}) {
		t.Fatalf("POST first address = %d %v, want [%s]", status, body, here)
	}

	// A second name for the same server cannot sign in until it is added.
	const second = "http://localhost"
	secondHost := strings.TrimPrefix(here, "http://127.0.0.1")
	other := second + secondHost
	if got := e.addressKnownAt(t, other); got != false {
		t.Errorf("addressKnown for %s before it is added = %v, want false", other, got)
	}
	status, body := e.adminAt(t, admin, here, "POST", path, map[string]string{"origin": "HTTP://LOCALHOST" + secondHost})
	if status != http.StatusOK || !reflect.DeepEqual(origins(body), []string{here, other}) || body["lockedByEnvironment"] != false {
		t.Fatalf("POST second address = %d %v, want [%s %s] unlocked", status, body, here, other)
	}
	if got := e.addressKnownAt(t, other); got != true {
		t.Errorf("addressKnown for %s after it is added = %v, want true", other, got)
	}
	if status, body := e.adminAt(t, admin, other, "GET", path, nil); status != http.StatusOK || !reflect.DeepEqual(origins(body), []string{here, other}) {
		t.Errorf("GET addresses = %d %v", status, body)
	}

	for _, bad := range []string{"mithrandir.example", "http://mithrandir.example", "https://m.example/path", "https://user@m.example"} {
		if status, body := e.adminAt(t, admin, here, "POST", path, map[string]string{"origin": bad}); status != http.StatusUnprocessableEntity {
			t.Errorf("POST %q = %d %v, want 422", bad, status, body)
		}
	}

	// The address the request came from stays.
	if status, body := e.adminAt(t, admin, here, "DELETE", path+"?origin="+url.QueryEscape(here), nil); status != http.StatusConflict {
		t.Errorf("DELETE the address in use = %d %v, want 409", status, body)
	}
	if status, body := e.adminAt(t, admin, here, "DELETE", path+"?origin="+url.QueryEscape("https://unknown.example"), nil); status != http.StatusNotFound {
		t.Errorf("DELETE an unlisted address = %d %v, want 404", status, body)
	}
	status, body = e.adminAt(t, admin, here, "DELETE", path+"?origin="+url.QueryEscape(other), nil)
	if status != http.StatusOK || !reflect.DeepEqual(origins(body), []string{here}) {
		t.Fatalf("DELETE second address = %d %v, want [%s]", status, body, here)
	}
	if got := e.addressKnownAt(t, other); got != false {
		t.Errorf("addressKnown for %s after it is removed = %v, want false", other, got)
	}
	// The last address stays too. Over HTTP it is always the one in use,
	// since the origin check admits no other, so the store refuses it too.
	if status, body := e.adminAt(t, admin, here, "DELETE", path+"?origin="+url.QueryEscape(here), nil); status != http.StatusConflict {
		t.Errorf("DELETE the last address = %d %v, want 409", status, body)
	}
	a, err := e.st.Tenant(context.Background(), admin.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := a.Admin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := scope.RemoveInstanceAddress(context.Background(), here); !errors.Is(err, store.ErrLastAddress) {
		t.Errorf("remove the last address = %v, want ErrLastAddress", err)
	}

	member := e.signIn(t, "plex-member", store.RoleMember)
	for _, m := range []string{"GET", "POST", "DELETE"} {
		if status, body := e.adminAt(t, member, here, m, path+"?origin="+url.QueryEscape(here), map[string]string{"origin": "https://m.example"}); status != http.StatusNotFound {
			t.Errorf("member %s addresses = %d %v, want 404", m, status, body)
		}
	}
}

// With MITHRANDIR_SERVER_PUBLIC_URL set, it is the only address and the
// list cannot change.
func TestAddressesLockedByPublicURL(t *testing.T) {
	t.Parallel()
	e, _ := newAddressEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	const path = "/api/v1/admin/addresses"
	status, body := e.adminAt(t, admin, testOrigin, "GET", path, nil)
	if status != http.StatusOK || !reflect.DeepEqual(origins(body), []string{testOrigin}) || body["lockedByEnvironment"] != true {
		t.Fatalf("GET addresses = %d %v, want the public URL, locked", status, body)
	}
	if status, body := e.adminAt(t, admin, testOrigin, "POST", path, map[string]string{"origin": "https://other.example"}); status != http.StatusConflict {
		t.Errorf("POST with a public URL set = %d %v, want 409", status, body)
	}
	if status, body := e.adminAt(t, admin, testOrigin, "DELETE", path+"?origin="+url.QueryEscape("https://other.example"), nil); status != http.StatusConflict {
		t.Errorf("DELETE with a public URL set = %d %v, want 409", status, body)
	}
}

// Behind a proxy that rewrites Host, the page's own origin still tells
// whether sign-in works there.
func TestAddressKnownByPageOrigin(t *testing.T) {
	t.Parallel()
	e, addrs := newAddressEnv(t, "")
	ctx := context.Background()
	if _, err := e.st.RotateSetupInvitation(ctx, auth.HashCapability("cap"), t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	const origin = "https://mithrandir.example.com"
	if _, err := e.st.ClaimSetupInvitation(ctx, auth.HashCapability("cap"), store.NewUser{PlexUUID: "plex-a"}, origin); err != nil {
		t.Fatal(err)
	}
	if err := addrs.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		host, origin string
		want         bool
	}{
		{"mithrandir:8080", "", false},
		{"mithrandir:8080", origin, true},
		{"mithrandir:8080", "HTTPS://Mithrandir.Example.com:443", true},
		{"mithrandir.example.com", "https://evil.example", false},
	} {
		p := "/api/v1/auth/address"
		if c.origin != "" {
			p += "?origin=" + url.QueryEscape(c.origin)
		}
		got, _ := e.via(t, hostCall{method: http.MethodGet, path: p, host: c.host})
		if got.status != http.StatusOK || got.body["addressKnown"] != c.want {
			t.Errorf("address status at host %s for origin %q = %d %v, want %v", c.host, c.origin, got.status, got.body, c.want)
		}
	}
}

func (e *authEnv) addressKnownAt(t *testing.T, origin string) any {
	t.Helper()
	resp, body := e.do(t, req{method: "GET", path: "/api/v1/auth/address?origin=" + url.QueryEscape(origin)})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET address status for %s = %d %v", origin, resp.StatusCode, body)
	}
	return body["addressKnown"]
}
