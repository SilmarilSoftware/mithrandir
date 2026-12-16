-- library_items.season_count and episode_count count a show's seasons and
-- episodes as Plex reports them, or 0 for a film. Like the runtime, they
-- stay on the user's own item row, out of the shared details and the
-- search document, so a new episode rewrites one row and re-embeds nothing.

-- +goose Up
ALTER TABLE library_items ADD COLUMN season_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE library_items ADD COLUMN episode_count INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE library_items DROP COLUMN episode_count;
ALTER TABLE library_items DROP COLUMN season_count;
