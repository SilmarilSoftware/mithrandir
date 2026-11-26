package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// ErrLastAdmin means the change would leave the instance without an active
// admin.
var ErrLastAdmin = errors.New("store: the last admin cannot be disabled or removed")

// ErrSelf means an admin tried to disable or remove their own account.
var ErrSelf = errors.New("store: an admin cannot disable or remove themselves")

// Admin is the instance admin's scope: user management and invitations
// across the whole instance. Every query in it also checks, in SQL, that the
// acting user is still an active admin, so an Admin made before a demotion or
// disable can do nothing.
type Admin struct {
	t *Tenant
}

// Admin returns the admin scope if the user is an active admin, or
// ErrNotFound.
func (t *Tenant) Admin(ctx context.Context) (*Admin, error) {
	u, err := t.User(ctx)
	if err != nil {
		return nil, err
	}
	if u.Role != RoleAdmin {
		return nil, ErrNotFound
	}
	return &Admin{t: t}, nil
}

// Users lists every user, active or disabled, oldest first.
func (a *Admin) Users(ctx context.Context) ([]User, error) {
	rows, err := a.t.s.q.AdminListUsers(ctx, a.t.userID)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	out := make([]User, 0, len(rows))
	for _, r := range rows {
		out = append(out, userFromRow(r))
	}
	return out, nil
}

// DisableUser disables a user and revokes their sessions. Disabling a user
// who is already disabled does nothing. It returns ErrNotFound for an
// unknown user, ErrSelf for the acting admin and ErrLastAdmin for the last
// active admin.
func (a *Admin) DisableUser(ctx context.Context, userID string) error {
	if userID == a.t.userID {
		return ErrSelf
	}
	tx, err := a.t.s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("disable user: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q, now := a.t.s.q.WithTx(tx), a.t.nullNow()
	n, err := q.AdminDisableUser(ctx, db.AdminDisableUserParams{Now: now, ID: userID, AdminID: a.t.userID})
	if err != nil {
		return fmt.Errorf("disable user: %w", err)
	}
	if n == 0 {
		return a.refused(ctx, q, userID)
	}
	if err := q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{Now: now, UserID: userID}); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	return tx.Commit()
}

// PurgeUser deletes a user and everything they own. It returns ErrNotFound
// for an unknown user, ErrSelf for the acting admin and ErrLastAdmin for the
// last active admin.
func (a *Admin) PurgeUser(ctx context.Context, userID string) error {
	if userID == a.t.userID {
		return ErrSelf
	}
	n, err := a.t.s.q.AdminPurgeUser(ctx, db.AdminPurgeUserParams{ID: userID, AdminID: a.t.userID})
	if err != nil {
		return fmt.Errorf("purge user: %w", err)
	}
	if n == 0 {
		return a.refused(ctx, a.t.s.q, userID)
	}
	return nil
}

// refused explains why a guarded change to userID touched no row.
func (a *Admin) refused(ctx context.Context, q *db.Queries, userID string) error {
	row, err := q.AdminGetUser(ctx, db.AdminGetUserParams{ID: userID, AdminID: a.t.userID})
	switch {
	case err != nil:
		return notFound("user", err)
	case row.Status == "disabled":
		return nil
	case row.Role == string(RoleAdmin):
		return ErrLastAdmin
	}
	return fmt.Errorf("user %s: change refused for an unknown reason", userID)
}

// CreateInvitation adds a member invitation created by this admin.
func (a *Admin) CreateInvitation(ctx context.Context, capabilityHash []byte, expiresAt time.Time) (Invitation, error) {
	return a.t.CreateMemberInvitation(ctx, capabilityHash, expiresAt)
}

// OpenInvitations lists the member invitations, by any admin, that can still
// be claimed, oldest first.
func (a *Admin) OpenInvitations(ctx context.Context) ([]Invitation, error) {
	rows, err := a.t.s.q.AdminListOpenInvitations(ctx, db.AdminListOpenInvitationsParams{Now: a.t.s.nowMillis(), AdminID: a.t.userID})
	if err != nil {
		return nil, fmt.Errorf("list invitations: %w", err)
	}
	out := make([]Invitation, 0, len(rows))
	for _, r := range rows {
		out = append(out, invitationFromRow(r))
	}
	return out, nil
}

// RevokeInvitation revokes an open member invitation by any admin.
func (a *Admin) RevokeInvitation(ctx context.Context, id string) error {
	n, err := a.t.s.q.AdminRevokeInvitation(ctx, db.AdminRevokeInvitationParams{Now: a.t.nullNow(), ID: id, AdminID: a.t.userID})
	return rowsOrNotFound("revoke invitation", n, err)
}
