package demo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStartServesBothFakesOnLoopback(t *testing.T) {
	f, err := Start(context.Background(), Options{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	for _, url := range []string{f.PlexURL + "/identity", f.ModelURL + "/v1/models"} {
		resp, err := http.Get(url)
		if err != nil {
			t.Fatalf("GET %s: %v", url, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", url, resp.StatusCode)
		}
	}
	page := httptest.NewRecorder()
	f.PlexAuth.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/demo/plex/auth", nil))
	for _, account := range []string{"Demo Owner", "Demo Friend"} {
		if !strings.Contains(page.Body.String(), account) {
			t.Errorf("sign-in page does not offer %s:\n%s", account, page.Body)
		}
	}
	if err := f.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if resp, err := http.Get(f.PlexURL + "/identity"); err == nil {
		_ = resp.Body.Close()
		t.Error("fake Plex still answers after Close")
	}
}
