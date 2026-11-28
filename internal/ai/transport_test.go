package ai

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type fixedResolver []netip.Addr

func (r fixedResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return r, nil
}

func TestGuardedDialer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, addr string
		resolves   []string
		wantDial   string
	}{
		{name: "metadata literal", addr: "169.254.169.254:80"},
		{name: "link-local IPv6", addr: "[fe80::1]:80"},
		{name: "AWS IPv6 metadata", addr: "[fd00:ec2::254]:80"},
		{name: "a name resolving to metadata", addr: "models.example:443", resolves: []string{"192.168.1.20", "169.254.169.254"}},
		{name: "a LAN Ollama", addr: "ollama.lan:11434", resolves: []string{"192.168.1.20"}, wantDial: "192.168.1.20:11434"},
		{name: "loopback", addr: "127.0.0.1:8080", wantDial: "127.0.0.1:8080"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var r fixedResolver
			for _, a := range tc.resolves {
				r = append(r, netip.MustParseAddr(a))
			}
			var dialed string
			g := guardedDialer{resolver: r, dial: func(_ context.Context, _, addr string) (net.Conn, error) {
				dialed = addr
				return nil, errors.New("dialed")
			}}
			_, err := g.DialContext(context.Background(), "tcp", tc.addr)
			if tc.wantDial == "" {
				if !errors.Is(err, ErrBlockedAddress) || dialed != "" {
					t.Errorf("dial = %v, dialed %q, want ErrBlockedAddress before any dial", err, dialed)
				}
				return
			}
			if dialed != tc.wantDial {
				t.Errorf("dialed %q (%v), want %q", dialed, err, tc.wantDial)
			}
		})
	}
}

func TestGuardedClientRedirects(t *testing.T) {
	t.Parallel()
	var otherHit bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { otherHit = true }))
	t.Cleanup(other.Close)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, other.URL+"/models", http.StatusFound)
		case "/moved":
			http.Redirect(w, r, "/models", http.StatusMovedPermanently)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(host.Close)
	hc := newGuardedClient(nil, nil)

	resp, err := hc.Get(host.URL + "/away")
	if err == nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrRedirect) || otherHit {
		t.Errorf("redirect to another host = %v, other host hit %v; want ErrRedirect and no request", err, otherHit)
	}
	resp, err = hc.Get(host.URL + "/moved")
	if err != nil {
		t.Fatalf("redirect on the same host = %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("redirect on the same host = %d, want it followed", resp.StatusCode)
	}
}

func TestModelCallsRefuseMetadataAddresses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := &Settings{}
	for _, p := range []store.AIProvider{
		{ID: "oai", Type: TypeOpenAICompatible, BaseURL: "http://169.254.169.254/v1"},
		{ID: "ollama", Type: TypeOllama, BaseURL: "http://[fd00:ec2::254]:11434"},
	} {
		host, err := s.Connect(ctx, p)
		if err != nil {
			t.Fatalf("%s: Connect = %v", p.ID, err)
		}
		if _, err := host.Model("m", Capabilities{}).Chat(ctx, Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s chat = %v, want ErrBlockedAddress", p.ID, err)
		}
		if _, err := host.Embedder("e").Embed(ctx, []string{"hi"}); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s embed = %v, want ErrBlockedAddress", p.ID, err)
		}
	}
}
