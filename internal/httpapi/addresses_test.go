package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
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
