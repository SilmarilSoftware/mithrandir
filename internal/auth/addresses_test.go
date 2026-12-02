package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func stored(list ...string) *Addresses {
	a := NewAddresses("", func(context.Context) ([]string, error) { return list, nil }, nil)
	if err := a.Refresh(context.Background()); err != nil {
		panic(err)
	}
	return a
}

func originStatus(a *Addresses, host, origin string) int {
	r := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/v1/auth/plex/poll", nil)
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	a.CheckOrigin(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, r)
	return w.Code
}

func TestCheckOriginAddresses(t *testing.T) {
	none := stored()
	one := stored("https://m.example.com")
	public := NewAddresses("https://m.example.com", func(context.Context) ([]string, error) {
		return []string{"https://other.example"}, nil
	}, nil)
	_ = public.Refresh(context.Background())
	tests := []struct {
		name         string
		a            *Addresses
		host, origin string
		want         int
	}{
		{"before the claim, Origin matching Host", none, "192.168.1.5:8080", "http://192.168.1.5:8080", http.StatusOK},
		{"before the claim, another Origin", none, "192.168.1.5:8080", "http://evil.example", http.StatusForbidden},
		{"before the claim, no Origin", none, "m.example.com", "", http.StatusForbidden},
		{"nil addresses act as none", nil, "m.example.com", "https://m.example.com", http.StatusOK},
		{"stored address", one, "m.example.com", "https://m.example.com", http.StatusOK},
		{"stored address behind a plain-HTTP proxy hop", one, "m.example.com:443", "https://m.example.com", http.StatusOK},
		{"a second origin after the claim", one, "other.example", "https://other.example", http.StatusForbidden},
		{"wrong scheme for the stored host", one, "m.example.com", "http://m.example.com", http.StatusForbidden},
		{"public URL", public, "m.example.com", "https://m.example.com", http.StatusOK},
		{"public URL ignores the stored list", public, "other.example", "https://other.example", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := originStatus(tt.a, tt.host, tt.origin); got != tt.want {
				t.Errorf("status = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAddressesPickCookiesAndHSTS(t *testing.T) {
	a := stored("https://m.example.com", "http://127.0.0.1:8080", "http://192.168.1.10:8080")
	tests := []struct {
		name, host              string
		prefixed, secure, known bool
	}{
		{"HTTPS address", "m.example.com", true, true, true},
		{"HTTPS address, Host case and port differ", "M.Example.com:443", true, true, true},
		{"loopback HTTP address", "127.0.0.1:8080", false, false, true},
		{"private HTTP address", "192.168.1.10:8080", false, false, true},
		{"unlisted host", "192.168.1.5:8080", false, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := a.Cookies(tt.host).HostPrefixed(); got != tt.prefixed {
				t.Errorf("Cookies(%q).HostPrefixed() = %v, want %v", tt.host, got, tt.prefixed)
			}
			if got := a.Cookies(tt.host).Session("t", time.Time{}).Secure; got != tt.secure {
				t.Errorf("Cookies(%q) Secure = %v, want %v", tt.host, got, tt.secure)
			}
			if got := a.HSTS(tt.host); got != tt.prefixed {
				t.Errorf("HSTS(%q) = %v, want %v", tt.host, got, tt.prefixed)
			}
			if got := a.Known(tt.host); got != tt.known {
				t.Errorf("Known(%q) = %v, want %v", tt.host, got, tt.known)
			}
		})
	}
	if !stored().Known("anything.example") {
		t.Error("before the claim every host should be known")
	}
	// Before the claim the request's Host decides: a LAN host gets cookies
	// a browser keeps over plain HTTP, any other host keeps Secure.
	for host, secure := range map[string]bool{"192.168.1.10:8080": false, "tower.local:8080": false, "m.example.com": true} {
		if got := stored().Cookies(host).Session("t", time.Time{}).Secure; got != secure {
			t.Errorf("before the claim, Cookies(%q) Secure = %v, want %v", host, got, secure)
		}
	}
	// A public URL picks the cookies for every host, as before addresses.
	if !NewAddresses("https://m.example.com", nil, nil).Cookies("localhost:8080").HostPrefixed() {
		t.Error("public URL cookies are not prefixed on another host")
	}
}
