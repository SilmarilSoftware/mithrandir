package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestInstanceAddresses(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()

	if got, err := s.InstanceAddresses(ctx); err != nil || len(got) != 0 {
		t.Fatalf("InstanceAddresses on empty store = %v, %v", got, err)
	}
	if _, err := s.RotateSetupInvitation(ctx, hash("cap"), t0.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimSetupInvitation(ctx, hash("cap"), NewUser{PlexUUID: "plex-a"}, "https://m.example.com"); err != nil {
		t.Fatalf("ClaimSetupInvitation: %v", err)
	}
	want := []string{"https://m.example.com"}
	if got, err := s.InstanceAddresses(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("InstanceAddresses after claim = %v, %v; want %v", got, err, want)
	}

	// A failed claim stores nothing: the address shares the claim's transaction.
	if _, err := s.ClaimSetupInvitation(ctx, hash("cap"), NewUser{PlexUUID: "plex-b"}, "https://evil.example"); err == nil {
		t.Fatal("second claim succeeded")
	}
	if got, err := s.InstanceAddresses(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("InstanceAddresses after a failed claim = %v, %v; want %v", got, err, want)
	}
}

func TestAdminManagesInstanceAddresses(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const first, second = "https://m.example.com", "http://192.168.1.5:8080"
	for _, o := range []string{first, second, first} {
		if err := a.AddInstanceAddress(ctx, o); err != nil {
			t.Fatalf("AddInstanceAddress(%s) = %v", o, err)
		}
	}
	// The clock stands still, so both sort by origin.
	want := []string{second, first}
	if got, err := a.InstanceAddresses(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("InstanceAddresses = %v, %v; want %v, the repeat kept once", got, err, want)
	}

	if err := a.RemoveInstanceAddress(ctx, "https://unknown.example"); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove an unlisted address = %v, want ErrNotFound", err)
	}
	if err := a.RemoveInstanceAddress(ctx, first); err != nil {
		t.Fatalf("RemoveInstanceAddress = %v", err)
	}
	if err := a.RemoveInstanceAddress(ctx, second); !errors.Is(err, ErrLastAddress) {
		t.Errorf("remove the last address = %v, want ErrLastAddress", err)
	}
	if got, err := s.InstanceAddresses(ctx); err != nil || !reflect.DeepEqual(got, []string{second}) {
		t.Errorf("InstanceAddresses = %v, %v; want [%s]", got, err, second)
	}

	// An Admin scope made before its user was disabled changes nothing.
	b, err := other.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.DisableUser(ctx, tn.UserID()); err != nil {
		t.Fatal(err)
	}
	if err := a.AddInstanceAddress(ctx, first); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin AddInstanceAddress = %v, want ErrNotFound", err)
	}
	if err := b.AddInstanceAddress(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := a.RemoveInstanceAddress(ctx, first); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin RemoveInstanceAddress = %v, want ErrNotFound", err)
	}
	if got, err := a.InstanceAddresses(ctx); err != nil || len(got) != 0 {
		t.Errorf("disabled admin InstanceAddresses = %v, %v; want none", got, err)
	}
}
