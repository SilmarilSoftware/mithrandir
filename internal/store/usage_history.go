package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// DefaultUsageRetentionDays is how long usage history is kept until an
// admin picks otherwise in Settings › Usage.
const DefaultUsageRetentionDays = 365

// MinUsageRetentionDays is the shortest retention accepted, so a provider's
// monthly token cap always reads its whole month. 0 keeps history for good.
const MinUsageRetentionDays = 90

// What UsageReport.Plex counts in each bucket.
const (
	PlexWebhookEvents = "plex_webhook" // events Plex sent to the webhook
	PlexFilmsAdded    = "plex_added"   // films Mithrandir added to collections and playlists
	PlexFilmsRemoved  = "plex_removed" // films Mithrandir removed from them
)

// UsageRetentionDays is how many days of usage history the instance keeps,
// or 0 when it keeps all of it.
func (s *Store) UsageRetentionDays(ctx context.Context) (int, error) {
	days, err := s.q.GetUsageRetention(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultUsageRetentionDays, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get usage retention: %w", err)
	}
	return int(days), nil
}

// UsageRetentionDays reports the instance's usage retention to an admin. A
// scope whose user is no longer an admin gets ErrNotFound.
func (a *Admin) UsageRetentionDays(ctx context.Context) (int, error) {
	days, err := a.t.s.q.AdminGetUsageRetention(ctx, a.t.userID)
	if err != nil {
		return 0, notFound("usage retention", err)
	}
	if days < 0 {
		return DefaultUsageRetentionDays, nil
	}
	return int(days), nil
}

// SetUsageRetentionDays changes how long the instance keeps usage history:
// 0 keeps it for good, anything else must be at least MinUsageRetentionDays.
// The next prune deletes what is older.
func (a *Admin) SetUsageRetentionDays(ctx context.Context, days int) error {
	n, err := a.t.s.q.AdminSetUsageRetention(ctx, db.AdminSetUsageRetentionParams{
		UsageRetentionDays: int64(days), Now: a.t.s.nowMillis(), AdminID: a.t.userID,
	})
	return rowsOrNotFound("set usage retention", n, err)
}

// PruneUsage deletes the model calls, active hours, hourly counts and
// activity older than the instance's usage retention, and reports how many
// rows went.
func (s *Store) PruneUsage(ctx context.Context) (int64, error) {
	days, err := s.UsageRetentionDays(ctx)
	if err != nil || days == 0 {
		return 0, err
	}
	before := s.now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	var total int64
	err = s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		for _, del := range []struct {
			table string
			run   func(context.Context, int64) (int64, error)
		}{
			{"model calls", q.PruneAIUsage},
			{"active hours", q.PruneUserActivity},
			{"usage counts", q.PruneUsageCounts},
			{"activity", q.PruneActivity},
		} {
			n, err := del.run(ctx, before)
			if err != nil {
				return fmt.Errorf("prune %s: %w", del.table, err)
			}
			total += n
		}
		return nil
	})
	return total, err
}

// CountPlexWrites records that Mithrandir added and removed films in Plex's
// collections and playlists now. Like model calls, writes run in jobs and
// are counted for the whole instance.
func (s *Store) CountPlexWrites(ctx context.Context, added, removed int) error {
	now := s.nowMillis()
	hour := now - now%time.Hour.Milliseconds()
	for kind, n := range map[string]int{PlexFilmsAdded: added, PlexFilmsRemoved: removed} {
		if n <= 0 {
			continue
		}
		if err := s.q.CountUsage(ctx, db.CountUsageParams{Hour: hour, Kind: kind, Amount: int64(n)}); err != nil {
			return fmt.Errorf("count plex writes: %w", err)
		}
	}
	return nil
}
