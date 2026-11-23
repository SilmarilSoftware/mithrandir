package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// AppSettings are the instance-wide settings, kept in a single row.
type AppSettings struct {
	// PlexClientIdentifier is the stable X-Plex-Client-Identifier.
	PlexClientIdentifier string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// AppSettings returns the settings row, or ErrNotFound before the first save.
func (s *Store) AppSettings(ctx context.Context) (AppSettings, error) {
	row, err := s.q.GetAppSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return AppSettings{}, ErrNotFound
	}
	if err != nil {
		return AppSettings{}, fmt.Errorf("get app settings: %w", err)
	}
	return AppSettings{
		PlexClientIdentifier: row.PlexClientIdentifier,
		CreatedAt:            fromMillis(row.CreatedAt),
		UpdatedAt:            fromMillis(row.UpdatedAt),
	}, nil
}

// SaveAppSettings creates or updates the settings row. CreatedAt and
// UpdatedAt in the argument are ignored; the store's clock sets them.
func (s *Store) SaveAppSettings(ctx context.Context, a AppSettings) error {
	err := s.q.UpsertAppSettings(ctx, db.UpsertAppSettingsParams{
		PlexClientIdentifier: a.PlexClientIdentifier,
		Now:                  s.now().UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("save app settings: %w", err)
	}
	return nil
}
