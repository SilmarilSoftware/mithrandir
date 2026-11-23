# 0003. Go 1.27 and developer tools pinned in go.mod

Date: 2026-11-23. Status: accepted.

## Context

The spec pins sqlc, goose and the linters with Go's `tool` directive but does
not name a Go version. The current releases of sqlc (v1.31.1) and goose
(v3.30.1) need Go 1.26 or later, while `go.mod` said 1.24. The Docker build
image was already on Go 1.27.

## Decision

`go.mod` sets `go 1.27.0` and `toolchain go1.27.4`, matching the Docker build
image. sqlc, goose and golangci-lint are `tool` dependencies and run through
`go tool`. golangci-lint moves from v2.5.0 to v2.15.0, the current release,
so it supports the Go version it lints; the lint rules are unchanged. CI's lint job runs
`make lint` instead of the golangci-lint action. A guard test in
`internal/buildtools` fails if these pins or the `go tool` calls go missing.

## Consequences

Local runs and CI use the same tool versions, and Dependabot's gomod updates
bump them. Contributors on an older Go get the 1.27.4 toolchain downloaded
automatically. Tool dependencies add many indirect lines to `go.mod` and
`go.sum`; they are not linked into the binary.
