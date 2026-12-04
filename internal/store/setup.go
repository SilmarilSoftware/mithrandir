package store

import (
	"context"
	"fmt"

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

// CreateFirstAdmin creates u as the instance's first user, an admin, if no
// user exists yet, in one transaction. u.Role is ignored. It returns
// ErrNotFound if a user already exists, so two people signing in at once
// cannot both become the first admin. A non-empty address is stored as the
// instance's first address in the same transaction.
func (s *Store) CreateFirstAdmin(ctx context.Context, u NewUser, address string) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("create first admin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q, now := s.q.WithTx(tx), s.nowMillis()
	// Transactions begin immediately (store.go), so this check and the
	// insert below cannot interleave with another first sign-in.
	has, err := q.HasUsers(ctx)
	if err != nil {
		return User{}, fmt.Errorf("has users: %w", err)
	}
	if has {
		return User{}, ErrNotFound
	}
	row, err := q.CreateUser(ctx, db.CreateUserParams{
		ID: s.newID(), PlexUuid: u.PlexUUID, Username: u.Username, DisplayName: u.DisplayName,
		Email: nullString(u.Email), AvatarUrl: nullString(u.AvatarURL), Role: string(RoleAdmin), Now: now,
	})
	if err != nil {
		return User{}, fmt.Errorf("create first admin: %w", err)
	}
	if err := addAddress(ctx, q, address, now); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("create first admin: %w", err)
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
