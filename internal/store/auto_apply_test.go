package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// offReason reads why an output's rule last turned off, even for a deleted
// output, which reads leave out.
func offReason(t *testing.T, s *Store, id string) (on bool, reason string) {
	t.Helper()
	var r *string
	if err := s.db.QueryRow(`SELECT auto_apply, auto_apply_off_reason FROM managed_outputs WHERE id = ?`, id).Scan(&on, &r); err != nil {
		t.Fatal(err)
	}
	if r != nil {
		reason = *r
	}
	return on, reason
}

func TestAutoApplyRule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	u, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	adopt := func(kind, key string) ManagedOutput {
		t.Helper()
		o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: kind, RatingKey: key, Title: key})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	col, pl := adopt("collection", "70"), adopt("playlist", "80")

	if col.AutoApply || col.AutoApplySetBy != "" || !col.AutoApplySetAt.IsZero() || col.AutoApplyOffReason != "" {
		t.Errorf("new output = %+v, want the rule off", col)
	}
	// Another user's output and a playlist have no rule to set.
	if _, err := other.SetAutoApply(ctx, col.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's SetAutoApply = %v, want ErrNotFound", err)
	}
	if _, err := tn.SetAutoApply(ctx, pl.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetAutoApply on a playlist = %v, want ErrNotFound", err)
	}

	*now = now.Add(time.Minute)
	on := func() {
		t.Helper()
		got, err := tn.SetAutoApply(ctx, col.ID, true)
		if err != nil || !got.AutoApply || got.AutoApplySetBy != u.ID || !got.AutoApplySetAt.Equal(*now) || got.AutoApplyOffReason != "" {
			t.Fatalf("SetAutoApply on = %+v, %v", got, err)
		}
	}
	on()
	got, err := tn.SetAutoApply(ctx, col.ID, false)
	if err != nil || got.AutoApply || got.AutoApplySetBy != "" || got.AutoApplyOffReason != "" {
		t.Errorf("SetAutoApply off = %+v, %v, want off with no reason", got, err)
	}

	// It turns off by itself, recording why; turning it on clears the reason.
	on()
	*now = now.Add(time.Minute)
	if err := tn.TurnOffAutoApply(ctx, col.ID, AutoApplyOffDrifted); err != nil {
		t.Fatal(err)
	}
	got, _ = tn.ManagedOutput(ctx, col.ID)
	if got.AutoApply || got.AutoApplyOffReason != AutoApplyOffDrifted || !got.AutoApplyOffAt.Equal(*now) || got.AutoApplySetBy != u.ID {
		t.Errorf("after drift = %+v, want off because it drifted", got)
	}
	// A rule already off keeps its reason.
	if err := tn.TurnOffAutoApply(ctx, col.ID, AutoApplyOffMissing); err != nil {
		t.Fatal(err)
	}
	if _, reason := offReason(t, s, col.ID); reason != AutoApplyOffDrifted {
		t.Errorf("reason after a second turn-off = %q, want drifted", reason)
	}

	// Saving the connection as the owner leaves it; losing the owner role
	// turns it off. Another user cannot turn it off.
	on()
	if err := other.TurnOffAutoApply(ctx, col.ID, AutoApplyOffMissing); err != nil {
		t.Fatal(err)
	}
	if err := other.TurnOffConnectionAutoApply(ctx, conn.ID, AutoApplyOffLostAccess); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.SavePlexConnection(ctx, conn); err != nil {
		t.Fatal(err)
	}
	if on, _ := offReason(t, s, col.ID); !on {
		t.Fatal("rule off after another user's calls or an owner save, want on")
	}
	shared := conn
	shared.Role = PlexRoleShared
	if _, err := tn.SavePlexConnection(ctx, shared); err != nil {
		t.Fatal(err)
	}
	if on, reason := offReason(t, s, col.ID); on || reason != AutoApplyOffLostAccess {
		t.Errorf("after losing the owner role = %v %q, want off, lost_access", on, reason)
	}

	// Deleting the output turns it off too.
	if _, err := tn.SavePlexConnection(ctx, conn); err != nil {
		t.Fatal(err)
	}
	on()
	if err := tn.MarkOutputDeleted(ctx, col.ID); err != nil {
		t.Fatal(err)
	}
	if on, reason := offReason(t, s, col.ID); on || reason != AutoApplyOffDeleted {
		t.Errorf("after delete = %v %q, want off, deleted", on, reason)
	}
	if _, err := tn.SetAutoApply(ctx, col.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetAutoApply on a deleted output = %v, want ErrNotFound", err)
	}
}
