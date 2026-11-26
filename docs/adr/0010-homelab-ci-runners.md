# 0010. Pull request CI on self-hosted homelab runners

Date: 2026-11-26. Status: accepted.

## Context

CI used about 3,100 billed GitHub Actions minutes in the repository's first
four days, roughly 1,000 a day, and hit the Actions spending limit on
2026-11-25. GitHub-hosted Linux minutes cost $0.006 each for a private
repository, and GitHub bills every job as at least one whole minute, so short
jobs such as `provider-contract` (about 4 seconds) still cost a minute each.
Self-hosted runner minutes are free. GitHub announced a $0.002 a minute fee
for them in December 2025 and postponed it; it is not billed today.

Mike's homelab server (Unraid, 28 cores, 128 GB RAM, NVMe cache pool) is
mostly idle. The nine `ci.yml` jobs make up about 93% of the minutes and use
no secrets. `ai-review` holds the Claude token and spends most of its time
waiting on the model.

We compared a single runner container (`myoung34/github-runner`, which mounts
the Unraid Docker socket by default), Unraid's CI Runner Farm plugin, an
Ubuntu VM running runners, and actions-runner-controller (needs Kubernetes).

## Decision

- Every `ci.yml` job runs on `[self-hosted, homelab]` when the repository
  variable `CI_RUNNER` is `homelab`, and on `ubuntu-latest` otherwise. The
  variable is the fallback switch, because GitHub queues a job for an offline
  self-hosted runner instead of moving it elsewhere.
- The runners come from Unraid's CI Runner Farm plugin: four ephemeral slots,
  registered to this repository only, each with its own privileged
  Docker-in-Docker daemon rather than the host's Docker socket, and with strict
  network isolation, so jobs reach the internet but not the LAN or the Unraid
  host.
- `ci.yml` jobs get no secrets. The homelab runners run pull request code, and
  a pull request can change its own workflow before anyone reviews it.
- `ai-review`, `release.yml` and the nightly provider contract job stay on
  GitHub-hosted runners. The nightly Plex contract and AI eval jobs keep the
  separate `homelab-gpu` label, so the pull request runners never pick them up;
  their trusted runner is a later step.

## Consequences

- Pull request CI costs no Actions minutes while `CI_RUNNER` is `homelab`.
  Only `ai-review` and releases are billed.
- When the server is off, set `CI_RUNNER` to `github` in the repository's
  Actions variables. Jobs already queued for the homelab must be cancelled and
  re-run.
- Privileged Docker-in-Docker is not a security boundary against the host.
  This is acceptable only while the repository is private and only Mike and
  his agents open pull requests. Making the repository public, or accepting
  outside pull requests, means revisiting this ADR first (a VM per runner, or
  back to GitHub's runners).
- The jobs still use the GitHub Actions cache, now over Mike's internet
  connection. Moving Go and Docker layer caches to local disk is a later
  optimization once we have measurements.
