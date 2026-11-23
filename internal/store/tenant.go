package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// Tenant is the central tenancy scope: every query on a row a user owns goes
// through it, and it supplies that user's ID to the query. The SQL side of the
// scope is the tenant_users view, so a disabled user's rows read as not found
// even through a Tenant made before they were disabled. Foreign or missing IDs
// return ErrNotFound, which handlers turn into 404.
type Tenant struct {
	s      *Store
	userID string
}

// Tenant returns the scope for an active user, or ErrNotFound.
func (s *Store) Tenant(ctx context.Context, userID string) (*Tenant, error) {
	if _, err := s.q.GetTenantUser(ctx, userID); err != nil {
		return nil, notFound("tenant", err)
	}
	return &Tenant{s: s, userID: userID}, nil
}

// UserID is the signed-in user's ID.
func (t *Tenant) UserID() string { return t.userID }

// User returns the signed-in user.
func (t *Tenant) User(ctx context.Context) (User, error) {
	row, err := t.s.q.GetTenantUser(ctx, t.userID)
	if err != nil {
		return User{}, notFound("user", err)
	}
	return userFromRow(row), nil
}

// SavePlexCredential creates or replaces the user's sealed plex.tv token.
func (t *Tenant) SavePlexCredential(ctx context.Context, c PlexCredential) error {
	n, err := t.s.q.UpsertPlexCredential(ctx, db.UpsertPlexCredentialParams{
		ID: t.s.newID(), AccountTokenSealed: c.AccountTokenSealed, VerifiedAt: c.VerifiedAt.UnixMilli(),
		Now: t.s.nowMillis(), UserID: t.userID,
	})
	return rowsOrNotFound("save plex credential", n, err)
}

// PlexCredential returns the user's sealed plex.tv token.
func (t *Tenant) PlexCredential(ctx context.Context) (PlexCredential, error) {
	row, err := t.s.q.GetPlexCredential(ctx, t.userID)
	if err != nil {
		return PlexCredential{}, notFound("plex credential", err)
	}
	return PlexCredential{AccountTokenSealed: row.AccountTokenSealed, VerifiedAt: fromMillis(row.VerifiedAt)}, nil
}

// RevokePlexAccess deletes the user's plex.tv credential and revokes all of
// their sessions in one transaction, as when Plex answers 401 to their token:
// they must sign in with Plex again.
func (t *Tenant) RevokePlexAccess(ctx context.Context) error {
	tx, err := t.s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("revoke plex access: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := t.s.q.WithTx(tx)
	if err := q.DeletePlexCredential(ctx, t.userID); err != nil {
		return fmt.Errorf("delete plex credential: %w", err)
	}
	if err := q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{Now: t.nullNow(), UserID: t.userID}); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("revoke plex access: %w", err)
	}
	return nil
}

// CreateSession starts a session for the user.
func (t *Tenant) CreateSession(ctx context.Context, ns NewSession) (Session, error) {
	id := ns.ID
	if id == "" {
		id = t.s.newID()
	}
	n, err := t.s.q.CreateSession(ctx, db.CreateSessionParams{
		ID: id, TokenHash: ns.TokenHash, CsrfSealed: ns.CSRFSealed, Now: t.s.nowMillis(),
		IdleExpiresAt: ns.IdleExpiresAt.UnixMilli(), AbsoluteExpiresAt: ns.AbsoluteExpiresAt.UnixMilli(), UserID: t.userID,
	})
	if err := rowsOrNotFound("create session", n, err); err != nil {
		return Session{}, err
	}
	return t.Session(ctx, id)
}

// Session returns one of the user's sessions, revoked or not.
func (t *Tenant) Session(ctx context.Context, id string) (Session, error) {
	row, err := t.s.q.GetSession(ctx, db.GetSessionParams{ID: id, UserID: t.userID})
	if err != nil {
		return Session{}, notFound("session", err)
	}
	return sessionFromRow(row), nil
}

// TouchSession records activity on one of the user's live sessions and moves
// its idle expiry to idleExpiresAt, capped at the absolute expiry.
func (t *Tenant) TouchSession(ctx context.Context, id string, idleExpiresAt time.Time) error {
	n, err := t.s.q.TouchSession(ctx, db.TouchSessionParams{
		Now: t.s.nowMillis(), IdleExpiresAt: idleExpiresAt.UnixMilli(), ID: id, UserID: t.userID,
	})
	return rowsOrNotFound("touch session", n, err)
}

// RevokeSession ends one of the user's sessions.
func (t *Tenant) RevokeSession(ctx context.Context, id string) error {
	n, err := t.s.q.RevokeSession(ctx, db.RevokeSessionParams{Now: t.nullNow(), ID: id, UserID: t.userID})
	return rowsOrNotFound("revoke session", n, err)
}

// CreateMemberInvitation adds an invitation created by this user. The caller
// checks that the user is an admin.
func (t *Tenant) CreateMemberInvitation(ctx context.Context, capabilityHash []byte, expiresAt time.Time) (Invitation, error) {
	if _, err := t.User(ctx); err != nil {
		return Invitation{}, err
	}
	return t.s.createInvitation(ctx, "member", RoleMember, t.userID, capabilityHash, expiresAt)
}

// Invitation returns an invitation this user created.
func (t *Tenant) Invitation(ctx context.Context, id string) (Invitation, error) {
	row, err := t.s.q.GetInvitation(ctx, db.GetInvitationParams{ID: id, UserID: nullString(t.userID)})
	if err != nil {
		return Invitation{}, notFound("invitation", err)
	}
	return invitationFromRow(row), nil
}

// RevokeInvitation revokes an open invitation this user created.
func (t *Tenant) RevokeInvitation(ctx context.Context, id string) error {
	n, err := t.s.q.RevokeInvitation(ctx, db.RevokeInvitationParams{Now: t.nullNow(), ID: id, UserID: nullString(t.userID)})
	return rowsOrNotFound("revoke invitation", n, err)
}

func (t *Tenant) nullNow() sql.NullInt64 { return sql.NullInt64{Int64: t.s.nowMillis(), Valid: true} }
