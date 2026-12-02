package store

import (
	"context"
	"testing"
)

func TestCategorizeAfterSyncIsOffUntilAnAdminTurnsItOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	if on, err := s.CategorizeAfterSync(ctx); err != nil || on {
		t.Fatalf("CategorizeAfterSync on a new instance = %v, %v, want off", on, err)
	}
	_, adminTn := mustUser(t, s, "plex-admin", RoleAdmin)
	a, err := adminTn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if err := a.SetCategorizeAfterSync(ctx, want); err != nil {
			t.Fatal(err)
		}
		if on, err := s.CategorizeAfterSync(ctx); err != nil || on != want {
			t.Errorf("CategorizeAfterSync after setting %v = %v, %v", want, on, err)
		}
	}
}
