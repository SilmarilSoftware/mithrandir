package store

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestDeploymentKeyCheck(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	ctx := context.Background()

	if _, err := s.DeploymentKeyCheck(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeploymentKeyCheck on an empty database: err = %v, want ErrNotFound", err)
	}
	for _, v := range [][]byte{[]byte("first"), []byte("second")} {
		if err := s.SaveDeploymentKeyCheck(ctx, v); err != nil {
			t.Fatalf("SaveDeploymentKeyCheck: %v", err)
		}
		got, err := s.DeploymentKeyCheck(ctx)
		if err != nil || !bytes.Equal(got, v) {
			t.Fatalf("DeploymentKeyCheck = %q, %v; want %q", got, err, v)
		}
	}
}

func TestHasSealedValues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// A database that was never migrated has no tables yet.
	raw, err := Open(ctx, filepath.Join(t.TempDir(), "raw.db"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if has, err := raw.HasSealedValues(ctx); err != nil || has {
		t.Fatalf("HasSealedValues before migrating = %v, %v; want false", has, err)
	}

	s, _ := openIdentity(t)
	if has, err := s.HasSealedValues(ctx); err != nil || has {
		t.Fatalf("HasSealedValues on a fresh database = %v, %v; want false", has, err)
	}
	// The check value alone does not count: it guards the key, it is not
	// data sealed under it.
	if err := s.SaveDeploymentKeyCheck(ctx, []byte("check")); err != nil {
		t.Fatal(err)
	}
	if has, err := s.HasSealedValues(ctx); err != nil || has {
		t.Fatalf("HasSealedValues with only the check value = %v, %v; want false", has, err)
	}
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	mustConnection(t, tn, "conn-a")
	if has, err := s.HasSealedValues(ctx); err != nil || !has {
		t.Fatalf("HasSealedValues with a saved Plex connection = %v, %v; want true", has, err)
	}
}
