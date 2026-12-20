package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestAgentTokens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, admin := mustUser(t, s, "plex-a", RoleAdmin)
	member, tn := mustUser(t, s, "plex-b", RoleMember)
	_, other := mustUser(t, s, "plex-c", RoleMember)
	signedIn := PlexCredential{AccountTokenSealed: []byte("sealed"), VerifiedAt: t0}
	if err := tn.SavePlexCredential(ctx, signedIn); err != nil {
		t.Fatal(err)
	}

	laptop, err := tn.CreateAgentToken(ctx, NewAgentToken{Name: "Claude Code on laptop", TokenHash: hash("laptop")})
	if err != nil {
		t.Fatal(err)
	}
	if laptop.ID == "" || laptop.UserID != member.ID || laptop.Name != "Claude Code on laptop" ||
		!laptop.CreatedAt.Equal(t0) || !laptop.LastUsedAt.IsZero() {
		t.Fatalf("CreateAgentToken = %+v", laptop)
	}
	*now = t0.Add(time.Minute)
	desk, err := tn.CreateAgentToken(ctx, NewAgentToken{Name: "Cursor", TokenHash: hash("desk")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.CreateAgentToken(ctx, NewAgentToken{Name: "same hash", TokenHash: hash("desk")}); err == nil {
		t.Error("a second token with the same hash was created")
	}

	list, err := tn.AgentTokens(ctx)
	if err != nil || len(list) != 2 || list[0].ID != desk.ID || list[1].ID != laptop.ID {
		t.Fatalf("AgentTokens = %+v, %v; want newest first", list, err)
	}
	if list, err := other.AgentTokens(ctx); err != nil || len(list) != 0 {
		t.Errorf("another user's AgentTokens = %+v, %v; want none", list, err)
	}

	got, gotTn, gotUser, err := s.AgentTokenByHash(ctx, hash("laptop"))
	if err != nil || got.ID != laptop.ID || got.UserID != member.ID || gotTn.UserID() != member.ID || gotUser.ID != member.ID || gotUser.Username != "plex-b" {
		t.Fatalf("AgentTokenByHash = %+v, %v, %+v, %v", got, gotTn, gotUser, err)
	}
	if _, _, _, err := s.AgentTokenByHash(ctx, hash("unknown")); !errors.Is(err, ErrNotFound) {
		t.Errorf("AgentTokenByHash of an unknown hash = %v, want ErrNotFound", err)
	}

	*now = t0.Add(time.Hour)
	if err := tn.TouchAgentToken(ctx, laptop.ID); err != nil {
		t.Fatal(err)
	}
	if got, _, _, _ := s.AgentTokenByHash(ctx, hash("laptop")); !got.LastUsedAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("LastUsedAt after a touch = %v", got.LastUsedAt)
	}

	// A user Plex signed out has no working tokens until they sign in again.
	if err := tn.RevokePlexAccess(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.AgentTokenByHash(ctx, hash("laptop")); !errors.Is(err, ErrNotFound) {
		t.Errorf("AgentTokenByHash of a user Plex signed out = %v, want ErrNotFound", err)
	}
	if err := tn.SavePlexCredential(ctx, signedIn); err != nil {
		t.Fatal(err)
	}
	if got, _, _, err := s.AgentTokenByHash(ctx, hash("laptop")); err != nil || got.ID != laptop.ID {
		t.Errorf("AgentTokenByHash after signing in again = %+v, %v", got, err)
	}

	// Another user's token reads as missing.
	if err := other.TouchAgentToken(ctx, laptop.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's TouchAgentToken = %v, want ErrNotFound", err)
	}
	if err := other.DeleteAgentToken(ctx, laptop.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's DeleteAgentToken = %v, want ErrNotFound", err)
	}

	if err := tn.DeleteAgentToken(ctx, desk.ID); err != nil {
		t.Fatal(err)
	}
	if err := tn.DeleteAgentToken(ctx, desk.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting a deleted token = %v, want ErrNotFound", err)
	}
	if _, _, _, err := s.AgentTokenByHash(ctx, hash("desk")); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted token's AgentTokenByHash = %v, want ErrNotFound", err)
	}

	// A disabled user's tokens stop working, and their scope sees none.
	a, err := admin.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DisableUser(ctx, member.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.AgentTokenByHash(ctx, hash("laptop")); !errors.Is(err, ErrNotFound) {
		t.Errorf("a disabled user's AgentTokenByHash = %v, want ErrNotFound", err)
	}
	if err := tn.TouchAgentToken(ctx, laptop.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a disabled user's TouchAgentToken = %v, want ErrNotFound", err)
	}
	if _, err := tn.CreateAgentToken(ctx, NewAgentToken{Name: "x", TokenHash: hash("x")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a disabled user's CreateAgentToken = %v, want ErrNotFound", err)
	}
	if list, err := tn.AgentTokens(ctx); err != nil || len(list) != 0 {
		t.Errorf("a disabled user's AgentTokens = %+v, %v; want none", list, err)
	}
}

func TestAgentTokensAreCapped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleMember)
	for i := range MaxAgentTokens {
		if _, err := tn.CreateAgentToken(ctx, NewAgentToken{Name: "t", TokenHash: hash(fmt.Sprint(i))}); err != nil {
			t.Fatalf("token %d: %v", i, err)
		}
	}
	if _, err := tn.CreateAgentToken(ctx, NewAgentToken{Name: "one more", TokenHash: hash("more")}); !errors.Is(err, ErrTooManyAgentTokens) {
		t.Fatalf("token over the cap = %v, want ErrTooManyAgentTokens", err)
	}
	list, err := tn.AgentTokens(ctx)
	if err != nil || len(list) != MaxAgentTokens {
		t.Fatalf("AgentTokens = %d, %v; want %d", len(list), err, MaxAgentTokens)
	}
	if err := tn.DeleteAgentToken(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.CreateAgentToken(ctx, NewAgentToken{Name: "one more", TokenHash: hash("more")}); err != nil {
		t.Errorf("token after revoking one = %v", err)
	}
}

func TestAgentTokenAliases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleMember)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	at, err := tn.CreateAgentToken(ctx, NewAgentToken{Name: "Claude Code", TokenHash: hash("a")})
	if err != nil {
		t.Fatal(err)
	}
	if ids, err := tn.AgentTokenAliases(ctx, at.ID); err != nil || len(ids) != 0 {
		t.Fatalf("aliases of a new token = %v, %v", ids, err)
	}
	if err := tn.AddAgentTokenAliases(ctx, at.ID, 1, []string{"item-1", "item-2"}); err != nil {
		t.Fatal(err)
	}
	if err := tn.AddAgentTokenAliases(ctx, at.ID, 3, []string{"item-9"}); err != nil {
		t.Fatal(err)
	}
	if ids, err := tn.AgentTokenAliases(ctx, at.ID); err != nil || !sameList(ids, []string{"item-1", "item-2", "item-9"}) {
		t.Fatalf("aliases = %v, %v", ids, err)
	}
	// An alias or item that already has a number is refused, all or nothing.
	if err := tn.AddAgentTokenAliases(ctx, at.ID, 4, []string{"item-4", "item-1"}); err == nil {
		t.Error("giving an item a second alias succeeded")
	}
	if err := tn.AddAgentTokenAliases(ctx, at.ID, 3, []string{"item-3"}); err == nil {
		t.Error("reusing an alias succeeded")
	}
	if ids, _ := tn.AgentTokenAliases(ctx, at.ID); len(ids) != 3 {
		t.Errorf("aliases after refused adds = %v, want the three", ids)
	}

	// Another user can neither read nor add to them.
	if ids, err := other.AgentTokenAliases(ctx, at.ID); err != nil || len(ids) != 0 {
		t.Errorf("another user's aliases = %v, %v; want none", ids, err)
	}
	if err := other.AddAgentTokenAliases(ctx, at.ID, 4, []string{"item-4"}); err == nil {
		t.Error("another user added an alias")
	}

	// Revoking the token deletes them.
	if err := tn.DeleteAgentToken(ctx, at.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM agent_token_aliases`).Scan(&n); err != nil || n != 0 {
		t.Errorf("aliases left after revoking = %d, %v", n, err)
	}
}
