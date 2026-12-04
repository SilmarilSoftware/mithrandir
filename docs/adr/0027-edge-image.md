# 0027. An edge image from every main push

Date: 2026-12-04. Status: accepted.

## Context

The release workflow published the image only on a `v*` tag, and there had
been no tag yet, so there was nothing to pull for a real install. Mike wants
to run Mithrandir on his own server while it is still changing every day,
without cutting a release for each change.

## Decision

- **Every push to main publishes `ghcr.io/silmarilsoftware/mithrandir:edge`**
  for linux/amd64 and linux/arm64, from a new `edge` job in `release.yml`.
  `latest` and the version tags still move only on a `v*` tag.
- **The binary reports `edge-<short sha>`** as its version, so a running edge
  install says which commit it is.
- **It runs where `ci.yml` runs** (the `CI_RUNNER` switch, ADR 0010). Only
  pushes to main run it, so only merged code builds it. It reads the layer
  cache that `ci.yml`'s image job writes and writes none of its own.
- **A newer push cancels an older edge build** still running, so the tag only
  moves forward.
- **Old edge images are deleted.** Each push leaves the previous edge image
  untagged; `dataaxiom/ghcr-cleanup-action`, pinned to a commit, deletes untagged versions and
  keeps the platform images that tagged multi-arch images point to, so
  storage does not grow with every merge.

## Consequences

- An edge install gets every merged change, including half-finished milestone
  work, as soon as Check for Updates runs. Pin a version tag for stability.
- There is no rollback to an earlier edge build; the earlier versions are
  deleted. Roll back by pinning a release tag.
- While the repository is private the package is private, so pulling needs
  `docker login ghcr.io` with a token that has `read:packages`.
