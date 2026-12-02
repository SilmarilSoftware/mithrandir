# 0023. Release binaries and the model archive

Date: 2026-11-30. Status: accepted. Follows ADR 0015, which left the release
binaries without the builtin model.

## Context

`.goreleaser.yaml` built `./cmd/mithrandir` with a plain `go build`. The web
UI is embedded only when `make web` has filled `internal/web/dist` first, and
nothing in the release workflow ran it, so every release binary would have
answered each page with "run make web" (#389). The binaries also had no
builtin embedding model, so Embed stayed unpicked until the admin chose
another model. The model is about 197 MB; the image carries it, but putting
it in each of the four binary archives would quadruple the release download
for a file that is the same on every platform.

## Decision

- **goreleaser builds the web UI.** A `before` hook runs `make web`, so the
  release job sets up Node and pnpm as well as Go (`release.yml` uses
  `.github/actions/setup-web`).
- **The model ships once, as its own release asset.** A second hook runs
  `make model-archive`, which fetches the pinned files (`make model`) and
  packs them with the model's `LICENSE` and `NOTICE` into
  `mithrandir-model-granite-embedding-small-english-r2.tar.gz`. It unpacks to
  `models/granite-embedding-small-english-r2/`, the default
  `MITHRANDIR_MODELS_BUILTIN_DIR`, so unpacking both archives into one
  directory and running the binary there needs no setting. `checksums.txt`
  lists it beside the binary archives.
- **CI dry-runs the release.** The `release-dry-run` job runs
  `goreleaser release --snapshot --clean` and `make release-smoke`, which
  checks every platform's archive is there, the model archive is
  checksummed and matches `internal/ai/builtinmodel/pins.sha256`, and the
  runner's own binary, unpacked beside the model, turns ready, serves the UI
  and picks the builtin model. It runs on main pushes and on pull requests
  that change the release build, and is not a required check.

## Consequences

- A release needs huggingface.co, as `make image` already does.
- A tag that breaks the release build is unlikely: main's `ci` run has
  already built the same archives.
- Someone who skips the model archive gets the old behaviour: the binary
  logs that the semantic index is off and Embed stays unpicked until they
  choose another model.
- `release-dry-run` spends a few minutes and a model download per main push
  on the CI runners. If that cost matters, it can move to the nightly run.
