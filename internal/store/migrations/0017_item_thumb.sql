-- Item posters: each item keeps its Plex thumb path, such as
-- /library/metadata/100/thumb/1700000000, which the poster proxy asks Plex's
-- photo transcoder for. Empty when Plex has none.

-- +goose Up
ALTER TABLE library_items ADD COLUMN thumb TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE library_items DROP COLUMN thumb;
