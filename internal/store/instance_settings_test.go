package store

import (
	"context"
	"testing"
	"time"
)

func TestSyncIntervalIsSixHoursUntilAnAdminPicksOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	if d, err := s.SyncInterval(ctx); err != nil || d != 6*time.Hour {
		t.Fatalf("SyncInterval on a new instance = %v, %v, want 6h", d, err)
	}
	_, adminTn := mustUser(t, s, "plex-admin", RoleAdmin)
	a, err := adminTn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []time.Duration{time.Hour, 0, 24 * time.Hour} {
		if err := a.SetSyncInterval(ctx, want); err != nil {
			t.Fatal(err)
		}
		if d, err := s.SyncInterval(ctx); err != nil || d != want {
			t.Errorf("SyncInterval after setting %v = %v, %v", want, d, err)
		}
	}
	if err := a.SetSyncInterval(ctx, 10*time.Minute); err == nil {
		t.Error("SetSyncInterval(10m) succeeded, want the database to refuse it")
	}
	if d, _ := s.SyncInterval(ctx); d != 24*time.Hour {
		t.Errorf("SyncInterval after a refused change = %v, want 24h kept", d)
	}
}
