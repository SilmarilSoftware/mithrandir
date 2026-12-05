-- Every table that hangs off library_items gets an index led by its foreign
-- key, (item_id, user_id). Without one, SQLite plans "item_id = ? AND
-- user_id = ?" with an index led by user_id, which on a one-user instance
-- matches every row: each sync page then rescanned the whole facet, GUID and
-- embedding tables, so a 5,000-film sync held the write lock for seconds per
-- page and other writes failed with SQLITE_BUSY. The single-column item_id
-- indexes are replaced, since the new ones serve the same lookups.

-- +goose Up
CREATE INDEX idx_library_item_facets_item ON library_item_facets (item_id, user_id);
CREATE INDEX idx_library_item_guids_item ON library_item_guids (item_id, user_id);
CREATE INDEX idx_library_item_embeddings_item ON library_item_embeddings (item_id, user_id);

DROP INDEX idx_plex_collection_items_item;
CREATE INDEX idx_plex_collection_items_item ON plex_collection_items (item_id, user_id);
DROP INDEX idx_proposal_items_item;
CREATE INDEX idx_proposal_items_item ON proposal_items (item_id, user_id);
DROP INDEX idx_plex_playlist_items_item;
CREATE INDEX idx_plex_playlist_items_item ON plex_playlist_items (item_id, user_id);
DROP INDEX idx_managed_output_items_item;
CREATE INDEX idx_managed_output_items_item ON managed_output_items (item_id, user_id);
DROP INDEX idx_managed_output_edits_item;
CREATE INDEX idx_managed_output_edits_item ON managed_output_edits (item_id, user_id);
DROP INDEX idx_output_auto_additions_item;
CREATE INDEX idx_output_auto_additions_item ON output_auto_additions (item_id, user_id);

-- +goose Down
DROP INDEX idx_output_auto_additions_item;
CREATE INDEX idx_output_auto_additions_item ON output_auto_additions (item_id);
DROP INDEX idx_managed_output_edits_item;
CREATE INDEX idx_managed_output_edits_item ON managed_output_edits (item_id);
DROP INDEX idx_managed_output_items_item;
CREATE INDEX idx_managed_output_items_item ON managed_output_items (item_id);
DROP INDEX idx_plex_playlist_items_item;
CREATE INDEX idx_plex_playlist_items_item ON plex_playlist_items (item_id);
DROP INDEX idx_proposal_items_item;
CREATE INDEX idx_proposal_items_item ON proposal_items (item_id);
DROP INDEX idx_plex_collection_items_item;
CREATE INDEX idx_plex_collection_items_item ON plex_collection_items (item_id);

DROP INDEX idx_library_item_embeddings_item;
DROP INDEX idx_library_item_guids_item;
DROP INDEX idx_library_item_facets_item;
