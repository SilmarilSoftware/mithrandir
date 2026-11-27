-- Playlists: a mirror of each user's own regular (not smart) Plex video
-- playlists, read by sync with the user's own server token, for adoption and
-- re-sync. A playlist is kept under each library that holds one of its
-- entries, with only the entries that are live items of that library. Plex
-- playlists can hold the same movie more than once, so an entry is named by
-- its playlistItemID. A sync stamps each playlist it sees with its job run
-- ID; playlists a finished sync did not see are removed.

-- +goose Up
CREATE TABLE plex_playlists (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    rating_key TEXT NOT NULL CHECK (rating_key <> ''),
    title TEXT NOT NULL DEFAULT '',
    last_sync_id TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    UNIQUE (library_id, rating_key),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_plex_playlists_user ON plex_playlists (user_id);

CREATE TABLE plex_playlist_items (
    playlist_id TEXT NOT NULL,
    playlist_item_id TEXT NOT NULL CHECK (playlist_item_id <> ''),
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    position INTEGER NOT NULL,
    PRIMARY KEY (playlist_id, playlist_item_id),
    FOREIGN KEY (playlist_id, user_id) REFERENCES plex_playlists (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_plex_playlist_items_item ON plex_playlist_items (item_id);

-- +goose Down
DROP TABLE plex_playlist_items;
DROP TABLE plex_playlists;
