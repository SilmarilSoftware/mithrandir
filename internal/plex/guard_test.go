package plex

import (
	"context"
	"errors"
	"net"
	"net/netip"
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
	}
	tests := []struct {
		name          string
		addr          string
		allowLoopback bool
		wantDial      string // empty means blocked
	}{
		{"public name", "plex.example.com:32400", false, "203.0.113.10:32400"},
		{"public IP", "[2001:db8::1]:443", false, "[2001:db8::1]:443"},
		{"private name", "lan.example.com:32400", false, ""},
		{"any private answer blocks", "mixed.example.com:32400", false, ""},
		{"loopback name", "rebind.example.com:32400", false, ""},
		{"loopback IP", "127.0.0.1:32400", false, ""},
		{"IPv6 loopback", "[::1]:32400", false, ""},
		{"IPv4-mapped loopback", "[::ffff:127.0.0.1]:32400", false, ""},
		{"private IP", "10.1.2.3:32400", false, ""},
		{"CGNAT is not private", "100.64.0.1:32400", false, "100.64.0.1:32400"},
		{"link-local metadata IP", "169.254.169.254:80", false, ""},
		{"unspecified", "0.0.0.0:32400", false, ""},
		{"IPv6 unique local", "[fd00::1]:32400", false, ""},
		{"plex.direct LAN", "192-168-1-20.abc123.plex.direct:32400", false, "192.168.1.20:32400"},
		{"plex.direct any case, trailing dot", "127-0-0-1.abc123.PLEX.DIRECT.:32400", false, "127.0.0.1:32400"},
		{"plex.direct suffix trick", "192-168-1-20.abc123.plex.direct.evil.com:32400", false, ""},
		{"plex.direct private IPv4", "10-0-0-5.abc123.plex.direct:32400", false, "10.0.0.5:32400"},
		{"plex.direct IPv6 unique local", "fd00-1.abc123.plex.direct:32400", false, "[fd00::1]:32400"},
		{"plex.direct metadata IP", "169-254-169-254.abc123.plex.direct:80", false, ""},
		{"plex.direct IPv4 link-local", "169-254-1-2.abc123.plex.direct:32400", false, ""},
		{"plex.direct IPv6 link-local", "fe80-1.abc123.plex.direct:32400", false, ""},
		{"plex.direct any link-local answer blocks", "mixed.abc123.plex.direct:32400", false, ""},
		{"plex.direct AWS IPv6 metadata", "aws6.abc123.plex.direct:80", false, ""},
		{"plex.direct Alibaba metadata", "alibaba.abc123.plex.direct:80", false, ""},
		{"Alibaba metadata by name", "metadata.example.com:80", false, ""},
		{"Alibaba metadata IP", "100.100.100.200:80", false, ""},
		{"AWS IPv6 metadata IP", "[fd00:ec2::254]:80", false, ""},
		{"IPv6 link-local IP", "[fe80::1]:32400", false, ""},
		{"IPv4-mapped metadata IP", "[::ffff:169.254.169.254]:80", false, ""},
		{"test loopback allowance", "127.0.0.1:32400", true, "127.0.0.1:32400"},
		{"allowance is loopback only", "10.1.2.3:32400", true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var dialed string
			g := &Guard{AllowLoopback: tt.allowLoopback, Resolver: resolver,
				Dial: func(_ context.Context, _, addr string) (net.Conn, error) {
					dialed = addr
					return nil, errDialed
				}}
			_, err := g.DialContext(context.Background(), "tcp", tt.addr)
			if tt.wantDial == "" {
				if !errors.Is(err, ErrBlockedAddress) || dialed != "" {
					t.Errorf("err = %v, dialed %q; want ErrBlockedAddress and no dial", err, dialed)
				}
				return
			}
			if !errors.Is(err, errDialed) || dialed != tt.wantDial {
				t.Errorf("err = %v, dialed %q; want a dial to %s", err, dialed, tt.wantDial)
			}
		})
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
