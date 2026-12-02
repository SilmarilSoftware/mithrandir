package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

// openIdentity opens a store with a fixed clock and sequential IDs.
func openIdentity(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	now := t0
	s := openTest(t, func() time.Time { return now })
	// Atomic, because tests that race two requests make IDs from two
	// goroutines.
	var n atomic.Int64
	s.newID = func() string { return fmt.Sprintf("id-%03d", n.Add(1)) }
	return s, &now
}

func hash(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

func mustUser(t *testing.T, s *Store, plexUUID string, role Role) (User, *Tenant) {
	t.Helper()
	ctx := context.Background()
	u, err := s.CreateUser(ctx, NewUser{PlexUUID: plexUUID, Username: plexUUID, Role: role})
	if err != nil {
		t.Fatalf("CreateUser(%s): %v", plexUUID, err)
	}
	tn, err := s.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatalf("Tenant(%s): %v", u.ID, err)
	}
	return u, tn
}

func TestUsers(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	u, tn := mustUser(t, s, "plex-a", RoleAdmin)

	if u.Role != RoleAdmin || u.Disabled || !u.CreatedAt.Equal(t0) {
		t.Errorf("CreateUser = %+v", u)
	}
	if _, err := s.CreateUser(ctx, NewUser{PlexUUID: "plex-a", Role: RoleMember}); err == nil {
		t.Error("second user with the same Plex UUID succeeded")
	}
	if _, err := s.CreateUser(ctx, NewUser{PlexUUID: "plex-x", Role: "owner"}); err == nil {
		t.Error("user with an unknown role succeeded")
	}
	got, err := s.UserByPlexUUID(ctx, "plex-a")
	if err != nil || got.ID != u.ID {
		t.Errorf("UserByPlexUUID = %+v, %v", got, err)
	}
	if _, err := s.UserByPlexUUID(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("UserByPlexUUID(nobody) err = %v, want ErrNotFound", err)
	}
	if me, err := tn.User(ctx); err != nil || me.ID != u.ID {
		t.Errorf("Tenant.User = %+v, %v", me, err)
	}
	if _, err := s.Tenant(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Tenant(missing) err = %v, want ErrNotFound", err)
	}
}

func TestDisableUserRevokesEverything(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	u, tn := mustUser(t, s, "plex-a", RoleMember)
	if err := tn.SavePlexCredential(ctx, PlexCredential{AccountTokenSealed: []byte("sealed"), VerifiedAt: t0}); err != nil {
		t.Fatal(err)
	}
	sess, err := tn.CreateSession(ctx, NewSession{TokenHash: hash("tok"), CSRFSealed: []byte("c"), IdleExpiresAt: t0.Add(time.Hour), AbsoluteExpiresAt: t0.Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.DisableUser(ctx, u.ID); err != nil {
		t.Fatalf("DisableUser: %v", err)
	}
	if err := s.DisableUser(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second DisableUser err = %v, want ErrNotFound", err)
	}
	if got, _ := s.UserByPlexUUID(ctx, "plex-a"); !got.Disabled {
		t.Error("user is not marked disabled")
	}
	if _, err := s.Tenant(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Tenant(disabled) err = %v, want ErrNotFound", err)
	}
	if _, err := s.SessionByTokenHash(ctx, sess.TokenHash); !errors.Is(err, ErrNotFound) {
		t.Errorf("SessionByTokenHash after disable err = %v, want ErrNotFound", err)
	}
	// A scope made before the user was disabled sees nothing either.
	if _, err := tn.PlexCredential(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("stale Tenant.PlexCredential err = %v, want ErrNotFound", err)
	}
	if _, err := tn.CreateSession(ctx, NewSession{TokenHash: hash("tok2"), CSRFSealed: []byte("c"), IdleExpiresAt: t0.Add(time.Hour), AbsoluteExpiresAt: t0.Add(time.Hour)}); !errors.Is(err, ErrNotFound) {
		t.Errorf("stale Tenant.CreateSession err = %v, want ErrNotFound", err)
	}
}

func TestSessions(t *testing.T) {
	t.Parallel()
	s, now := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleMember)

	sess, err := tn.CreateSession(ctx, NewSession{TokenHash: hash("tok"), CSRFSealed: []byte("c"), IdleExpiresAt: t0.Add(time.Hour), AbsoluteExpiresAt: t0.Add(24 * time.Hour)})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if sess.UserID != tn.UserID() || sess.Revoked || !sess.IdleExpiresAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("CreateSession = %+v", sess)
	}
	if _, err := tn.CreateSession(ctx, NewSession{TokenHash: []byte("short"), CSRFSealed: []byte("c"), IdleExpiresAt: t0, AbsoluteExpiresAt: t0}); err == nil {
		t.Error("session with a non-SHA-256 token hash succeeded")
	}
	if got, err := s.SessionByTokenHash(ctx, hash("tok")); err != nil || got.ID != sess.ID {
		t.Errorf("SessionByTokenHash = %+v, %v", got, err)
	}

	*now = t0.Add(time.Hour)
	if _, err := s.SessionByTokenHash(ctx, hash("tok")); !errors.Is(err, ErrNotFound) {
		t.Errorf("SessionByTokenHash after idle expiry err = %v, want ErrNotFound", err)
	}
	*now = t0

	if err := tn.RevokeSession(ctx, sess.ID); err != nil {
		t.Fatalf("RevokeSession: %v", err)
	}
	if err := tn.RevokeSession(ctx, sess.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second RevokeSession err = %v, want ErrNotFound", err)
	}
	if _, err := s.SessionByTokenHash(ctx, hash("tok")); !errors.Is(err, ErrNotFound) {
		t.Errorf("SessionByTokenHash after revoke err = %v, want ErrNotFound", err)
	}
	if got, err := tn.Session(ctx, sess.ID); err != nil || !got.Revoked {
		t.Errorf("Session after revoke = %+v, %v", got, err)
	}
}

func TestTouchSession(t *testing.T) {
	t.Parallel()
	s, now := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleMember)
	_, other := mustUser(t, s, "plex-b", RoleMember)

	sess, err := tn.CreateSession(ctx, NewSession{ID: "chosen-id", TokenHash: hash("tok"), CSRFSealed: []byte("c"), IdleExpiresAt: t0.Add(time.Hour), AbsoluteExpiresAt: t0.Add(2 * time.Hour)})
	if err != nil || sess.ID != "chosen-id" || !sess.LastSeenAt.Equal(t0) {
		t.Fatalf("CreateSession with an ID = %+v, %v", sess, err)
	}

	*now = t0.Add(30 * time.Minute)
	if err := tn.TouchSession(ctx, sess.ID, now.Add(time.Hour)); err != nil {
		t.Fatalf("TouchSession: %v", err)
	}
	got, _ := tn.Session(ctx, sess.ID)
	if !got.LastSeenAt.Equal(*now) || !got.IdleExpiresAt.Equal(t0.Add(90*time.Minute)) {
		t.Errorf("after touch = %+v, want last seen %v and idle expiry %v", got, *now, t0.Add(90*time.Minute))
	}

	if err := tn.TouchSession(ctx, sess.ID, t0.Add(5*time.Hour)); err != nil {
		t.Fatalf("TouchSession past the absolute expiry: %v", err)
	}
	if got, _ := tn.Session(ctx, sess.ID); !got.IdleExpiresAt.Equal(got.AbsoluteExpiresAt) {
		t.Errorf("idle expiry %v not capped at absolute %v", got.IdleExpiresAt, got.AbsoluteExpiresAt)
	}

	if err := other.TouchSession(ctx, sess.ID, t0.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("TouchSession on another user's session err = %v, want ErrNotFound", err)
	}
	if err := tn.RevokeSession(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := tn.TouchSession(ctx, sess.ID, t0.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("TouchSession on a revoked session err = %v, want ErrNotFound", err)
	}
}

func TestPlexCredential(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleMember)

	if _, err := tn.PlexCredential(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("PlexCredential before save err = %v, want ErrNotFound", err)
	}
	for _, tok := range []string{"first", "second"} {
		if err := tn.SavePlexCredential(ctx, PlexCredential{AccountTokenSealed: []byte(tok), VerifiedAt: t0}); err != nil {
			t.Fatalf("SavePlexCredential(%s): %v", tok, err)
		}
	}
	got, err := tn.PlexCredential(ctx)
	if err != nil || string(got.AccountTokenSealed) != "second" || !got.VerifiedAt.Equal(t0) {
		t.Errorf("PlexCredential = %+v, %v", got, err)
	}
}

func TestInvitationsAndAuthFlows(t *testing.T) {
	t.Parallel()
	s, now := openIdentity(t)
	ctx := context.Background()
	_, admin := mustUser(t, s, "plex-a", RoleAdmin)

	setup, err := s.CreateSetupInvitation(ctx, hash("setup"), t0.Add(time.Hour))
	if err != nil || setup.Kind != "setup" || setup.GrantedRole != RoleAdmin || setup.CreatedByUserID != "" {
		t.Fatalf("CreateSetupInvitation = %+v, %v", setup, err)
	}
	inv, err := admin.CreateMemberInvitation(ctx, hash("member"), t0.Add(time.Hour))
	if err != nil || inv.Kind != "member" || inv.CreatedByUserID != admin.UserID() {
		t.Fatalf("CreateMemberInvitation = %+v, %v", inv, err)
	}
	if got, err := s.InvitationByCapabilityHash(ctx, hash("member")); err != nil || got.ID != inv.ID {
		t.Errorf("InvitationByCapabilityHash = %+v, %v", got, err)
	}
	if err := admin.RevokeInvitation(ctx, inv.ID); err != nil {
		t.Fatalf("RevokeInvitation: %v", err)
	}
	if got, err := admin.Invitation(ctx, inv.ID); err != nil || !got.Revoked {
		t.Errorf("Invitation after revoke = %+v, %v", got, err)
	}

	if _, err := s.CreateAuthFlow(ctx, AuthFlow{Kind: "setup", StateHash: hash("s0"), PlexPinID: 1, PlexPinCodeSealed: []byte("p"), ReturnPath: "/"}); err == nil {
		t.Error("setup flow without an invitation succeeded")
	}
	flow, err := s.CreateAuthFlow(ctx, AuthFlow{Kind: "setup", InvitationID: setup.ID, StateHash: hash("s1"), PlexPinID: 7, PlexPinCodeSealed: []byte("p"), ReturnPath: "/", ExpiresAt: t0.Add(10 * time.Minute)})
	if err != nil {
		t.Fatalf("CreateAuthFlow: %v", err)
	}
	if got, err := s.AuthFlowByStateHash(ctx, hash("s1")); err != nil || got.ID != flow.ID || got.PlexPinID != 7 {
		t.Errorf("AuthFlowByStateHash = %+v, %v", got, err)
	}
	if err := s.ConsumeAuthFlow(ctx, flow.ID); err != nil {
		t.Fatalf("ConsumeAuthFlow: %v", err)
	}
	if err := s.ConsumeAuthFlow(ctx, flow.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second ConsumeAuthFlow err = %v, want ErrNotFound", err)
	}
	if _, err := s.AuthFlowByStateHash(ctx, hash("s1")); !errors.Is(err, ErrNotFound) {
		t.Errorf("AuthFlowByStateHash after consume err = %v, want ErrNotFound", err)
	}

	expiring, err := s.CreateAuthFlow(ctx, AuthFlow{Kind: "login", StateHash: hash("s2"), PlexPinID: 8, PlexPinCodeSealed: []byte("p"), ReturnPath: "/", ExpiresAt: t0.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	*now = t0.Add(time.Minute)
	if err := s.ConsumeAuthFlow(ctx, expiring.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("ConsumeAuthFlow after expiry err = %v, want ErrNotFound", err)
	}
}

// TestCrossTenant checks that one user's IDs read as not found for another.
func TestCrossTenant(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, alice := mustUser(t, s, "plex-alice", RoleAdmin)
	_, bob := mustUser(t, s, "plex-bob", RoleAdmin)

	if err := alice.SavePlexCredential(ctx, PlexCredential{AccountTokenSealed: []byte("alice-token"), VerifiedAt: t0}); err != nil {
		t.Fatal(err)
	}
	sess, err := alice.CreateSession(ctx, NewSession{TokenHash: hash("alice"), CSRFSealed: []byte("c"), IdleExpiresAt: t0.Add(time.Hour), AbsoluteExpiresAt: t0.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := alice.CreateMemberInvitation(ctx, hash("alice-inv"), t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		call func() error
	}{
		{"Session", func() error { _, err := bob.Session(ctx, sess.ID); return err }},
		{"RevokeSession", func() error { return bob.RevokeSession(ctx, sess.ID) }},
		{"Invitation", func() error { _, err := bob.Invitation(ctx, inv.ID); return err }},
		{"RevokeInvitation", func() error { return bob.RevokeInvitation(ctx, inv.ID) }},
		{"PlexCredential", func() error { _, err := bob.PlexCredential(ctx); return err }},
	}
	for _, tt := range tests {
		if err := tt.call(); !errors.Is(err, ErrNotFound) {
			t.Errorf("bob.%s on alice's row: err = %v, want ErrNotFound", tt.name, err)
		}
	}

	// Alice's rows are untouched by Bob's attempts.
	if got, err := alice.Session(ctx, sess.ID); err != nil || got.Revoked {
		t.Errorf("alice.Session = %+v, %v", got, err)
	}
	if got, err := alice.Invitation(ctx, inv.ID); err != nil || got.Revoked {
		t.Errorf("alice.Invitation = %+v, %v", got, err)
	}
	if got, err := alice.PlexCredential(ctx); err != nil || !bytes.Equal(got.AccountTokenSealed, []byte("alice-token")) {
		t.Errorf("alice.PlexCredential = %+v, %v", got, err)
	}
}

func TestPruneAuth(t *testing.T) {
	t.Parallel()
	s, now := openIdentity(t)
	ctx := context.Background()
	_, admin := mustUser(t, s, "plex-a", RoleAdmin)
	flow := func(state string, ttl time.Duration) AuthFlow {
		t.Helper()
		f, err := s.CreateAuthFlow(ctx, AuthFlow{Kind: "login", StateHash: hash(state), PlexPinID: 1, PlexPinCodeSealed: []byte("p"), ReturnPath: "/", ExpiresAt: now.Add(ttl)})
		if err != nil {
			t.Fatalf("CreateAuthFlow: %v", err)
		}
		return f
	}
	session := func(token string, ttl time.Duration) Session {
		t.Helper()
		sess, err := admin.CreateSession(ctx, NewSession{TokenHash: hash(token), CSRFSealed: []byte("c"), IdleExpiresAt: now.Add(ttl), AbsoluteExpiresAt: now.Add(ttl)})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		return sess
	}
	invite := func(capability string, ttl time.Duration) Invitation {
		t.Helper()
		inv, err := admin.CreateMemberInvitation(ctx, hash(capability), now.Add(ttl))
		if err != nil {
			t.Fatalf("CreateMemberInvitation: %v", err)
		}
		return inv
	}

	// At t0: rows that will be stale a day later, by expiry, use or revocation.
	flow("expired", time.Minute)
	if err := s.ConsumeAuthFlow(ctx, flow("consumed", time.Hour).ID); err != nil {
		t.Fatal(err)
	}
	session("expired", time.Hour)
	if err := admin.RevokeSession(ctx, session("revoked", 30*24*time.Hour).ID); err != nil {
		t.Fatal(err)
	}
	invite("expired", time.Hour)
	if err := admin.RevokeInvitation(ctx, invite("revoked", 30*24*time.Hour).ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.LiveAuthFlowCount(ctx); err != nil || n != 1 {
		t.Errorf("LiveAuthFlowCount = %d, %v, want 1 (the unexpired, unconsumed flow)", n, err)
	}

	// A day and a minute on, those are stale; rows that ended only recently,
	// or have not ended, are kept.
	*now = t0.Add(StaleAuthAge + 2*time.Hour)
	flow("live", time.Minute)
	flow("recent", -time.Minute)
	live := session("live", time.Hour)
	liveInv := invite("live", time.Hour)
	if n, err := s.LiveAuthFlowCount(ctx); err != nil || n != 1 {
		t.Errorf("LiveAuthFlowCount = %d, %v, want 1", n, err)
	}
	n, err := s.PruneAuth(ctx)
	if err != nil || n != 6 {
		t.Fatalf("PruneAuth = %d, %v, want 6 rows deleted", n, err)
	}
	if n, err := s.PruneAuth(ctx); err != nil || n != 0 {
		t.Errorf("second PruneAuth = %d, %v, want 0", n, err)
	}
	var flows, sessions, invitations int
	for q, dst := range map[string]*int{
		"SELECT COUNT(*) FROM auth_flows":    &flows,
		"SELECT COUNT(*) FROM auth_sessions": &sessions,
		"SELECT COUNT(*) FROM invitations":   &invitations,
	} {
		if err := s.db.QueryRowContext(ctx, q).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	if flows != 2 || sessions != 1 || invitations != 1 {
		t.Errorf("after prune: %d flows, %d sessions, %d invitations, want 2, 1, 1", flows, sessions, invitations)
	}
	if _, err := s.SessionByTokenHash(ctx, hash("live")); err != nil {
		t.Errorf("live session %s pruned: %v", live.ID, err)
	}
	if got, err := admin.Invitation(ctx, liveInv.ID); err != nil || got.Revoked {
		t.Errorf("live invitation after prune = %+v, %v", got, err)
	}
}
