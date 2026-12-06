# 0035: Browse filters genres from its index; search stays a scan

- Status: accepted
- Date: 2026-12-06
- Issue: #489 (change E of the 200k scaling design; follows ADR 0034)

## Context

After ADR 0034, at 200,000 films a browse page with a saved total took a
few milliseconds, but three cases were still slow: counting a genre
combined with another filter, or before a library's first sync ends (one
lookup of each item's genre rows, 0.8 to 1.1 s); title search (80 to
140 ms); and categorize status under load, which rebuilt its estimate from
the next batch's items on every poll. The design also planned SQLite FTS5
for search and a keyset cursor for deep pages.

## Decision

- `library_items.genre_keys` holds an item's genres in ASCII lower case
  between unit separators (migration 0049; a sync writes it with the facets,
  and the migration fills it from them). `idx_library_items_live` now holds
  it, and browse's genre filter is `instr(genre_keys, key)`, so a genre is
  filtered while the index is walked or counted. It matches as before:
  exactly, ignoring ASCII case.
- A page shorter than the limit gives the total itself (offset plus its
  items), so a search that fits on one page costs one pass, not two.
- Categorize status keeps the estimate it built, keyed by the summary's
  count time, the groups judged, the batch and the model's window; a page
  that polls reads no items until one of those changes.
- No FTS5: a trigram index was measured at 3 to 20 ms for rare words but
  about 200 ms for "the", while a pass over the covering index costs 35 to
  55 ms whatever the word, and FTS5 needs a virtual table kept in step by
  triggers. Search stays a scan.
- No keyset cursor: the browse page links numbered pages, which a cursor
  cannot jump between, and an offset walks the index without reading rows
  (24 to 33 ms at offset 180,000).

## Consequences

- At 200,000 films, in-process: a genre page 2 to 3 ms; a genre with a
  decade, collection or text 36 to 111 ms (was 0.8 to 1.1 s); a genre
  before the first sync ends 45 to 71 ms (was about 1 s); a title search 36
  to 70 ms when it fits on one page, 80 to 120 ms otherwise.
- Search time grows with the library, about 0.2 ms per thousand films a
  pass. If it needs to be faster, an inverted index is the next step.
- `genre_keys` must change with the genre facets; both are written in the
  same statement batch of a sync.
