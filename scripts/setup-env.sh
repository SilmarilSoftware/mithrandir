#!/usr/bin/env bash
# Setup script for the "mithrandir" Claude environment. Runs once when the
# environment is built. It needs no secrets.
set -euo pipefail

cd "$(git rev-parse --show-toplevel 2>/dev/null || pwd)"

go version
go mod download

if [ -f web/package.json ]; then
  corepack enable
  (cd web && pnpm install --frozen-lockfile)
fi

# Warm the build cache so the first `make check` in a session is fast.
go build ./...
