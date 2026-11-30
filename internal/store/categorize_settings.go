package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// CategorizeAfterSync reports whether a sync queues a categorization of
// each enabled library on its own. It is off until an admin turns it on.
func (s *Store) CategorizeAfterSync(ctx context.Context) (bool, error) {
	on, err := s.q.GetCategorizeAfterSync(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get categorize after sync: %w", err)
	}
	return on != 0, nil
}

// SetCategorizeAfterSync turns categorizing after each sync on or off for
// the whole instance.
func (a *Admin) SetCategorizeAfterSync(ctx context.Context, on bool) error {
	var v int64
	if on {
		v = 1
	}
	n, err := a.t.s.q.AdminSetCategorizeAfterSync(ctx, db.AdminSetCategorizeAfterSyncParams{
		AfterSync: v, Now: a.t.s.nowMillis(), AdminID: a.t.userID,
	})
	return rowsOrNotFound("set categorize after sync", n, err)
}

// CategorizeAfterSync reports the instance's setting to an admin.
func (a *Admin) CategorizeAfterSync(ctx context.Context) (bool, error) {
	return a.t.s.CategorizeAfterSync(ctx)
}
