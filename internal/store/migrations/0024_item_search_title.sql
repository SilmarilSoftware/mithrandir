-- library_items.search_title is the title folded for search: Unicode case
-- folded, accents stripped, punctuation turned to spaces and spaces collapsed
-- (store.searchKey). SQL cannot fold Unicode, so existing rows start NULL and
-- Store.Migrate fills them in Go straight after this runs; every sync keeps
-- the column current from then on.

-- +goose Up
ALTER TABLE library_items ADD COLUMN search_title TEXT;

-- +goose Down
ALTER TABLE library_items DROP COLUMN search_title;
