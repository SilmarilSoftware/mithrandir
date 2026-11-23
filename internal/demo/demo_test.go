package demo

import (
	"context"
	"net/http"
	"testing"
)

func TestStartServesBothFakesOnLoopback(t *testing.T) {
	f, err := Start(context.Background())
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
	if err := f.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if resp, err := http.Get(f.PlexURL + "/identity"); err == nil {
		_ = resp.Body.Close()
		t.Error("fake Plex still answers after Close")
	}
}
