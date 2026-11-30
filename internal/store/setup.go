package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// HasUsers reports whether any user, active or disabled, exists.
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	has, err := s.q.HasUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("has users: %w", err)
	}
	return has, nil
}

// RotateSetupInvitation revokes every open setup invitation and adds a new
// one, so only the most recently issued setup link works.
func (s *Store) RotateSetupInvitation(ctx context.Context, capabilityHash []byte, expiresAt time.Time) (Invitation, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Invitation{}, fmt.Errorf("rotate setup invitation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q, now := s.q.WithTx(tx), s.nowMillis()
	if err := q.RevokeOpenSetupInvitations(ctx, sql.NullInt64{Int64: now, Valid: true}); err != nil {
		return Invitation{}, fmt.Errorf("revoke setup invitations: %w", err)
	}
	row, err := q.CreateInvitation(ctx, db.CreateInvitationParams{
		ID: s.newID(), CapabilityHash: capabilityHash, Kind: "setup", GrantedRole: string(RoleAdmin),
		ExpiresAt: expiresAt.UnixMilli(), Now: now,
	})
	if err != nil {
		return Invitation{}, fmt.Errorf("create setup invitation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Invitation{}, fmt.Errorf("rotate setup invitation: %w", err)
	}
	return invitationFromRow(row), nil
}

// LiveSetupInvitation returns the setup invitation for a capability hash if
// it can still be claimed: not consumed, revoked or expired, and no user
// exists yet. Otherwise it returns ErrNotFound.
func (s *Store) LiveSetupInvitation(ctx context.Context, capabilityHash []byte) (Invitation, error) {
	row, err := s.q.GetLiveSetupInvitation(ctx, db.GetLiveSetupInvitationParams{CapabilityHash: capabilityHash, Now: s.nowMillis()})
	if err != nil {
		return Invitation{}, notFound("live setup invitation", err)
	}
	return invitationFromRow(row), nil
}

// ClaimSetupInvitation consumes a live setup invitation and creates its
// claimant as the first admin, in one transaction. u.Role is ignored. It
// returns ErrNotFound if the invitation is unknown, consumed, revoked or
// expired, or if a user already exists. A non-empty address is stored as
// the instance's first address in the same transaction.
func (s *Store) ClaimSetupInvitation(ctx context.Context, capabilityHash []byte, u NewUser, address string) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("claim setup invitation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q, now := s.q.WithTx(tx), s.nowMillis()
	invID, err := q.ConsumeSetupInvitation(ctx, db.ConsumeSetupInvitationParams{
		Now: sql.NullInt64{Int64: now, Valid: true}, CapabilityHash: capabilityHash,
	})
	if err != nil {
		return User{}, notFound("consume setup invitation", err)
	}
	row, err := q.CreateUser(ctx, db.CreateUserParams{
		ID: s.newID(), PlexUuid: u.PlexUUID, Username: u.Username, DisplayName: u.DisplayName,
		Email: nullString(u.Email), AvatarUrl: nullString(u.AvatarURL), Role: string(RoleAdmin), Now: now,
	})
	if err != nil {
		return User{}, fmt.Errorf("create first admin: %w", err)
	}
	if err := q.SetInvitationClaimedBy(ctx, db.SetInvitationClaimedByParams{UserID: sql.NullString{String: row.ID, Valid: true}, ID: invID}); err != nil {
		return User{}, fmt.Errorf("record setup claimant: %w", err)
	}
	if err := addAddress(ctx, q, address, now); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("claim setup invitation: %w", err)
	}
	return userFromRow(row), nil
}

// InstanceAddresses returns the origins Mithrandir is reached at, oldest
// first.
func (s *Store) InstanceAddresses(ctx context.Context) ([]string, error) {
	out, err := s.q.ListInstanceAddresses(ctx)
	if err != nil {
		return nil, fmt.Errorf("list instance addresses: %w", err)
	}
	return out, nil
}

// addAddress stores address, if not empty, as an instance address.
func addAddress(ctx context.Context, q *db.Queries, address string, now int64) error {
	if address == "" {
		return nil
	}
	if err := q.AddInstanceAddress(ctx, db.AddInstanceAddressParams{Origin: address, Now: now}); err != nil {
		return fmt.Errorf("add instance address: %w", err)
	}
	return nil
}
