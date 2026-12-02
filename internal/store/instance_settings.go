package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// DefaultSyncInterval is the sync schedule's interval until an admin picks
// another in Settings > Libraries.
const DefaultSyncInterval = 6 * time.Hour

// MinSyncInterval is the shortest sync interval accepted, so the schedule
// never hammers a Plex server. 0 turns the schedule off.
const MinSyncInterval = 15 * time.Minute

// SyncInterval is how long after a server's last sync the schedule syncs it
// again, or 0 when an admin turned the schedule off.
func (s *Store) SyncInterval(ctx context.Context) (time.Duration, error) {
	secs, err := s.q.GetSyncInterval(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSyncInterval, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get sync interval: %w", err)
	}
	return time.Duration(secs) * time.Second, nil
}

// SetSyncInterval changes the sync schedule for the whole instance: 0 turns
// it off, anything else must be at least MinSyncInterval.
func (a *Admin) SetSyncInterval(ctx context.Context, d time.Duration) error {
	n, err := a.t.s.q.AdminSetSyncInterval(ctx, db.AdminSetSyncIntervalParams{
		SyncIntervalSeconds: int64(d / time.Second), Now: a.t.s.nowMillis(), AdminID: a.t.userID,
	})
	return rowsOrNotFound("set sync interval", n, err)
}

// SyncInterval reports the instance's sync schedule to an admin.
func (a *Admin) SyncInterval(ctx context.Context) (time.Duration, error) {
	return a.t.s.SyncInterval(ctx)
}
