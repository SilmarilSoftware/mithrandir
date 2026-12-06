# 0032. Resyncs skip unchanged items

Date: 2026-12-06. Status: accepted. Change D of the scaling design Mike
approved on 2026-12-06 (issue #487).

## Context

A sync deleted and rewrote every facet and GUID row of every film it read,
whether anything had changed or not, one statement per row and 100 films a
page. A resync of 200,000 unchanged films took 5m26s, as long as the first
sync, and wrote gigabytes of write-ahead log. Most syncs are the nightly
schedule finding nothing new.

## Decision

- **Each item keeps a hash of the details it was saved with**
  (`library_items.details_hash`, migration 0046): SHA-256 of the JSON of the
  whole `store.CatalogItem` Plex sent, after a version string. Hashing the
  whole struct covers a field added later without anyone remembering to add
  it; bumping the version rewrites every item once if what is stored from
  the same details changes.
- **Per page, one query reads the stored hashes by rating key.** A live item
  with the same hash is only marked seen (`last_sync_id`), in one statement
  for the page; its rows and `updated_at` stay as they are. A new item, a
  changed one, and one coming back after it was removed are written in full.
- **Facets and GUIDs of a page are written in one statement each**, from a
  JSON array read with `json_each`, and the rows of the items being
  rewritten are deleted in one statement each. This keeps every query in
  sqlc and under the plan test, instead of building multi-row `VALUES` lists
  by hand.
- **Plex pages grow from 100 to 500 films.** Each page is still one write
  transaction, now a short one when little changed.
- The sync metric's `updated` now counts films whose details changed, not
  every film read again.

## Consequences

- Items saved before migration 0046 have no hash, so the first sync after
  the upgrade rewrites each once.
- Anything stored about an item that is not in `CatalogItem` (embeddings,
  first sync) is not part of the hash and is kept by its own rules, as
  before.
- A 500-film page holds the write lock longer than a 100-film page when
  every film changed (a first sync); it is still well under the busy
  timeout on the load test's machine.
