#!/usr/bin/env bash
# Decides which ci.yml jobs a pull request needs. Reads the changed paths, one
# per line, on stdin and prints lines for $GITHUB_OUTPUT:
#
#   go=true|false          Go code, its fixtures, schema or generated API
#   web=true|false         the SvelteKit app
#   app=true|false         go or web: anything that ends up in the binary
#   migrations=true|false  internal/store/migrations
#
# The image and release-dry-run jobs run on main pushes only, so nothing here
# decides them.
#
# With --all it prints true for everything, which is what main pushes use.
# A path this script does not recognise also runs everything, so a new kind of
# file is tested until it is added here. Only paths nothing in ci.yml reads
# (docs, Markdown, other workflows, deploy config) run nothing.
set -euo pipefail

go=false web=false migrations=false
all() { go=true web=true migrations=true; }

if [ "${1:-}" = "--all" ]; then
  all
else
  while IFS= read -r path; do
    [ -n "$path" ] || continue
    case "$path" in
      # The toolchain and the build itself: everything.
      .github/workflows/ci.yml | .github/actions/* | scripts/ci-changes.sh | \
        Makefile | go.mod | go.sum)
        all ;;
      internal/store/migrations/*)
        go=true migrations=true ;;
      # The OpenAPI document is generated from Go and generates the web client.
      api/*)
        go=true web=true ;;
      # unraid_test.go checks the Unraid template and the CA profile.
      *.go | cmd/* | internal/* | testdata/* | sqlc.yaml | .golangci.yml | \
        deploy/unraid/* | ca_profile.xml)
        go=true ;;
      # site_test.go checks the homepage against the README, its media and
      # the app's wizard.
      site/* | scripts/site.sh | docs/media/* | README.md)
        go=true ;;
      web/src/lib/components/shell/Wizard.svelte)
        go=true web=true ;;
      web/*)
        web=true ;;
      # Nothing in ci.yml reads these on a pull request. Codex still reviews
      # every pull request. The image and release files are checked on main.
      Dockerfile | .dockerignore | scripts/image-smoke.sh | scripts/image-scan.sh | \
        .goreleaser.yaml | .github/workflows/release.yml | scripts/release-smoke.sh)
        ;;
      docs/* | *.md | .claude/* | .github/ISSUE_TEMPLATE/* | .github/CODEOWNERS | \
        .github/dependabot.yml | .github/MAINTAINERS | \
        .github/workflows/nightly.yml | .github/workflows/pages.yml | .railway/* | deploy/* | scripts/dev.sh | scripts/setup-env.sh | \
        scripts/plex-seed-media.sh)
        ;;
      *)
        all ;;
    esac
  done
fi

app=false
if [ "$go" = true ] || [ "$web" = true ]; then app=true; fi

echo "go=$go"
echo "web=$web"
echo "app=$app"
echo "migrations=$migrations"
