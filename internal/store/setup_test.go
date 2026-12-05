package store

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestCreateFirstAdmin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("first one is an admin, second fails", func(t *testing.T) {
		t.Parallel()
		s, _ := openIdentity(t)
		if has, err := s.HasUsers(ctx); err != nil || has {
			t.Fatalf("HasUsers on empty store = %v, %v", has, err)
		}
		// The role in the input is ignored: the first user is always an admin.
		u, err := s.CreateFirstAdmin(ctx, NewUser{PlexUUID: "plex-a", Username: "alice", Role: RoleMember}, "")
		if err != nil {
			t.Fatalf("CreateFirstAdmin: %v", err)
		}
		if u.Role != RoleAdmin || u.PlexUUID != "plex-a" || u.Username != "alice" {
			t.Errorf("first admin = %+v", u)
		}
		if has, err := s.HasUsers(ctx); err != nil || !has {
			t.Errorf("HasUsers after the first admin = %v, %v", has, err)
		}
		if _, err := s.CreateFirstAdmin(ctx, NewUser{PlexUUID: "plex-b"}, ""); !errors.Is(err, ErrNotFound) {
			t.Errorf("second first admin = %v, want ErrNotFound", err)
		}
		if _, err := s.UserByPlexUUID(ctx, "plex-b"); !errors.Is(err, ErrNotFound) {
			t.Errorf("second claimant was created: %v", err)
		}
	})

	t.Run("fails once any user exists", func(t *testing.T) {
		t.Parallel()
		s, _ := openIdentity(t)
		mustUser(t, s, "plex-existing", RoleMember)
		if _, err := s.CreateFirstAdmin(ctx, NewUser{PlexUUID: "plex-a"}, ""); !errors.Is(err, ErrNotFound) {
			t.Errorf("first admin with an existing user = %v, want ErrNotFound", err)
		}
	})

	t.Run("only one of many at once wins", func(t *testing.T) {
		t.Parallel()
		s, _ := openIdentity(t)
		var wg sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			wg.Go(func() {
				_, errs[i] = s.CreateFirstAdmin(ctx, NewUser{PlexUUID: "plex-" + string(rune('a'+i))}, "")
			})
		}
		wg.Wait()
		won := 0
		for _, err := range errs {
			switch {
			case err == nil:
				won++
			case !errors.Is(err, ErrNotFound):
				t.Errorf("CreateFirstAdmin = %v, want nil or ErrNotFound", err)
			}
		}
		if won != 1 {
			t.Errorf("%d first admins, want 1", won)
		}
	})
}
