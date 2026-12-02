package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

func TestPlexWebhook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, adminTn := mustUser(t, s, "plex-admin", RoleAdmin)
	_, otherTn := mustUser(t, s, "plex-admin-2", RoleAdmin)
	a, err := adminTn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlexWebhook(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("PlexWebhook before any = %v, want ErrNotFound", err)
	}
	if err := a.SavePlexWebhook(ctx, []byte("sealed-1")); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	if err := s.TouchPlexWebhook(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.PlexWebhook(ctx)
	if err != nil || got.UserID != adminTn.UserID() || !bytes.Equal(got.SecretSealed, []byte("sealed-1")) || !got.LastEventAt.Equal(*now) {
		t.Fatalf("PlexWebhook = %+v, %v", got, err)
	}

	// Another admin's rotation takes it over and clears the last event.
	other, err := otherTn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.SavePlexWebhook(ctx, []byte("sealed-2")); err != nil {
		t.Fatal(err)
	}
	got, err = a.PlexWebhook(ctx)
	if err != nil || got.UserID != otherTn.UserID() || !bytes.Equal(got.SecretSealed, []byte("sealed-2")) || !got.LastEventAt.IsZero() {
		t.Fatalf("PlexWebhook after rotation = %+v, %v", got, err)
	}

	// Once its admin is disabled, the secret is not found, and an Admin
	// scope made before the change can neither read nor save it.
	if err := a.DisableUser(ctx, otherTn.UserID()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlexWebhook(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("PlexWebhook of a disabled admin = %v, want ErrNotFound", err)
	}
	if _, err := other.PlexWebhook(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin's PlexWebhook = %v, want ErrNotFound", err)
	}
	if err := other.SavePlexWebhook(ctx, []byte("sealed-3")); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin's SavePlexWebhook = %v, want ErrNotFound", err)
	}
}
