package store

import (
	"context"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// PlexWebhook is the instance's Plex webhook: its sealed secret, the admin
// whose connections it syncs, and when an event last arrived.
type PlexWebhook struct {
	// UserID is the admin who last made the secret.
	UserID       string
	SecretSealed []byte
	// LastEventAt is zero until an event with the secret arrives.
	LastEventAt time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SavePlexWebhook makes the instance's webhook secret, or replaces it,
// owned by this admin. Replacing it clears when the last event arrived.
func (a *Admin) SavePlexWebhook(ctx context.Context, secretSealed []byte) error {
	n, err := a.t.s.q.AdminSavePlexWebhook(ctx, db.AdminSavePlexWebhookParams{
		AdminID: a.t.userID, SecretSealed: secretSealed, Now: a.t.s.nowMillis(),
	})
	return rowsOrNotFound("save plex webhook", n, err)
}

// PlexWebhook returns the instance's webhook, or ErrNotFound before an
// admin makes one.
func (a *Admin) PlexWebhook(ctx context.Context) (PlexWebhook, error) {
	r, err := a.t.s.q.AdminGetPlexWebhook(ctx, a.t.userID)
	if err != nil {
		return PlexWebhook{}, notFound("get plex webhook", err)
	}
	return r2webhook(db.GetPlexWebhookRow(r)), nil
}

// PlexWebhook returns the instance's webhook for the public webhook route,
// which has no session. It is ErrNotFound when there is none or the admin
// who made it is no longer an active admin, so their secret stops working.
func (s *Store) PlexWebhook(ctx context.Context) (PlexWebhook, error) {
	r, err := s.q.GetPlexWebhook(ctx)
	if err != nil {
		return PlexWebhook{}, notFound("get plex webhook", err)
	}
	return r2webhook(r), nil
}

// TouchPlexWebhook records that an event with the secret arrived now.
func (s *Store) TouchPlexWebhook(ctx context.Context) error {
	if err := s.q.TouchPlexWebhook(ctx, s.nowMillis()); err != nil {
		return fmt.Errorf("touch plex webhook: %w", err)
	}
	return nil
}

func r2webhook(r db.GetPlexWebhookRow) PlexWebhook {
	return PlexWebhook{
		UserID: r.UserID, SecretSealed: r.SecretSealed, LastEventAt: nullMillis(r.LastEventAt),
		CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
}
