# 0037: Users on one server share item details by content, not a catalog by access

- Status: accepted (Mike, 2026-12-06)
- Date: 2026-12-06
- Issue: #492 (change H of the 200k scaling design)

## Context

Every library, item, facet, GUID and vector row belongs to one user. A second
user who connects the same Plex server syncs and embeds a second full copy.
At 200,000 films one copy is 1.7 GB and close to two hours of builtin
embedding:

| Rows of one user at 200,000 films | MB with indexes | Share |
| --- | --: | --: |
| `library_item_facets` | 895 | 52% |
| `library_item_embeddings` | 444 | 26% |
| `library_items` | 262 | 15% |
| `library_item_guids` | 125 | 7% |

The design Mike approved keyed the catalog by server section and let users
reach it through an access table ("user may read section"). Writing it up
found two facts that make that shape unsafe:

1. **Plex hides single films per user.** A server owner can share a library
   with a restriction: only or never certain labels or content ratings, and
   managed users get restriction profiles
   ([Plex: Restricting the shares](https://support.plex.tv/articles/204232573-restricting-the-shares/)).
   Plex applies it on the server, so only a listing made with the user's own
   token says which films that user may see. A catalog filled by one user's
   sync and opened to everyone with access to the section would show a
   restricted user the films Plex hides from them. Today this cannot
   happen, because each user's rows come from their own token.
2. **A shared catalog keyed by server trusts the server's identity.** A
   catalog keyed by machine identifier is only as safe as the proof that two
   connections reach the same server. Today a user who gets a connection
   under another server's identifier gains nothing, because they only ever
   read their own rows.

Closing the first with per-item access rows, and the second with a stronger
identity proof, would rewrite the tenancy filter of every catalog query,
change every item and library ID users hold (proposals, verdicts and chat
store item IDs, some inside JSON), and still leave each user's sync listing
the whole section, since nothing else tells Mithrandir what Plex shows them.

## Decision

Keep every user's libraries and items their own, as now, and share only the
heavy rows under them, by content.

- **What stays per user.** `libraries`, `library_items` (title, year,
  summary, poster path, rating key, sync marks, the browse index of ADR
  0034 and 0035), the collection and playlist mirrors, the saved filter
  counts, and everything a user makes: proposals, verdicts, outputs, chat.
  Their IDs do not change. Each user's sync still lists each section with
  that user's own token, so a user's items are exactly what Plex shows
  them, as of their last sync, as now.
- **What is shared.** A new `item_details` row stands for one exact set of
  an item's shared details. Its key is the shared hash: SHA-256 over every
  field a sync reads for the item (Plex GUID, media type, title, year,
  summary, cast, crew, genres, studio, labels, external IDs) except the
  rating key, the poster path and the runtime. Those three belong to one
  server, are not what facets, GUIDs or vectors are made from, and stay on
  the user's own item row, so a refreshed poster in Plex moves nothing
  shared. (The details hash of ADR 0032 still covers every field and still
  decides whether a sync writes the item row.) Facets, GUIDs and vectors
  hang off `item_details` and are stored once. `library_items.details_id`
  points at it. Facets and GUIDs are keyed by the details row and kept
  without an index by value: every query that filters or counts by a facet
  starts from the user's items, so no such index would be used.
- **How a user reaches a shared row.** Only through their own item row. A
  sync links an item to the `item_details` row whose hash equals the hash of
  what that user's own listing returned, and creates the row, with its
  facets and GUIDs, when there is none. So a user can reach shared rows only
  for details they fetched from Plex themselves; a film Plex hides from them
  has no item row and so no path to anything shared. Two users on one
  server see the same details for the same film, so they link to the same
  row; nothing depends on who owns the server, which sections are shared,
  which restrictions apply, or whether two connections are the same server.
- **Shared rows never change.** A details row and its facets and GUIDs are
  written once and never updated. When a film's details change in Plex, the
  next sync that sees it links that user's item to a new details row; other
  users move at their own next sync. No user's sync can change what another
  user reads.
- **Vectors.** A vector belongs to a details row and an embed model
  fingerprint, and is written once. An index job stays a user's job over
  that user's live items: it embeds only items whose details row has no
  vector for the fingerprint, so the second user's index of the same
  library embeds nothing. Each library keeps its own index row (ready or
  building, counts). The format of the search document is part of the
  fingerprint, since a vector is no longer checked against its document's
  hash on every run.
- **What search reads.** Once a library has a ready index for the model,
  search reads the vector of each live item's details row. When a sync
  links an item to new details and the earlier ones have a vector,
  `library_items.indexed_details_id` keeps the earlier row and search reads
  that one instead, until an index with a vector for the new details is
  published, which clears it. So an item whose details changed stays
  searchable by its old vector until it is embedded again, as before this
  change, and a first index writes no item rows: the column is empty except
  for items waiting for an index run. When the details changed but the
  search document did not (the vector keeps the hash of the document it was
  made from), the index run copies the item's old vector to its new details
  row instead of embedding. The copy is read through the user's own item.
  Chat's loaded vectors still change only when an index is published.
- **Clean-up.** The only statements that touch shared rows without a user
  are deletes of rows nothing uses: details rows no item links to or is
  searched by (after a sync ends and after an index is published, a few
  thousand rows per transaction so other writes get a turn), and, after a
  library changed its embed model, vectors of fingerprints that no index
  of a library holding an item of those details is for.
- **The rule, tested.** Non-negotiable 2 stays as written. Added to it: a
  query may read `item_details` and its child tables only by joining from
  `library_items` rows filtered by the tenant's `user_id`. A test over
  every sqlc query fails on one that does not (next to the plan test of
  ADR 0029). Its allowlist is the sync's lookup and insert of a details
  row by hash, which returns only the row's ID, its insert of the facets
  and GUIDs of the rows it just added, and the clean-up deletes.
- **Existing data.** SQL cannot compute the hash, so the first migration
  gives every stored item a details row of its own, and the migrations that
  move vectors, then facets and GUIDs, hang each item's rows off its details
  row and drop the per-user tables. The first sync after the upgrade writes
  every item once (the details hash version changes), links it to the row
  of its real hash, and the migration's rows are cleaned up. No item or
  library ID changes and no stored JSON is rewritten. Down copies the shared
  rows back to every item that links to them. Both directions are tested on
  a populated database with two users on one server.

### What this gives

For each further user of the same server at 200,000 films: about 0.26 GB
instead of 1.7 GB (85% less), 200,000 rows instead of 3.4 million, and no
embedding. Their first sync writes item rows only. The implementation pull
requests measure it with a second user in `make loadtest`.

### What it does not do

- A section is still listed once per user's sync. Since ADR 0032 a resync
  with no changes takes 11 s at 200,000 films, and only the user's token
  can say what Plex lets them see.
- Each user keeps their own item rows (15% of today's bytes). Moving the
  summary to the shared row would save about a third of that and can follow
  if it proves worth it.
- Chat's in-memory vectors (ADR 0011) stay per user and library: about
  300 MB for each user chatting with a 200,000-film library, dropped after
  10 idle minutes.

## Alternatives

- **A catalog per server section with an access table** (the issue as
  written). Shows restricted users hidden films unless access is per item,
  and then needs per-item access rows, new item IDs for everyone but one
  user, rewritten stored JSON, a server identity proof, and a new tenancy
  filter in every catalog query. It would save the remaining 15% of bytes
  and the per-user item writes.
- **Share only vectors, looked up by document hash.** Removes the embedding
  time but keeps 74% of the bytes, and needs a lookup that is not scoped to
  a user.
- **Ask plex.tv, with the owner's token, which shares are restricted.**
  Works only when the server's owner uses this Mithrandir, reads one user's
  access with another user's token, and is stale between checks.

## Consequences

- The tenancy scope keeps its mechanism: every query still starts from the
  user's own rows. The new surface is the shared tables, guarded by the
  join rule and its test.
- A user can learn nothing from a shared row they do not already have,
  except, in principle, that someone else on the instance has a film with
  exactly the same details (through how long a sync or index takes).
- Tenancy tests gain a restricted member: fakeplex hides films with a
  given label from one member, and that member gets 404 for those films
  and never finds them in browse, search or chat, though another user's
  sync stored their details.
- Readers of facets, GUIDs and vectors join through `library_items`, so
  their queries change, and the plan test of ADR 0029 covers the new
  tables.
- The work lands as three pull requests under #492's limits: vectors;
  facets and GUIDs; clean-up, the restricted-member tests and the numbers.
