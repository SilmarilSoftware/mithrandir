package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// PlexRole is what Plex reports the user may do on a server.
type PlexRole string

// Plex roles. An owner manages collections; a shared user manages their own
// playlists.
const (
	PlexRoleOwner  PlexRole = "owner"
	PlexRoleShared PlexRole = "shared"
)

// Endpoint kinds, in the order a connection prefers them.
const (
	EndpointLocal  = "local"
	EndpointRemote = "remote"
	EndpointRelay  = "relay"
)

// PlexConnection is a user's verified link to one Plex Media Server.
// ServerTokenSealed is sealed with associated data bound to ID.
type PlexConnection struct {
	ID                string
	MachineIdentifier string
	Name              string
	Role              PlexRole
	BaseURL           string
	EndpointKind      string
	ServerTokenSealed []byte
	VerifiedAt        time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// SavePlexConnection creates the user's connection to a server, or replaces
// it when one with the same ID exists. c.ID is required: the caller seals the
// server token against it, so a reconnect passes the existing row's ID. A
// different ID for an already connected server is ErrNotFound. Saving a role
// other than owner turns off the auto-apply rules on the server's outputs,
// for AutoApplyOffLostAccess.
func (t *Tenant) SavePlexConnection(ctx context.Context, c PlexConnection) (PlexConnection, error) {
	if c.ID == "" {
		return PlexConnection{}, errors.New("save plex connection: ID is required")
	}
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.UpsertPlexConnection(ctx, db.UpsertPlexConnectionParams{
			ID: c.ID, MachineIdentifier: c.MachineIdentifier, Name: c.Name, Role: string(c.Role),
			BaseUrl: c.BaseURL, EndpointKind: c.EndpointKind, ServerTokenSealed: c.ServerTokenSealed,
			VerifiedAt: c.VerifiedAt.UnixMilli(), Now: t.s.nowMillis(), UserID: t.userID,
		})
		if err := rowsOrNotFound("save plex connection", n, err); err != nil {
			return err
		}
		if c.Role == PlexRoleOwner {
			return nil
		}
		return turnOffConnectionAutoApply(ctx, q, t, c.ID, AutoApplyOffLostAccess)
	})
	if err != nil {
		return PlexConnection{}, err
	}
	return t.PlexConnection(ctx, c.ID)
}

// DisconnectPlexConnection deletes the user's connection to a server and
// everything Mithrandir keeps for it: its libraries and their films,
// indexes, proposals, chats, managed outputs and the collections and
// playlists it recorded. Plex is not touched. Other users' connections to
// the same server are their own and stay; shared details rows no item
// links to any more are cleaned up after. Items go first, a batch per
// transaction, so a large library does not hold up every other write; a
// sync that adds items meanwhile only adds rows the last step deletes. A
// connection the user does not have is ErrNotFound.
func (t *Tenant) DisconnectPlexConnection(ctx context.Context, id string) error {
	if _, err := t.PlexConnection(ctx, id); err != nil {
		return err
	}
	for {
		var n int64
		err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) (err error) {
			n, err = q.DeleteConnectionItems(ctx, db.DeleteConnectionItemsParams{
				ConnectionID: id, UserID: t.userID, Lim: int64(t.s.unlinkedBatch),
			})
			return err
		})
		if err != nil {
			return fmt.Errorf("delete connection items: %w", err)
		}
		if n < int64(t.s.unlinkedBatch) {
			break
		}
	}
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.DeletePlexConnection(ctx, db.DeletePlexConnectionParams{ID: id, UserID: t.userID})
		return rowsOrNotFound("delete plex connection", n, err)
	})
	if err != nil {
		return err
	}
	return t.s.dropUnlinkedItemDetails(ctx)
}

// PlexConnection returns one of the user's connections.
func (t *Tenant) PlexConnection(ctx context.Context, id string) (PlexConnection, error) {
	row, err := t.s.q.GetPlexConnection(ctx, db.GetPlexConnectionParams{ID: id, UserID: t.userID})
	if err != nil {
		return PlexConnection{}, notFound("plex connection", err)
	}
	return plexConnectionFromRow(row), nil
}

// PlexConnectionByMachine returns the user's connection to the server with
// that machine identifier.
func (t *Tenant) PlexConnectionByMachine(ctx context.Context, machineIdentifier string) (PlexConnection, error) {
	row, err := t.s.q.GetPlexConnectionByMachine(ctx, db.GetPlexConnectionByMachineParams{
		MachineIdentifier: machineIdentifier, UserID: t.userID,
	})
	if err != nil {
		return PlexConnection{}, notFound("plex connection", err)
	}
	return plexConnectionFromRow(row), nil
}

// PlexConnections lists the user's connections by server name.
func (t *Tenant) PlexConnections(ctx context.Context) ([]PlexConnection, error) {
	rows, err := t.s.q.ListPlexConnections(ctx, t.userID)
	if err != nil {
		return nil, notFound("plex connections", err)
	}
	out := make([]PlexConnection, 0, len(rows))
	for _, r := range rows {
		out = append(out, plexConnectionFromRow(r))
	}
	return out, nil
}

func plexConnectionFromRow(r db.PlexConnection) PlexConnection {
	return PlexConnection{
		ID: r.ID, MachineIdentifier: r.MachineIdentifier, Name: r.Name, Role: PlexRole(r.Role),
		BaseURL: r.BaseUrl, EndpointKind: r.EndpointKind, ServerTokenSealed: r.ServerTokenSealed,
		VerifiedAt: fromMillis(r.VerifiedAt), CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
}
