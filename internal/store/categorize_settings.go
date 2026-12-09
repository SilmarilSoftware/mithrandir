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

// The bounds and default of how many groups one auto-categorize run judges,
// at most. Each group is its own call, so the bound keeps a run, and the
// review it leaves, a size a person gets through; it does not change what
// one call sends.
const (
	MinCategorizeBatchSize     = 1
	MaxCategorizeBatchSize     = 100
	DefaultCategorizeBatchSize = 25
)

// ErrBatchSizeOutOfRange means a batch size outside
// MinCategorizeBatchSize..MaxCategorizeBatchSize.
var ErrBatchSizeOutOfRange = fmt.Errorf("batch size must be from %d to %d", MinCategorizeBatchSize, MaxCategorizeBatchSize)

// CategorizeBatchSize reports how many groups one auto-categorize run
// judges, at most, and so the most collections it proposes. It is
// DefaultCategorizeBatchSize until an admin picks another.
func (s *Store) CategorizeBatchSize(ctx context.Context) (int, error) {
	n, err := s.q.GetCategorizeBatchSize(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultCategorizeBatchSize, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get categorize batch size: %w", err)
	}
	return int(n), nil
}

// SetCategorizeBatchSize sets how many groups one auto-categorize run
// judges, at most, for the whole instance.
func (a *Admin) SetCategorizeBatchSize(ctx context.Context, n int) error {
	if n < MinCategorizeBatchSize || n > MaxCategorizeBatchSize {
		return ErrBatchSizeOutOfRange
	}
	rows, err := a.t.s.q.AdminSetCategorizeBatchSize(ctx, db.AdminSetCategorizeBatchSizeParams{
		BatchSize: int64(n), Now: a.t.s.nowMillis(), AdminID: a.t.userID,
	})
	return rowsOrNotFound("set categorize batch size", rows, err)
}

// CategorizeBatchSize reports the instance's batch size to an admin.
func (a *Admin) CategorizeBatchSize(ctx context.Context) (int, error) {
	return a.t.s.CategorizeBatchSize(ctx)
}
