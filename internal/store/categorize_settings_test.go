package store

import (
	"context"
	"errors"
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

func TestCategorizeBatchSizeIs25UntilAnAdminPicksAnother(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	if n, err := s.CategorizeBatchSize(ctx); err != nil || n != DefaultCategorizeBatchSize {
		t.Fatalf("CategorizeBatchSize on a new instance = %d, %v, want %d", n, err, DefaultCategorizeBatchSize)
	}
	_, adminTn := mustUser(t, s, "plex-admin", RoleAdmin)
	a, err := adminTn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetCategorizeBatchSize(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if n, err := s.CategorizeBatchSize(ctx); err != nil || n != 10 {
		t.Errorf("CategorizeBatchSize after setting 10 = %d, %v", n, err)
	}
	// The two settings share a row; changing one keeps the other.
	if err := a.SetCategorizeAfterSync(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CategorizeBatchSize(ctx); n != 10 {
		t.Errorf("CategorizeBatchSize after turning after sync on = %d, want 10", n)
	}
	if err := a.SetCategorizeBatchSize(ctx, 40); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.CategorizeAfterSync(ctx); !on {
		t.Error("after sync turned off when the batch size changed")
	}
	for _, bad := range []int{0, -1, MaxCategorizeBatchSize + 1} {
		if err := a.SetCategorizeBatchSize(ctx, bad); !errors.Is(err, ErrBatchSizeOutOfRange) {
			t.Errorf("SetCategorizeBatchSize(%d) = %v, want ErrBatchSizeOutOfRange", bad, err)
		}
	}
	if n, _ := s.CategorizeBatchSize(ctx); n != 40 {
		t.Errorf("CategorizeBatchSize after refused changes = %d, want 40", n)
	}
}
