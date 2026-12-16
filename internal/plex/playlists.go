package plex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The playlist calls read and change the video playlists of the account
// whose token the client holds. Plex keeps playlists per account, so a shared
// user's client sees and changes only that user's own. Callers must have
// the person's approval before a write.
//
// The calls follow the Playlist and Library Playlists operations of the PMS
// API reference (operation IDs on each method), checked on 2026-11-27
// against a copy of its OpenAPI document (info.version 1.1.1) and against
// python-plexapi, which makes the same calls. The reference lists only uri
// and playQueueID for createPlaylist; title, type and smart=0 are what
// python-plexapi sends and Plex Web uses.

// Playlist is one of the account's video playlists. A smart playlist's
// items come from rules and cannot be added or removed. AddedAt is zero
// when Plex does not say when it was made.
type Playlist struct {
	RatingKey string
	Title     string
	Smart     bool
	LeafCount int
	AddedAt   time.Time
}

// PlaylistItem is one entry in a playlist. Item is the library item it
// plays: the movie, or the show an episode is from, with only its rating
// key and title. A playlist can hold the same movie twice, and a show once
// for each episode, so PlaylistItemID, not the item's rating key, names
// the entry to remove.
type PlaylistItem struct {
	PlaylistItemID string
	Item           Movie
}

// ErrNotPlaylist means a key passed to DeletePlaylist names something other
// than a playlist.
var ErrNotPlaylist = errors.New("plex: not a playlist")

// playlistEntry is the library item a playlist entry plays: the entry
// itself, or for an episode, its show.
func (m metadataJSON) playlistEntry() Movie {
	if m.Type == "episode" {
		return Movie{RatingKey: m.GrandparentRatingKey, Title: m.GrandparentTitle}
	}
	return m.movie()
}

func (m metadataJSON) playlist() Playlist {
	return Playlist{RatingKey: m.RatingKey, Title: m.Title, Smart: bool(m.Smart), LeafCount: m.LeafCount, AddedAt: m.addedAt()}
}

// Playlists lists the account's video playlists. Operation listPlaylists:
// GET /playlists?playlistType=video.
func (c *PMSClient) Playlists(ctx context.Context) ([]Playlist, error) {
	out, err := c.get(ctx, "playlists", "/playlists", url.Values{"playlistType": {"video"}})
	if err != nil {
		return nil, err
	}
	pls := make([]Playlist, 0, len(out.MediaContainer.Metadata))
	for _, m := range out.MediaContainer.Metadata {
		if m.Type == "playlist" && numericKey(m.RatingKey) {
			pls = append(pls, m.playlist())
		}
	}
	return pls, nil
}

// PlaylistItems lists a playlist's entries in order. Another account's
// playlist is ErrNotFound. Operation getPlaylistItems:
// GET /playlists/{playlistId}/items.
func (c *PMSClient) PlaylistItems(ctx context.Context, playlistKey string) ([]PlaylistItem, error) {
	const op = "playlist items"
	path, err := keyPath(op, "/playlists/", playlistKey, "/items")
	if err != nil {
		return nil, err
	}
	out, err := c.get(ctx, op, path, nil)
	if err != nil {
		return nil, err
	}
	items := make([]PlaylistItem, 0, len(out.MediaContainer.Metadata))
	for _, m := range out.MediaContainer.Metadata {
		if m.PlaylistItemID <= 0 {
			return nil, fmt.Errorf("plex %s: entry %q has no playlistItemID", op, m.RatingKey)
		}
		items = append(items, PlaylistItem{PlaylistItemID: strconv.FormatInt(m.PlaylistItemID, 10), Item: m.playlistEntry()})
	}
	return items, nil
}

// CreatePlaylist creates a regular (not smart) video playlist with the
// given items, in order, and returns it. A show puts every one of its
// episodes in, in order, as Plex does with any item that has episodes.
// Operation createPlaylist:
// POST /playlists?type=video&title=&smart=0&uri=.
func (c *PMSClient) CreatePlaylist(ctx context.Context, title string, ratingKeys []string) (Playlist, error) {
	const op = "create playlist"
	if strings.TrimSpace(title) == "" {
		return Playlist{}, fmt.Errorf("plex %s: empty title", op)
	}
	uri, err := c.itemsURI(ctx, op, ratingKeys)
	if err != nil {
		return Playlist{}, err
	}
	q := url.Values{"type": {"video"}, "title": {title}, "smart": {"0"}, "uri": {uri}}
	var out containerJSON
	if err := c.write(ctx, op, http.MethodPost, "/playlists", q, &out); err != nil {
		return Playlist{}, err
	}
	for _, m := range out.MediaContainer.Metadata {
		if m.Type == "playlist" && numericKey(m.RatingKey) {
			return m.playlist(), nil
		}
	}
	return Playlist{}, fmt.Errorf("plex %s: answer has no playlist", op)
}

// AddToPlaylist appends items to a regular playlist, a show as all its
// episodes. An item already in it is added again, as Plex does. Operation
// addPlaylistItems:
// PUT /playlists/{playlistId}/items?uri=.
func (c *PMSClient) AddToPlaylist(ctx context.Context, playlistKey string, ratingKeys []string) error {
	const op = "add to playlist"
	path, err := keyPath(op, "/playlists/", playlistKey, "/items")
	if err != nil {
		return err
	}
	uri, err := c.itemsURI(ctx, op, ratingKeys)
	if err != nil {
		return err
	}
	return c.write(ctx, op, http.MethodPut, path, url.Values{"uri": {uri}}, nil)
}

// RemoveFromPlaylist removes one entry, named by its PlaylistItemID, from a
// regular playlist. Operation deletePlaylistItem:
// DELETE /playlists/{playlistId}/items/{playlistItemId}. The reference
// calls the last segment generatorId; for a regular playlist it is the
// entry's playlistItemID, as python-plexapi sends.
func (c *PMSClient) RemoveFromPlaylist(ctx context.Context, playlistKey, playlistItemID string) error {
	const op = "remove from playlist"
	path, err := keyPath(op, "/playlists/", playlistKey, "/items/")
	if err != nil {
		return err
	}
	if path, err = keyPath(op, path, playlistItemID, ""); err != nil {
		return err
	}
	return c.write(ctx, op, http.MethodDelete, path, nil, nil)
}

// DeletePlaylist deletes a playlist; the items in it are untouched. The
// playlist is read first (operation getPlaylist, GET /playlists/{playlistId})
// and anything but a playlist is refused with ErrNotPlaylist. Operation
// deletePlaylist: DELETE /playlists/{playlistId}.
func (c *PMSClient) DeletePlaylist(ctx context.Context, playlistKey string) error {
	const op = "delete playlist"
	path, err := keyPath(op, "/playlists/", playlistKey, "")
	if err != nil {
		return err
	}
	out, err := c.get(ctx, op, path, nil)
	if err != nil {
		return err
	}
	md := out.MediaContainer.Metadata
	if len(md) != 1 || md[0].Type != "playlist" || md[0].RatingKey != playlistKey {
		return fmt.Errorf("plex %s: %s: %w", op, playlistKey, ErrNotPlaylist)
	}
	return c.write(ctx, op, http.MethodDelete, path, nil, nil)
}
