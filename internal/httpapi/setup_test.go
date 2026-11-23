package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func serveSetup(t *testing.T) (*httptest.Server, *auth.Setup, *time.Time) {
	t.Helper()
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "m.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	setup := &auth.Setup{Store: st, Clock: clock, Random: rand.Reader}
	srv := httptest.NewServer(New(Deps{
		Ready:  func(context.Context) error { return nil },
		NewID:  func() string { return "req" },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Setup:  setup,
		// The check is an unsafe method, so it passes the same-origin check.
		PublicOrigin: testOrigin,
	}))
	t.Cleanup(srv.Close)
	return srv, setup, &now
}

func checkSetup(t *testing.T, srv *httptest.Server, capability string) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"capability": capability})
	r, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/setup/check", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", testOrigin)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func issue(t *testing.T, s *auth.Setup) string {
	t.Helper()
	link, err := s.IssueLink(context.Background(), "https://m.example.com")
	if err != nil {
		t.Fatal(err)
	}
	_, capability, _ := strings.Cut(link, "#")
	return capability
}

func TestCheckSetupLink(t *testing.T) {
	t.Run("live link", func(t *testing.T) {
		srv, s, _ := serveSetup(t)
		status, body := checkSetup(t, srv, issue(t, s))
		if status != http.StatusOK || body["expiresAt"] != "2026-11-23T10:30:00Z" {
			t.Errorf("check = %d %v, want 200 with expiresAt", status, body)
		}
	})
	t.Run("unknown link", func(t *testing.T) {
		srv, _, _ := serveSetup(t)
		if status, body := checkSetup(t, srv, "nope"); status != http.StatusNotFound {
			t.Errorf("check = %d %v, want 404", status, body)
		}
	})
	t.Run("expired link", func(t *testing.T) {
		srv, s, now := serveSetup(t)
		capability := issue(t, s)
		*now = now.Add(auth.SetupLinkTTL)
		if status, body := checkSetup(t, srv, capability); status != http.StatusNotFound {
			t.Errorf("check = %d %v, want 404", status, body)
		}
	})
	t.Run("rotated link", func(t *testing.T) {
		srv, s, _ := serveSetup(t)
		old := issue(t, s)
		issue(t, s)
		if status, body := checkSetup(t, srv, old); status != http.StatusNotFound {
			t.Errorf("check = %d %v, want 404", status, body)
		}
	})
	t.Run("claimed link", func(t *testing.T) {
		srv, s, _ := serveSetup(t)
		capability := issue(t, s)
		if _, err := s.Claim(context.Background(), capability, store.NewUser{PlexUUID: "plex-a"}); err != nil {
			t.Fatal(err)
		}
		if status, body := checkSetup(t, srv, capability); status != http.StatusNotFound {
			t.Errorf("check = %d %v, want 404", status, body)
		}
	})
}
