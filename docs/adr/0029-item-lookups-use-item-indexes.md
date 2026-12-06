# 0029. Lookups by item use the item index, and a plan test enforces it

Date: 2026-12-06. Status: accepted.

## Context

The catalog is per user: `library_item_facets`, `library_item_guids` and
`library_item_embeddings` carry `user_id` next to `item_id`. Most instances
have one user, so an index that starts with `user_id` matches every row.
SQLite keeps no statistics unless `ANALYZE` runs, and statistics reload only
per connection, so it often plans `item_id IN (…) AND user_id = ?` through a
`user_id`-led index and scans every facet of the user. That made each sync
page rescan the whole catalog (PR #476) and, found by `make loadtest`, made
the browse page's directors lookup scan every director row at 50,000 films.

## Decision

- Every table that references `library_items` has an `(item_id, user_id)`
  index (migration 0042).
- Where a query filters by item and SQLite would still pick a `user_id`-led
  index, the query writes `+user_id` (SQLite's unary plus) so that index is
  not used. The tenancy filter is unchanged: the row still must match.
- `TestItemQueriesUseItemIndexes` in `internal/store/plan_test.go` plans
  every sqlc query on an empty database and fails when a query that filters
  by item searches by user alone. It binds slices as several values, because
  with one value SQLite plans `IN` as an equality and hides the scan.
- Running `ANALYZE` is not the fix, for the reload reason above.

## Consequences

A new query that looks rows up by item passes the plan test or carries
`+user_id`. Whole-library reads that are meant to scan a user's rows are on
the test's allowlist.
