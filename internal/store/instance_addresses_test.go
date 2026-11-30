package store

import (
	"context"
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
