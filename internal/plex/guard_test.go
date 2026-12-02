package plex

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

type fakeResolver map[string][]string

func (r fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	ips, ok := r[host]
	if !ok {
		return nil, errors.New("no such host")
	}
	var out []netip.Addr
	for _, s := range ips {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

var errDialed = errors.New("dialed")

func TestGuard(t *testing.T) {
	resolver := fakeResolver{
		"plex.example.com":                         {"203.0.113.10"},
		"lan.example.com":                          {"192.168.1.20"},
		"mixed.example.com":                        {"203.0.113.10", "10.0.0.5"},
		"rebind.example.com":                       {"127.0.0.1"},
		"192-168-1-20.abc123.plex.direct":          {"192.168.1.20"},
		"127-0-0-1.abc123.PLEX.DIRECT.":            {"127.0.0.1"},
		"192-168-1-20.abc123.plex.direct.evil.com": {"192.168.1.20"},
		"10-0-0-5.abc123.plex.direct":              {"10.0.0.5"},
		"fd00-1.abc123.plex.direct":                {"fd00::1"},
		"169-254-169-254.abc123.plex.direct":       {"169.254.169.254"},
		"169-254-1-2.abc123.plex.direct":           {"169.254.1.2"},
		"fe80-1.abc123.plex.direct":                {"fe80::1"},
		"mixed.abc123.plex.direct":                 {"192.168.1.20", "169.254.169.254"},
		"aws6.abc123.plex.direct":                  {"fd00:ec2::254"},
		"alibaba.abc123.plex.direct":               {"100.100.100.200"},
		"metadata.example.com":                     {"100.100.100.200"},
		"cgnat.example.com":                        {"100.64.0.1"},
		"nat64.example.com":                        {"64:ff9b::a00:5"},
		"cgnat.abc123.plex.direct":                 {"100.64.0.1"},
	}
	tests := []struct {
		name          string
		addr          string
		allowLoopback bool
		wantDial      string // empty means blocked for http and https
		httpsOnly     bool   // wantDial holds for https; plain http is blocked
	}{
		{"public name", "plex.example.com:32400", false, "203.0.113.10:32400", false},
		{"public IP", "[2001:db8::1]:443", false, "[2001:db8::1]:443", false},
		{"private name", "lan.example.com:32400", false, "", false},
		{"any private answer blocks", "mixed.example.com:32400", false, "", false},
		{"loopback name", "rebind.example.com:32400", false, "", false},
		{"loopback IP", "127.0.0.1:32400", false, "", false},
		{"IPv6 loopback", "[::1]:32400", false, "", false},
		{"IPv4-mapped loopback", "[::ffff:127.0.0.1]:32400", false, "", false},
		{"private IP", "10.1.2.3:32400", false, "", false},
		{"CGNAT", "100.64.0.1:32400", false, "", false},
		{"CGNAT by name", "cgnat.example.com:32400", false, "", false},
		{"this network", "0.1.2.3:32400", false, "", false},
		{"IETF protocol assignments", "192.0.0.8:32400", false, "", false},
		{"benchmarking", "198.18.0.1:32400", false, "", false},
		{"benchmarking upper half", "198.19.255.1:32400", false, "", false},
		{"NAT64", "[64:ff9b::a00:5]:32400", false, "", false},
		{"NAT64 by name", "nat64.example.com:32400", false, "", false},
		{"6to4", "[2002:a00:5::1]:32400", false, "", false},
		{"plex.direct CGNAT", "cgnat.abc123.plex.direct:32400", false, "100.64.0.1:32400", true},
		{"link-local metadata IP", "169.254.169.254:80", false, "", false},
		{"unspecified", "0.0.0.0:32400", false, "", false},
		{"IPv6 unique local", "[fd00::1]:32400", false, "", false},
		{"plex.direct LAN", "192-168-1-20.abc123.plex.direct:32400", false, "192.168.1.20:32400", true},
		{"plex.direct any case, trailing dot", "127-0-0-1.abc123.PLEX.DIRECT.:32400", false, "127.0.0.1:32400", true},
		{"plex.direct suffix trick", "192-168-1-20.abc123.plex.direct.evil.com:32400", false, "", false},
		{"plex.direct private IPv4", "10-0-0-5.abc123.plex.direct:32400", false, "10.0.0.5:32400", true},
		{"plex.direct IPv6 unique local", "fd00-1.abc123.plex.direct:32400", false, "[fd00::1]:32400", true},
		{"plex.direct metadata IP", "169-254-169-254.abc123.plex.direct:80", false, "", false},
		{"plex.direct IPv4 link-local", "169-254-1-2.abc123.plex.direct:32400", false, "", false},
		{"plex.direct IPv6 link-local", "fe80-1.abc123.plex.direct:32400", false, "", false},
		{"plex.direct any link-local answer blocks", "mixed.abc123.plex.direct:32400", false, "", false},
		{"plex.direct AWS IPv6 metadata", "aws6.abc123.plex.direct:80", false, "", false},
		{"plex.direct Alibaba metadata", "alibaba.abc123.plex.direct:80", false, "", false},
		{"Alibaba metadata by name", "metadata.example.com:80", false, "", false},
		{"Alibaba metadata IP", "100.100.100.200:80", false, "", false},
		{"AWS IPv6 metadata IP", "[fd00:ec2::254]:80", false, "", false},
		{"IPv6 link-local IP", "[fe80::1]:32400", false, "", false},
		{"IPv4-mapped metadata IP", "[::ffff:169.254.169.254]:80", false, "", false},
		{"test loopback allowance", "127.0.0.1:32400", true, "127.0.0.1:32400", false},
		{"allowance is loopback only", "10.1.2.3:32400", true, "", false},
		{"test loopback allowance for plex.direct over http", "127-0-0-1.abc123.PLEX.DIRECT.:32400", true, "127.0.0.1:32400", false},
		{"allowance does not open plex.direct private over http", "10-0-0-5.abc123.plex.direct:32400", true, "10.0.0.5:32400", true},
	}
	for _, tt := range tests {
		for _, scheme := range []string{"http", "https"} {
			t.Run(tt.name+"/"+scheme, func(t *testing.T) {
				var dialed string
				g := &Guard{AllowLoopback: tt.allowLoopback, Resolver: resolver,
					Dial: func(_ context.Context, _, addr string) (net.Conn, error) {
						dialed = addr
						return nil, errDialed
					}}
				dial, want := g.DialContext, tt.wantDial
				if scheme == "https" {
					dial = g.DialTLSContext
				} else if tt.httpsOnly {
					want = ""
				}
				_, err := dial(context.Background(), "tcp", tt.addr)
				if want == "" {
					if !errors.Is(err, ErrBlockedAddress) || dialed != "" {
						t.Errorf("err = %v, dialed %q; want ErrBlockedAddress and no dial", err, dialed)
					}
					return
				}
				if !errors.Is(err, errDialed) || dialed != want {
					t.Errorf("err = %v, dialed %q; want a dial to %s", err, dialed, want)
				}
			})
		}
	}
}

func TestGuardResolveFailure(t *testing.T) {
	g := &Guard{Resolver: fakeResolver{}}
	if _, err := g.DialContext(context.Background(), "tcp", "nowhere.example.com:32400"); err == nil {
		t.Error("dial succeeded for an unresolvable host")
	}
	if _, err := g.DialContext(context.Background(), "tcp", "no-port"); err == nil {
		t.Error("dial succeeded without a port")
	}
}

// TestGuardedClientRefusesRedirects checks that a Plex server cannot send the
// client, with its token, to another host: the redirect target is a
// plex.direct name the guard would otherwise dial.
func TestGuardedClientRefusesRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		targetHits.Add(1)
	}))
	defer target.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(target.URL, "http://"))
	location := "http://127-0-0-1.abc123.plex.direct:" + port + "/admin"

	for _, code := range []int{301, 302, 303, 307, 308} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, location, code)
			}))
			defer srv.Close()
			hc := NewGuardedHTTPClient(&Guard{AllowLoopback: true,
				Resolver: fakeResolver{"127-0-0-1.abc123.plex.direct": {"127.0.0.1"}}})
			req, _ := http.NewRequest(http.MethodPost, srv.URL+"/library/sections", nil)
			req.Header.Set("X-Plex-Token", "secret")
			resp, err := hc.Do(req)
			if err == nil {
				_ = resp.Body.Close()
			}
			if !errors.Is(err, ErrRedirect) {
				t.Errorf("err = %v; want ErrRedirect", err)
			}
			if n := targetHits.Load(); n != 0 {
				t.Errorf("redirect target got %d requests", n)
			}
		})
	}
}

// TestGuardedClientTLS checks the https path end to end: the handshake runs
// on the guarded connection and verifies the certificate.
func TestGuardedClientTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())

	get := func(g *Guard) error {
		resp, err := NewGuardedHTTPClient(g).Get(srv.URL)
		if err != nil {
			return err
		}
		return resp.Body.Close()
	}
	if err := get(&Guard{AllowLoopback: true, TLSConfig: &tls.Config{RootCAs: pool}}); err != nil {
		t.Errorf("trusted certificate: %v", err)
	}
	var unknown x509.UnknownAuthorityError
	if err := get(&Guard{AllowLoopback: true}); !errors.As(err, &unknown) {
		t.Errorf("untrusted certificate: err = %v; want UnknownAuthorityError", err)
	}
}
