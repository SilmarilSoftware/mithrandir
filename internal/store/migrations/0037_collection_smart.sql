-- plex_collections.smart is 1 for a smart Plex collection, whose films come
-- from rules, so Mithrandir cannot manage it: it is never adoptable.
-- Collections mirrored before this read as regular (0) until the next sync.

-- +goose Up
ALTER TABLE plex_collections ADD COLUMN smart INTEGER NOT NULL DEFAULT 0 CHECK (smart IN (0, 1));

-- +goose Down
ALTER TABLE plex_collections DROP COLUMN smart;
