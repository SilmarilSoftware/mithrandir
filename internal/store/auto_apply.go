package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// Why a managed collection's auto-apply rule turned itself off.
const (
	AutoApplyOffDeleted    = "deleted"     // the output was deleted
	AutoApplyOffDrifted    = "drifted"     // a sync found it changed in Plex
	AutoApplyOffMissing    = "missing"     // a sync did not find it in Plex
	AutoApplyOffLostAccess = "lost_access" // Plex no longer lets its user write it
)

// SetAutoApply turns one of the user's managed collections' auto-apply rule
// on or off at their request and returns the output. Turning it on records
// the user and the time; either way, any reason it last turned itself off is
// cleared, and a change is recorded as activity. A playlist, a deleted output or a foreign one is ErrNotFound. The
// caller checks that Plex lets the user write the collection.
func (t *Tenant) SetAutoApply(ctx context.Context, id string, enabled bool) (ManagedOutput, error) {
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		was, err := q.GetManagedOutput(ctx, db.GetManagedOutputParams{ID: id, UserID: t.userID})
		if err != nil {
			return notFound("get managed output", err)
		}
		var n int64
		c := change{kind: ActivityAutoApplyOn}
		if enabled {
			n, err = q.EnableManagedOutputAutoApply(ctx, db.EnableManagedOutputAutoApplyParams{
				UserID: nullString(t.userID), Now: t.nullNow(), ID: id,
			})
		} else {
			c.kind = ActivityAutoApplyOff
			n, err = q.DisableManagedOutputAutoApply(ctx, db.DisableManagedOutputAutoApplyParams{
				Now: t.s.nowMillis(), ID: id, UserID: t.userID,
			})
		}
		if err := rowsOrNotFound("set auto-apply", n, err); err != nil {
			return err
		}
		if (was.AutoApply == 1) == enabled {
			return nil
		}
		return t.record(ctx, q, id, c)
	})
	if err != nil {
		return ManagedOutput{}, err
	}
	return t.ManagedOutput(ctx, id)
}

// TurnOffAutoApply turns one of the user's outputs' auto-apply rule off by
// itself, recording reason, one of the AutoApplyOff reasons, and records
// that as activity, in one transaction. A rule that is already off, and a
// foreign output, are left as they are.
func (t *Tenant) TurnOffAutoApply(ctx context.Context, id, reason string) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		return turnOffAutoApply(ctx, q, t, id, reason)
	})
}

func turnOffAutoApply(ctx context.Context, q *db.Queries, t *Tenant, id, reason string) error {
	n, err := q.TurnOffManagedOutputAutoApply(ctx, db.TurnOffManagedOutputAutoApplyParams{
		Reason: nullString(reason), Now: t.nullNow(), ID: id, UserID: t.userID,
	})
	if err != nil {
		return fmt.Errorf("turn off auto-apply: %w", err)
	}
	if n == 0 || reason == AutoApplyOffDeleted {
		return nil // The delete is recorded instead.
	}
	return t.record(ctx, q, id, change{kind: ActivityAutoApplyOff, automatic: true, reason: reason})
}

// TurnOffConnectionAutoApply turns off, recording reason, the auto-apply
// rule of every output in the user's libraries on a server.
func (t *Tenant) TurnOffConnectionAutoApply(ctx context.Context, connectionID, reason string) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		return turnOffConnectionAutoApply(ctx, q, t, connectionID, reason)
	})
}

func turnOffConnectionAutoApply(ctx context.Context, q *db.Queries, t *Tenant, connectionID, reason string) error {
	ids, err := q.TurnOffConnectionAutoApply(ctx, db.TurnOffConnectionAutoApplyParams{
		Reason: nullString(reason), Now: t.nullNow(), UserID: t.userID, ConnectionID: connectionID,
	})
	if err != nil {
		return fmt.Errorf("turn off auto-apply on a server: %w", err)
	}
	for _, id := range ids {
		if err := t.record(ctx, q, id, change{kind: ActivityAutoApplyOff, automatic: true, reason: reason}); err != nil {
			return err
		}
	}
	return nil
}
