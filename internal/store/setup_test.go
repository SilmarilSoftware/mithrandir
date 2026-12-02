package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRotateSetupInvitation(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()

	if has, err := s.HasUsers(ctx); err != nil || has {
		t.Fatalf("HasUsers on empty store = %v, %v", has, err)
	}
	first, err := s.RotateSetupInvitation(ctx, hash("first"), t0.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("RotateSetupInvitation: %v", err)
	}
	second, err := s.RotateSetupInvitation(ctx, hash("second"), t0.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("second RotateSetupInvitation: %v", err)
	}
	if first.ID == second.ID || second.Kind != "setup" || second.GrantedRole != RoleAdmin {
		t.Errorf("rotated invitation = %+v (first %+v)", second, first)
	}
	old, err := s.InvitationByCapabilityHash(ctx, hash("first"))
	if err != nil || !old.Revoked {
		t.Errorf("old setup invitation after rotation = %+v, %v; want revoked", old, err)
	}
	if _, err := s.ClaimSetupInvitation(ctx, hash("first"), NewUser{PlexUUID: "plex-a"}, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("claim of a rotated-out link = %v, want ErrNotFound", err)
	}
}

func TestClaimSetupInvitation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("first claim makes an admin, second fails", func(t *testing.T) {
		t.Parallel()
		s, _ := openIdentity(t)
		inv, err := s.RotateSetupInvitation(ctx, hash("cap"), t0.Add(30*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		// The role in the input is ignored: setup always grants admin.
		u, err := s.ClaimSetupInvitation(ctx, hash("cap"), NewUser{PlexUUID: "plex-a", Username: "alice", Role: RoleMember}, "")
		if err != nil {
			t.Fatalf("ClaimSetupInvitation: %v", err)
		}
		if u.Role != RoleAdmin || u.PlexUUID != "plex-a" || u.Username != "alice" {
			t.Errorf("claimed user = %+v", u)
		}
		got, err := s.InvitationByCapabilityHash(ctx, hash("cap"))
		if err != nil || !got.Consumed || got.ID != inv.ID {
			t.Errorf("invitation after claim = %+v, %v; want consumed", got, err)
		}
		if has, err := s.HasUsers(ctx); err != nil || !has {
			t.Errorf("HasUsers after claim = %v, %v", has, err)
		}
		if _, err := s.ClaimSetupInvitation(ctx, hash("cap"), NewUser{PlexUUID: "plex-b"}, ""); !errors.Is(err, ErrNotFound) {
			t.Errorf("second claim = %v, want ErrNotFound", err)
		}
		if _, err := s.UserByPlexUUID(ctx, "plex-b"); !errors.Is(err, ErrNotFound) {
			t.Errorf("second claimant was created: %v", err)
		}
	})

	t.Run("expired link fails", func(t *testing.T) {
		t.Parallel()
		s, now := openIdentity(t)
		if _, err := s.RotateSetupInvitation(ctx, hash("cap"), t0.Add(30*time.Minute)); err != nil {
			t.Fatal(err)
		}
		*now = t0.Add(30 * time.Minute)
		if _, err := s.ClaimSetupInvitation(ctx, hash("cap"), NewUser{PlexUUID: "plex-a"}, ""); !errors.Is(err, ErrNotFound) {
			t.Errorf("claim at expiry = %v, want ErrNotFound", err)
		}
		if has, _ := s.HasUsers(ctx); has {
			t.Error("expired claim created a user")
		}
	})

	t.Run("unknown or member capability fails", func(t *testing.T) {
		t.Parallel()
		s, _ := openIdentity(t)
		if _, err := s.ClaimSetupInvitation(ctx, hash("nope"), NewUser{PlexUUID: "plex-a"}, ""); !errors.Is(err, ErrNotFound) {
			t.Errorf("claim of unknown capability = %v, want ErrNotFound", err)
		}
	})

	t.Run("fails once a user exists", func(t *testing.T) {
		t.Parallel()
		s, _ := openIdentity(t)
		if _, err := s.RotateSetupInvitation(ctx, hash("cap"), t0.Add(30*time.Minute)); err != nil {
			t.Fatal(err)
		}
		mustUser(t, s, "plex-existing", RoleAdmin)
		if _, err := s.ClaimSetupInvitation(ctx, hash("cap"), NewUser{PlexUUID: "plex-a"}, ""); !errors.Is(err, ErrNotFound) {
			t.Errorf("claim with an existing user = %v, want ErrNotFound", err)
		}
	})
}

func TestLiveSetupInvitation(t *testing.T) {
	t.Parallel()
	s, now := openIdentity(t)
	ctx := context.Background()
	if _, err := s.RotateSetupInvitation(ctx, hash("cap"), t0.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	inv, err := s.LiveSetupInvitation(ctx, hash("cap"))
	if err != nil || !inv.ExpiresAt.Equal(t0.Add(30*time.Minute)) {
		t.Errorf("LiveSetupInvitation = %+v, %v", inv, err)
	}
	*now = t0.Add(31 * time.Minute)
	if _, err := s.LiveSetupInvitation(ctx, hash("cap")); !errors.Is(err, ErrNotFound) {
		t.Errorf("LiveSetupInvitation after expiry = %v, want ErrNotFound", err)
	}
}
