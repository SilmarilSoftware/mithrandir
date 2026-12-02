package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"slices"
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

func TestMetricsSettingsAreOffWithNoTokenUntilAnAdminChangesThem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	if m, err := s.MetricsSettings(ctx); err != nil || m.Enabled || m.TokenHash != nil {
		t.Fatalf("MetricsSettings on a new instance = %+v, %v, want off with no token", m, err)
	}
	_, adminTn := mustUser(t, s, "plex-admin", RoleAdmin)
	a, err := adminTn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The sync schedule shares the row and keeps its value.
	if err := a.SetSyncInterval(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("token"))
	if err := a.SetMetricsEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetMetricsTokenHash(ctx, hash[:]); err != nil {
		t.Fatal(err)
	}
	m, err := s.MetricsSettings(ctx)
	if err != nil || !m.Enabled || !bytes.Equal(m.TokenHash, hash[:]) {
		t.Errorf("MetricsSettings after turning on with a token = %+v, %v", m, err)
	}
	if d, _ := s.SyncInterval(ctx); d != time.Hour {
		t.Errorf("SyncInterval after the metrics changes = %v, want 1h kept", d)
	}
	if err := a.SetMetricsTokenHash(ctx, []byte("short")); err == nil {
		t.Error("SetMetricsTokenHash with 5 bytes succeeded, want the database to refuse it")
	}
	if err := a.SetMetricsTokenHash(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.SetMetricsEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	if m, err := s.MetricsSettings(ctx); err != nil || m.Enabled || m.TokenHash != nil {
		t.Errorf("MetricsSettings after turning off and removing the token = %+v, %v", m, err)
	}
}

func TestTrustedProxiesAreEmptyUntilAnAdminSetsThem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	if got, err := s.TrustedProxies(ctx); err != nil || len(got) != 0 || got == nil {
		t.Fatalf("TrustedProxies on a new instance = %#v, %v, want an empty list", got, err)
	}
	_, adminTn := mustUser(t, s, "plex-admin", RoleAdmin)
	a, err := adminTn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.0.0.1", "172.16.0.0/12"}
	if err := a.SetTrustedProxies(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, err := s.TrustedProxies(ctx); err != nil || !slices.Equal(got, want) {
		t.Errorf("TrustedProxies after setting = %v, %v, want %v", got, err, want)
	}
	if err := a.SetTrustedProxies(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := a.TrustedProxies(ctx); err != nil || len(got) != 0 {
		t.Errorf("TrustedProxies after clearing = %v, %v, want none", got, err)
	}
	// Setting another column keeps the list.
	if err := a.SetTrustedProxies(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSyncInterval(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.TrustedProxies(ctx); !slices.Equal(got, want) {
		t.Errorf("TrustedProxies after another setting changed = %v, want %v", got, want)
	}
}
