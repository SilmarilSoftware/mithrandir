package auth

import "testing"

func TestClaimableHost(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"192.168.1.10:8484", true},
		{"10.0.1.2", true},
		{"127.0.0.1:8080", true},
		{"[::1]:8080", true},
		{"[fd00::1]", true},
		// A Tailscale or public IP: a DNS-rebinding page never has an IP host.
		{"100.101.102.103:8484", true},
		{"203.0.113.7", true},
		{"localhost:8080", true},
		{"unraid:8484", true},
		{"tower.local", true},
		{"mithrandir.lan:8080", true},
		{"mithrandir.home.arpa", true},
		{"mithrandir.internal", true},
		{"mithrandir.example.com", false},
		{"mithrandir.example.com:443", false},
		{"evil.example", false},
		{"", false},
	} {
		if got := ClaimableHost(tc.host); got != tc.want {
			t.Errorf("ClaimableHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
	if !ClaimableOrigin("http://192.168.1.10:8484") || ClaimableOrigin("https://mithrandir.example.com") || ClaimableOrigin("not an origin") {
		t.Error("ClaimableOrigin does not follow ClaimableHost")
	}
}
