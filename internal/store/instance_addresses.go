package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// ErrLastAddress means the change would leave the instance with no address,
// so nobody could sign in.
var ErrLastAddress = errors.New("store: the last address cannot be removed")

// InstanceAddresses returns the instance's addresses to an admin, oldest
// first.
func (a *Admin) InstanceAddresses(ctx context.Context) ([]string, error) {
	out, err := a.t.s.q.AdminListInstanceAddresses(ctx, a.t.userID)
	if err != nil {
		return nil, fmt.Errorf("list instance addresses: %w", err)
	}
	return out, nil
}

// AddInstanceAddress stores origin, already normalized, as an instance
// address. Adding one that is already listed keeps it.
func (a *Admin) AddInstanceAddress(ctx context.Context, origin string) error {
	n, err := a.t.s.q.AdminAddInstanceAddress(ctx, db.AdminAddInstanceAddressParams{
		Origin: origin, Now: a.t.s.nowMillis(), AdminID: a.t.userID,
	})
	return rowsOrNotFound("add instance address", n, err)
}

// RemoveInstanceAddress removes an instance address. It returns
// ErrNotFound for an address that is not listed, and ErrLastAddress for
// the only one.
func (a *Admin) RemoveInstanceAddress(ctx context.Context, origin string) error {
	n, err := a.t.s.q.AdminDeleteInstanceAddress(ctx, db.AdminDeleteInstanceAddressParams{
		Origin: origin, AdminID: a.t.userID,
	})
	if err != nil || n > 0 {
		return rowsOrNotFound("remove instance address", n, err)
	}
	all, err := a.InstanceAddresses(ctx)
	if err != nil {
		return err
	}
	if len(all) == 1 && all[0] == origin {
		return ErrLastAddress
	}
	return ErrNotFound
}
