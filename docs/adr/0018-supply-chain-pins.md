# 0018. Supply-chain pins and signed releases

Date: 2026-11-28. Status: accepted.

## Context

The security review before open-sourcing (issue #342) found that every
workflow action was referenced by a tag its owner can move, goreleaser was
installed as "newest v2", the `Dockerfile` base images were pinned by tag only,
and releases had checksums but no provenance or SBOM. `release.yml` ran with
`contents: write` and `packages: write` for every job and pushed `:latest` for
pre-release tags too.

## Decision

- **Actions.** Every action outside GitHub's own `actions/*` organisation is
  pinned to a full commit SHA, with its exact version in a comment
  (`uses: docker/login-action@<sha> # v4.8.0`). `actions/*` stays on major tags:
  GitHub already runs the job, so its actions add no new party to trust.
  Dependabot's `github-actions` updates cover the workflows and the composite
  actions under `.github/actions/` and keep the SHA and comment current.
- **Tools.** goreleaser runs at an exact version, and so does syft, which
  writes the archive SBOMs.
- **Images.** The `Dockerfile` base images are pinned by tag and digest
  (`golang:1.27-alpine@sha256:...`), as `deploy/plex-test/Dockerfile` already
  was. Dependabot's `docker` updates move both together.
- **Releases.** goreleaser writes one SPDX SBOM per archive and uploads it with
  the release. `actions/attest-build-provenance` attests every file in
  `checksums.txt`. The image is pushed with BuildKit's SBOM and provenance
  attestations, and its digest is attested and pushed to the registry. Anyone
  can check either with `gh attestation verify --repo SilmarilSoftware/mithrandir`.
- **Permissions.** `release.yml` grants nothing at workflow level. The archive
  job gets `contents: write`, the image job gets `packages: write`, and only
  those two jobs get `id-token: write` and `attestations: write` for signing.
  No job has both `contents: write` and `packages: write`.
- **Tags.** `:latest` moves only for a tag without a pre-release suffix, and
  goreleaser marks a suffixed tag's GitHub release as a pre-release.

`internal/buildtools/supplychain_test.go` fails if any of these rules breaks.

## Consequences

A moved third-party tag no longer changes what CI or a release runs, and a
release can be traced to its commit and workflow run. Dependabot opens more
pull requests, because every action and base image bump is a diff. GitHub only
stores attestations for public repositories on this plan, so the attest steps
work once the repository is public. Reproducible builds are out of scope.
