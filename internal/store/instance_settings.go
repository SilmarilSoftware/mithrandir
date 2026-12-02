package store

import (
	"context"
	"database/sql"
	"encoding/json"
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

// MetricsSettings say whether /metrics is served and which bearer token it
// requires.
type MetricsSettings struct {
	// Enabled serves /metrics. Off until an admin turns it on.
	Enabled bool
	// TokenHash is the SHA-256 of the bearer token /metrics requires, or
	// nil when there is none and only loopback and the trusted proxies may
	// scrape. The token itself is never stored.
	TokenHash []byte
}

// MetricsSettings reads the instance's metrics settings: off with no token
// until an admin changes them.
func (s *Store) MetricsSettings(ctx context.Context) (MetricsSettings, error) {
	row, err := s.q.GetMetricsSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return MetricsSettings{}, nil
	}
	if err != nil {
		return MetricsSettings{}, fmt.Errorf("get metrics settings: %w", err)
	}
	return MetricsSettings{Enabled: row.MetricsEnabled != 0, TokenHash: row.MetricsTokenHash}, nil
}

// MetricsSettings reports the instance's metrics settings to an admin.
func (a *Admin) MetricsSettings(ctx context.Context) (MetricsSettings, error) {
	return a.t.s.MetricsSettings(ctx)
}

// SetMetricsEnabled turns /metrics on or off for the whole instance.
func (a *Admin) SetMetricsEnabled(ctx context.Context, on bool) error {
	var v int64
	if on {
		v = 1
	}
	n, err := a.t.s.q.AdminSetMetricsEnabled(ctx, db.AdminSetMetricsEnabledParams{
		MetricsEnabled: v, Now: a.t.s.nowMillis(), AdminID: a.t.userID,
	})
	return rowsOrNotFound("set metrics enabled", n, err)
}

// SetMetricsTokenHash replaces the SHA-256 of the token /metrics requires;
// nil removes the token.
func (a *Admin) SetMetricsTokenHash(ctx context.Context, hash []byte) error {
	n, err := a.t.s.q.AdminSetMetricsTokenHash(ctx, db.AdminSetMetricsTokenHashParams{
		MetricsTokenHash: hash, Now: a.t.s.nowMillis(), AdminID: a.t.userID,
	})
	return rowsOrNotFound("set metrics token", n, err)
}

// TrustedProxies are the reverse proxies, IP addresses and CIDRs, whose
// X-Forwarded-For names the client: none until an admin adds some in
// Settings > Network.
func (s *Store) TrustedProxies(ctx context.Context) ([]string, error) {
	raw, err := s.q.GetTrustedProxies(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get trusted proxies: %w", err)
	}
	list := []string{}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("decode trusted proxies: %w", err)
	}
	return list, nil
}

// TrustedProxies reports the stored trusted proxies to an admin.
func (a *Admin) TrustedProxies(ctx context.Context) ([]string, error) {
	return a.t.s.TrustedProxies(ctx)
}

// SetTrustedProxies replaces the instance's trusted proxies. The caller has
// checked each is an IP address or CIDR.
func (a *Admin) SetTrustedProxies(ctx context.Context, list []string) error {
	if list == nil {
		list = []string{}
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return fmt.Errorf("encode trusted proxies: %w", err)
	}
	n, err := a.t.s.q.AdminSetTrustedProxies(ctx, db.AdminSetTrustedProxiesParams{
		TrustedProxies: string(raw), Now: a.t.s.nowMillis(), AdminID: a.t.userID,
	})
	return rowsOrNotFound("set trusted proxies", n, err)
}
