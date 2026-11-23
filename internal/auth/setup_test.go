package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

func newSetup(t *testing.T) (*Setup, *time.Time) {
	t.Helper()
	now := t0
	clock := func() time.Time { return now }
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "m.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Distinct, deterministic bytes for each link.
	random := bytes.NewReader(bytes.Repeat([]byte("abcdefghijklmnopqrstuvwxyz012345ABCDEFGHIJKLMNOPQRSTUVWXYZ6789!?"), 4))
	return &Setup{Store: st, Clock: clock, Random: random}, &now
}

func capabilityOf(t *testing.T, link string) string {
	t.Helper()
	prefix := "https://plex.example.com/setup#"
	if !strings.HasPrefix(link, prefix) || len(link) == len(prefix) {
		t.Fatalf("link %q does not carry the capability in the fragment of %s", link, prefix)
	}
	return strings.TrimPrefix(link, prefix)
}

func TestSetupLink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := newSetup(t)

	link, err := s.IssueLink(ctx, "https://plex.example.com/")
	if err != nil {
		t.Fatalf("IssueLink: %v", err)
	}
	capability := capabilityOf(t, link)

	inv, err := s.Store.InvitationByCapabilityHash(ctx, HashCapability(capability))
	if err != nil {
		t.Fatalf("invitation for issued link: %v", err)
	}
	if sum := sha256.Sum256([]byte(capability)); !bytes.Equal(inv.CapabilityHash, sum[:]) {
		t.Error("stored capability is not its SHA-256 hash")
	}
	if !inv.ExpiresAt.Equal(t0.Add(30 * time.Minute)) {
		t.Errorf("expires at %v, want 30 minutes after issue", inv.ExpiresAt)
	}
	if exp, err := s.Check(ctx, capability); err != nil || !exp.Equal(inv.ExpiresAt) {
		t.Errorf("Check = %v, %v", exp, err)
	}

	// A restart rotates the link: the old one stops working.
	rotated, err := s.IssueLink(ctx, "https://plex.example.com")
	if err != nil {
		t.Fatalf("second IssueLink: %v", err)
	}
	if rotated == link {
		t.Fatal("restart reissued the same link")
	}
	if _, err := s.Check(ctx, capability); !errors.Is(err, ErrInvalidSetupLink) {
		t.Errorf("Check(old link) = %v, want ErrInvalidSetupLink", err)
	}
	newCap := capabilityOf(t, rotated)

	u, err := s.Claim(ctx, newCap, store.NewUser{PlexUUID: "plex-a"})
	if err != nil || u.Role != store.RoleAdmin {
		t.Fatalf("Claim = %+v, %v", u, err)
	}
	if _, err := s.Claim(ctx, newCap, store.NewUser{PlexUUID: "plex-b"}); !errors.Is(err, ErrInvalidSetupLink) {
		t.Errorf("second Claim = %v, want ErrInvalidSetupLink", err)
	}

	// With a user, no link is issued.
	*now = t0.Add(time.Hour)
	if link, err := s.IssueLink(ctx, "https://plex.example.com"); err != nil || link != "" {
		t.Errorf("IssueLink with users = %q, %v; want none", link, err)
	}
}

func TestSetupLinkExpires(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := newSetup(t)
	link, err := s.IssueLink(ctx, "https://plex.example.com")
	if err != nil {
		t.Fatal(err)
	}
	capability := capabilityOf(t, link)
	*now = t0.Add(SetupLinkTTL)
	if _, err := s.Check(ctx, capability); !errors.Is(err, ErrInvalidSetupLink) {
		t.Errorf("Check at expiry = %v, want ErrInvalidSetupLink", err)
	}
	if _, err := s.Claim(ctx, capability, store.NewUser{PlexUUID: "plex-a"}); !errors.Is(err, ErrInvalidSetupLink) {
		t.Errorf("Claim at expiry = %v, want ErrInvalidSetupLink", err)
	}
}
