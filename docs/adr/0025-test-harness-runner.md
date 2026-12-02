# 0025. Real-server tests run inside Railway behind one keyed service

Date: 2026-12-02. Status: proposed (Mike reviews with docs/specs/test-harness.md).

## Context

The real-Plex checks run in GitHub's runners against a Plex server with a
public Railway domain. Running them takes four commands and a Plex token on
the caller's machine, each test change is a 5 to 7 minute CI round trip, and
recovery steps need Mike. The real-model design (#305) would have added a
second public server, a token proxy, a workflow and a token. Mike asked for
one public service reached with an API key, with everything else on Railway's
private network.

## Decision

- A `harness` Railway environment holds `mithrandirtest`, `plex-test`,
  `ollama-test` and, optionally, a real-mode `mithrandir` for trying by hand.
  Only `mithrandirtest` (and that `mithrandir`, if kept) is public.
- `mithrandirtest` (`cmd/mithrandirtest`) accepts a bundle built from the
  caller's working tree with a bearer key, runs the named suites inside
  Railway one run at a time, and streams the redacted log back. `make harness`
  is the client, the same from a laptop and from CI.
- Test tokens live only on Railway. GitHub and laptops hold `HARNESS_URL` and
  `HARNESS_KEY`.
- Mithrandir reaches the private Plex through its advertised `*.plex.direct`
  connection; the Plex guard (ADR 0013) is not changed for tests.

## Consequences

- One command and one workflow (`harness.yml`) run every real-server suite;
  `plex-real.yml` and the planned `model-real.yml` go away.
- The key lets its holder run code in the `harness` environment. That
  environment holds only throwaway test accounts' tokens and no Railway or
  GitHub credentials, and fork pull requests never get the key.
- A new Go service and its image are ours to keep working.
- Rejected: a forwarding gateway with tests still in GitHub's runner (Plex
  traffic goes to plex.tv-advertised addresses and cannot carry the key), and
  a self-hosted GitHub runner on Railway (any pull request workflow could
  target it, #333).
