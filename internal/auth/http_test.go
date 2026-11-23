package auth

import (
	"net/http"
	"testing"
	"time"
)

func TestSessionCookieAttributes(t *testing.T) {
	exp := time.Date(2027, 2, 21, 10, 0, 0, 0, time.UTC)
	c := SessionCookie("tok", exp)
	if c.Name != CookieName || c.Value != "tok" || c.Path != "/" || !c.Expires.Equal(exp) ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Domain != "" {
		t.Errorf("SessionCookie = %+v, want HttpOnly; Secure; SameSite=Lax on / until %v", c, exp)
	}
	if c := ClearedCookie(); c.MaxAge >= 0 || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("ClearedCookie = %+v", c)
	}
}

func TestOrigin(t *testing.T) {
	tests := map[string]string{
		"https://Mithrandir.Example/app/": "https://mithrandir.example",
		"https://m.example:8443":          "https://m.example:8443",
		"http://127.0.0.1:8080":           "http://127.0.0.1:8080",
		"https://m.example:443/":          "https://m.example",
		"http://m.example:80":             "http://m.example",
		"https://[::1]:443":               "https://[::1]",
		"http://m.example:443":            "http://m.example:443",
		"":                                "",
		"not a url":                       "",
	}
	for in, want := range tests {
		if got := Origin(in); got != want {
			t.Errorf("Origin(%q) = %q, want %q", in, got, want)
		}
	}
}
