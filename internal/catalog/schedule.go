package catalog

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// DueSyncs returns the connections the schedule syncs now: each with no
// sync queued or running whose last sync finished at least interval before
// now, or that has never finished one. An interval of 0 turns the schedule
// off, so nothing is due.
func DueSyncs(conns []store.ConnectionSync, now time.Time, interval time.Duration) []store.ConnectionSync {
	if interval <= 0 {
		return nil
	}
	var due []store.ConnectionSync
	for _, c := range conns {
		if c.Active || (!c.LastFinished.IsZero() && now.Sub(c.LastFinished) < interval) {
			continue
		}
		due = append(due, c)
	}
	return due
}

// NextSync is when the schedule next syncs a connection whose last sync
// finished at lastFinished, or zero when the schedule is off or no sync has
// finished.
func NextSync(lastFinished time.Time, interval time.Duration) time.Time {
	if interval <= 0 || lastFinished.IsZero() {
		return time.Time{}
	}
	return lastFinished.Add(interval)
}

// Schedule queues a sync of every connection on the interval an admin
// picked in Settings > Libraries. The same job runs as for the Sync button;
// only its run records that the schedule queued it.
type Schedule struct {
	Store   *store.Store
	Catalog *Service
	Clock   func() time.Time
	Logger  *slog.Logger
}

// Tick queues a scheduled sync of every due connection and returns how many
// it queued. It reads the interval each time, so a change applies without a
// restart. A connection that cannot be queued is logged and skipped, so it
// does not hold up the others.
func (s *Schedule) Tick(ctx context.Context) (int, error) {
	interval, err := s.Store.SyncInterval(ctx)
	if err != nil {
		return 0, fmt.Errorf("sync schedule: %w", err)
	}
	if interval <= 0 {
		return 0, nil
	}
	conns, err := s.Store.ConnectionSyncs(ctx, SyncJobType)
	if err != nil {
		return 0, fmt.Errorf("sync schedule: %w", err)
	}
	queued := 0
	for _, c := range DueSyncs(conns, s.Clock(), interval) {
		tn, err := s.Store.Tenant(ctx, c.UserID)
		if err == nil {
			var started bool
			if _, started, err = s.Catalog.StartScheduledSync(ctx, tn, c.ConnectionID); started {
				queued++
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return queued, ctx.Err()
			}
			s.Logger.ErrorContext(ctx, "queue scheduled sync", "connection_id", c.ConnectionID, "err", err)
		}
	}
	if queued > 0 {
		s.Logger.InfoContext(ctx, "queued scheduled syncs", "count", queued)
	}
	return queued, nil
}
