# 0034: Browse reads a per-library index and saved filter counts

- Status: accepted
- Date: 2026-12-06
- Issue: #506 (part of #489, change E of the 200k scaling design)

## Context

Browsing a library (`GET /api/v1/libraries/{id}/items`) ran four queries:
a count and a page that found the items through `idx_library_items_user`,
which on a one-user instance is every item of every library, then sorted
them all by title to return 60; and the decades and genres of the whole
library, the genres by grouping every genre row. At 200,000 films the first
page took 2 to 3 s idle, a genre filter 6 to 8 s, the genre list 2 s, and
under the load test's probes 3 to 30 s, keeping 2.5 to 3 cores busy and,
because those reads always overlapped, stopping every WAL checkpoint.

## Decision

- A partial index `idx_library_items_live (user_id, library_id, title, id,
  search_title, year) WHERE deleted_at IS NULL` holds each library's live
  items in title order. A page without text walks it and stops at the page;
  a count, a decade filter or a title search reads it alone, not the rows.
  A title search picks its page's IDs from the index in a subquery and
  reads only those rows.
- `library_filters` saves, per library, the number of live items in all,
  per decade, per genre and in or out of a Plex collection.
  `FinishLibrarySync` recounts them after its transaction commits: it
  counts in a read transaction (about 3 s at 200,000 films) and replaces
  them in a short write, so writers do not wait on the count. The migration
  counts them for libraries that have finished a sync.
- Browse reads the filter lists from that table, and takes the total from
  it when the query sets at most one of decade, genre and collection and no
  text. Other queries are counted as before, on the new index.
- The genre lookups find an item's genres by the facet primary key
  (`+f.user_id`), and the collection and playlist mirrors find items by ID
  from the library's collections and playlists.

## Consequences

- At 200,000 films, in-process: first page 2.5 ms (was about 2.5 s), genre
  filter 14 ms, decade 2 ms, the filter lists 0.5 ms, Home's library counts
  30 ms. A deep page with `offset` 180,000 takes 33 to 43 ms, and a title
  search 80 to 140 ms (two passes over the index).
- During a sync the filters and single-filter totals are the last finished
  sync's; a library's first sync offers no filter chips until it ends.
- Still slow, left to #489: title search (FTS5 was tried: 3 to 20 ms for
  rare words but about 200 ms for "the", slower than the scan), deep pages
  (a keyset cursor), and counting a genre combined with another filter
  (0.8 to 1.1 s, one facet lookup per item).
