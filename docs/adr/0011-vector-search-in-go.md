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
