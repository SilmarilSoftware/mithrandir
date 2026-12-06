# 0011. Vector search as an exact cosine scan in Go

Date: 2026-11-26. Status: accepted.

## Context

The spec picks `sqlite-vec` for an exact cosine scan over normal tables, with
no ANN index. It also picks the pure-Go `modernc.org/sqlite` driver with CGO
off. `sqlite-vec` is a C extension: its Go bindings load it through CGO
(`mattn/go-sqlite3`) or a WebAssembly build of SQLite (`ncruces/go-sqlite3`),
and neither works with `modernc.org/sqlite`. Libraries are small (thousands of
items), so one search reads a few megabytes of vectors at most.

## Decision

- `search_library` reads the vectors of the library's ready index with one
  scoped query (`Tenant.Embeddings`) and ranks them by exact cosine similarity
  in Go, in `internal/chat`. It is the same exact scan `sqlite-vec` would run,
  without an extension.
- Vectors stay stored as little-endian float32 blobs, the format `sqlite-vec`
  reads, so moving the scan into SQL later changes one query and no data.
- The query is embedded by the embed role's model, and the scan runs only when
  that model's fingerprint matches the ready index. Otherwise the tool says the
  index is being rebuilt.

## Consequences

The driver stays pure Go and the image needs no native extension. A search
loads every vector of the library into memory; at 10,000 items of 1,024
dimensions that is about 40 MB for the length of one call, which is acceptable
for a self-hosted home server. If libraries grow past that, revisit
`sqlite-vec` through a driver that can load it, or keep a per-library cache.

## Amendment, 2026-12-06: vectors stay in memory while chat is used (#490)

At 200,000 films one search read 200,000 vectors from the database: about
2 s and 1 GB allocated per call, with the ranking itself about 200 ms. Mike
chose exact float32 vectors, with no lossy (int8) step, since chat is the
main feature.

- `chat.Vectors` keeps a library's ready index in memory, exact float32,
  keyed by user and library and loaded through that user's tenant scope, so
  one user's search never sees vectors another loaded.
- It loads on the first `search_library` or `similar_items`, or in the
  background when the library's chat page opens (listing, opening or
  starting a conversation). Searches during a load wait for that load.
- It is reloaded when another index is published (a different ready index
  ID), and dropped once ten minutes pass with no search; a once-a-minute
  sweep frees it. The next search loads it again.
- Vectors held in memory can include items a sync removed since the index
  was published; ranking skips those and takes the next live item.
- Memory: about 1.5 KB per item at 384 dimensions, some 300 MB for
  200,000 films while chat is in use.
