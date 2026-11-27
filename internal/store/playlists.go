package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// CatalogPlaylist is one of the user's own Plex playlists as a sync reads
// it, with every entry, from any library.
type CatalogPlaylist struct {
	RatingKey, Title string
	Entries          []PlaylistEntry
}

// PlaylistEntry is one entry of a playlist. A playlist can hold the same
// movie twice, so PlaylistItemID, not the rating key, names the entry.
type PlaylistEntry struct {
	PlaylistItemID, RatingKey string
}

// PlexPlaylist is a stored playlist under one library. Its Entries hold
// only entries that are live items of that library, in Plex's order.
type PlexPlaylist struct {
	ID, LibraryID string
	CatalogPlaylist
}

// SaveLibraryPlaylists records what the sync syncID read of the user's
// playlists for one library, in one transaction, and removes the library's
// playlists the sync did not see. A playlist is kept under the library when
// one of its entries is a live item of it; an empty playlist the library
// already holds stays, so emptying a playlist in Plex does not lose it. A
// foreign library is ErrNotFound.
func (t *Tenant) SaveLibraryPlaylists(ctx context.Context, libraryID, syncID string, pls []CatalogPlaylist) error {
	if _, err := t.Library(ctx, libraryID); err != nil {
		return err
	}
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		for _, p := range pls {
			if err := t.savePlaylist(ctx, q, libraryID, syncID, p); err != nil {
				return err
			}
		}
		if _, err := q.DeleteUnseenPlaylists(ctx, db.DeleteUnseenPlaylistsParams{LibraryID: libraryID, UserID: t.userID, SyncID: syncID}); err != nil {
			return fmt.Errorf("delete unseen playlists: %w", err)
		}
		return nil
	})
}

func (t *Tenant) savePlaylist(ctx context.Context, q *db.Queries, libraryID, syncID string, p CatalogPlaylist) error {
	if len(p.Entries) == 0 {
		id, err := q.TouchPlexPlaylist(ctx, db.TouchPlexPlaylistParams{
			Title: p.Title, SyncID: syncID, Now: t.s.nowMillis(), LibraryID: libraryID, RatingKey: p.RatingKey, UserID: t.userID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return nil // Not in this library before, and nothing puts it there now.
		}
		if err != nil {
			return fmt.Errorf("save plex playlist: %w", err)
		}
		return t.clearPlaylist(ctx, q, id)
	}
	id, err := q.UpsertPlexPlaylist(ctx, db.UpsertPlexPlaylistParams{
		ID: t.s.newID(), RatingKey: p.RatingKey, Title: p.Title, SyncID: syncID,
		Now: t.s.nowMillis(), LibraryID: libraryID, UserID: t.userID,
	})
	if err != nil {
		return notFound("save plex playlist", err)
	}
	if err := t.clearPlaylist(ctx, q, id); err != nil {
		return err
	}
	var kept int64
	for i, e := range p.Entries {
		n, err := q.InsertPlaylistItem(ctx, db.InsertPlaylistItemParams{
			PlaylistID: id, PlaylistItemID: e.PlaylistItemID, Position: int64(i),
			LibraryID: libraryID, RatingKey: e.RatingKey, UserID: t.userID,
		})
		if err != nil {
			return fmt.Errorf("save playlist item: %w", err)
		}
		kept += n
	}
	if kept == 0 {
		// Every entry is in another library.
		if err := q.DeletePlexPlaylist(ctx, db.DeletePlexPlaylistParams{ID: id, UserID: t.userID}); err != nil {
			return fmt.Errorf("drop plex playlist: %w", err)
		}
	}
	return nil
}

func (t *Tenant) clearPlaylist(ctx context.Context, q *db.Queries, playlistID string) error {
	if err := q.DeletePlaylistItems(ctx, db.DeletePlaylistItemsParams{PlaylistID: playlistID, UserID: t.userID}); err != nil {
		return fmt.Errorf("clear playlist items: %w", err)
	}
	return nil
}

// PlexPlaylists lists the user's own playlists under a library by title,
// with their entries. A foreign or gone library has none.
func (t *Tenant) PlexPlaylists(ctx context.Context, libraryID string) ([]PlexPlaylist, error) {
	rows, err := t.s.q.ListPlexPlaylists(ctx, db.ListPlexPlaylistsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list plex playlists: %w", err)
	}
	entries, err := t.playlistEntries(ctx, libraryID, "")
	if err != nil {
		return nil, err
	}
	out := make([]PlexPlaylist, 0, len(rows))
	for _, r := range rows {
		out = append(out, playlistFromRow(r, entries[r.ID]))
	}
	return out, nil
}

// PlexPlaylist returns one of the user's own playlists with its entries.
// Another user's playlist, or one under a gone library, is ErrNotFound.
func (t *Tenant) PlexPlaylist(ctx context.Context, id string) (PlexPlaylist, error) {
	r, err := t.s.q.GetPlexPlaylist(ctx, db.GetPlexPlaylistParams{ID: id, UserID: t.userID})
	if err != nil {
		return PlexPlaylist{}, notFound("get plex playlist", err)
	}
	entries, err := t.playlistEntries(ctx, r.LibraryID, r.ID)
	if err != nil {
		return PlexPlaylist{}, err
	}
	return playlistFromRow(r, entries[r.ID]), nil
}

func (t *Tenant) playlistEntries(ctx context.Context, libraryID, playlistID string) (map[string][]PlaylistEntry, error) {
	rows, err := t.s.q.ListPlaylistEntries(ctx, db.ListPlaylistEntriesParams{LibraryID: libraryID, UserID: t.userID, PlaylistID: playlistID})
	if err != nil {
		return nil, fmt.Errorf("list playlist entries: %w", err)
	}
	out := map[string][]PlaylistEntry{}
	for _, r := range rows {
		out[r.PlaylistID] = append(out[r.PlaylistID], PlaylistEntry{PlaylistItemID: r.PlaylistItemID, RatingKey: r.RatingKey})
	}
	return out, nil
}

func playlistFromRow(r db.PlexPlaylist, entries []PlaylistEntry) PlexPlaylist {
	return PlexPlaylist{ID: r.ID, LibraryID: r.LibraryID, CatalogPlaylist: CatalogPlaylist{
		RatingKey: r.RatingKey, Title: r.Title, Entries: entries,
	}}
}
