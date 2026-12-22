#!/usr/bin/env bash
# Read changed paths, one per line, and emit ci.yml's job and step switches.
# Mixed changes take the union. Unknown paths run every job. Regenerate
# notices for changes to dependency files, the generator or its output,
# and when the diff is unavailable (--all).
set -euo pipefail

go=false golint=false web=false repo=false generated=false migrations=false
providers=false audit=false e2e=false release=false notices=false app_go=false

# Even a test-only Go import can change go mod tidy.
go_code() { go=true golint=true generated=true; }
# The browser tests and release archives both build the app.
app() { e2e=true release=true; }
all_jobs() {
  go_code
  app
  web=true repo=true migrations=true providers=true audit=true
}

if [ "${1:-}" = "--all" ]; then
  all_jobs
  notices=true
else
  while IFS= read -r path || [ -n "$path" ]; do
    # Root tests check the homepage, Unraid template and harness. Static
    # assets ship with the app. Handle these before generic Markdown.
    case "$path" in
      README.md | docs/install.md | SECURITY.md | site/* | scripts/site.sh | \
        docs/media/* | deploy/unraid/* | ca_profile.xml | scripts/harness-suite.sh)
        repo=true; continue ;;
      web/src/lib/components/shell/Wizard.svelte | web/static/brand/*)
        repo=true web=true; app; continue ;;
      web/static/*) web=true; app; continue ;;
      "" | *.md) continue ;;
    esac

    case "$path" in
      internal/ai/* | internal/chat/* | testdata/providers/*) providers=true ;;
      go.mod | go.sum | web/package.json | web/pnpm-lock.yaml) notices=true ;;
    esac

    # A production import can change which modules ship without changing go.mod.
    case "$path" in
      *_test.go | internal/buildtools/* | internal/loadtest/*) ;;
      cmd/mithrandir/*.go) app_go=true ;;
      cmd/*) ;;
      *.go) app_go=true ;;
    esac

    case "$path" in
      .github/workflows/ci.yml | .github/actions/* | scripts/ci-changes.sh | Makefile)
        all_jobs ;;
      go.mod | go.sum)
        go_code; app; migrations=true providers=true ;;
      .golangci.yml) golint=true ;;
      internal/store/migrations/*)
        go_code; app; migrations=true ;;
      internal/store/queries/* | sqlc.yaml)
        go=true generated=true ;;
      api/*)
        go=true web=true generated=true; app ;;
      *_test.go) go_code ;;
      internal/buildtools/cmd/notices/*.go) go_code; notices=true ;;
      internal/buildtools/* | internal/loadtest/* | cmd/plexseed/* | \
        cmd/mithrandirtest/* | cmd/fakellm/*)
        go_code ;;
      cmd/fakeplex/*)
        go_code; e2e=true ;;
      # The binary embeds the notices. A web dependency update often
      # changes this file without touching any Go code.
      THIRD_PARTY_NOTICES) repo=true generated=true notices=true; app ;;
      *.go | cmd/* | internal/* | LICENSE | NOTICE)
        go_code; app ;;
      testdata/fakeplex/small.json) go=true e2e=true ;;
      testdata/*) go=true ;;

      # Dependency files and pnpm settings affect audit. The generated client
      # also depends on the generator and formatting configuration.
      web/package.json | web/pnpm-lock.yaml | web/pnpm-workspace.yaml | web/.npmrc)
        web=true generated=true audit=true; app ;;
      web/.prettier*) web=true generated=true ;;
      web/src/lib/api/schema.d.ts) web=true generated=true; app ;;
      web/src/*.test.ts | web/src/test-setup.ts | web/eslint.config.js | \
        web/.gitignore | web/e2e/plex-real.spec.ts)
        web=true ;;
      web/e2e/* | web/playwright.config.ts) web=true e2e=true ;;
      web/*) web=true; app ;;

      # The image job runs on every main push. Root tests also read Dockerfile.
      Dockerfile) repo=true ;;
      .dockerignore | scripts/image-smoke.sh | scripts/image-scan.sh) ;;
      .goreleaser.yaml | .github/workflows/release.yml) repo=true release=true ;;
      scripts/release-smoke.sh) release=true ;;
      docs/* | .gitignore | .claude/* | .github/ISSUE_TEMPLATE/* | .github/CODEOWNERS | \
        .github/dependabot.yml | .github/MAINTAINERS | .github/workflows/nightly.yml | \
        .github/workflows/pages.yml | .github/workflows/railway-test-harness.yml | \
        .railway/* | deploy/* | scripts/dev.sh | scripts/setup-env.sh | scripts/harness.sh | \
        scripts/plex-test-health.sh | scripts/plex-seed-media.sh | .gitleaksignore)
        ;;
      *) all_jobs ;;
    esac
  done
fi

for key in go golint web repo generated migrations providers audit e2e release notices app_go; do
  echo "$key=${!key}"
done
