#!/usr/bin/env bash
# Decides which ci.yml jobs a pull request needs. Reads the changed paths, one
# per line, on stdin and prints lines for $GITHUB_OUTPUT:
#
#   go=true|false          Go code, its fixtures, schema or generated API
#   web=true|false         the SvelteKit app
#   app=true|false         go or web: anything that ends up in the binary
#   migrations=true|false  internal/store/migrations
#   image=true|false       app, or the image smoke test
#   release=true|false     the release build (goreleaser) or its smoke test
#
# With --all it prints true for everything, which is what main pushes use.
# A path this script does not recognise also runs everything, so a new kind of
# file is tested until it is added here. Only paths nothing in ci.yml reads
# (docs, Markdown, other workflows, deploy config) run nothing.
set -euo pipefail

go=false web=false migrations=false smoke=false release=false
all() { go=true web=true migrations=true smoke=true release=true; }

if [ "${1:-}" = "--all" ]; then
  all
else
  while IFS= read -r path; do
    [ -n "$path" ] || continue
    case "$path" in
      # The toolchain and the build itself: everything.
      .github/workflows/ci.yml | .github/actions/* | scripts/ci-changes.sh | \
        Makefile | go.mod | go.sum | Dockerfile | .dockerignore)
        all ;;
      internal/store/migrations/*)
        go=true migrations=true ;;
      # The OpenAPI document is generated from Go and generates the web client.
      api/*)
        go=true web=true ;;
      *.go | cmd/* | internal/* | testdata/* | sqlc.yaml | .golangci.yml)
        go=true ;;
      web/*)
        web=true ;;
      scripts/image-smoke.sh)
        smoke=true ;;
      .goreleaser.yaml | .github/workflows/release.yml | scripts/release-smoke.sh)
        release=true ;;
      # Nothing in ci.yml reads these. ai-review still runs on every pull
      # request from its own workflow.
      docs/* | *.md | .claude/* | .github/ISSUE_TEMPLATE/* | .github/CODEOWNERS | \
        .github/dependabot.yml | .github/workflows/ai-review.yml | \
        .github/workflows/nightly.yml | .railway/* | deploy/* | scripts/dev.sh | scripts/setup-env.sh | \
        scripts/plex-seed-media.sh)
        ;;
      *)
        all ;;
    esac
  done
fi

app=false
if [ "$go" = true ] || [ "$web" = true ]; then app=true; fi
image=$app
if [ "$smoke" = true ]; then image=true; fi

echo "go=$go"
echo "web=$web"
echo "app=$app"
echo "migrations=$migrations"
echo "image=$image"
echo "release=$release"
