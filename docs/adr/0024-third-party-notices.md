# 0024. Third-party notices are generated and committed

Date: 2026-11-30. Status: accepted.

## Context

Apache 2.0 asks for Mithrandir's NOTICE to go out with the binaries, and the
MIT and BSD licences of the Go modules and web packages we ship ask for their
copyright notices to go out too (#388). The image only carried the embedding
model's licence, and the release archives carried GoReleaser's defaults.

## Decision

- `internal/buildtools/cmd/notices` writes `THIRD_PARTY_NOTICES` at the
  repository root. `make gen` runs it, so the file is committed and the
  `generated` check fails when go.mod or the web lockfile change without it.
- Go: the Go distribution's own licence, then every module `go list -deps
  ./cmd/mithrandir` reports on linux and darwin, amd64 and arm64, with the
  licence, notice, copying and patent files at its root. A module with none
  stops the generator.
- Web: `web/package.json`'s dependencies, plus the devDependencies whose code
  is compiled into the bundle (svelte, @sveltejs/kit, tailwindcss and vite's
  injected helper), and their dependencies resolved through `node_modules`.
  Optional dependencies are skipped: they are platform-specific build
  binaries, and walking them would make the file differ between machines.
  The list over-includes a few compiler-only packages of svelte and kit,
  which costs only length.
- A web package whose licence is not on a short permissive list stops the
  generator, so a dependency with other terms is noticed in review.
- Identical texts appear once, below every component that carries them.
- The image copies `LICENSE`, `NOTICE` and `THIRD_PARTY_NOTICES` to
  `/usr/share/doc/mithrandir/`; every GoReleaser archive lists them with the
  README. `internal/buildtools` tests and `make image-smoke` check both.

## Alternatives

- `github.com/google/licensecheck` or `go-licenses`: classify licences well,
  but add a dependency and still need the web half; we only need to copy the
  texts, not classify them.
- Generating the file during the image and release builds: no review of what
  changed, and the release would need the module cache and node_modules of
  every platform.
- `pnpm licenses list --prod`: misses svelte and kit, which are
  devDependencies but compiled into the bundle.

## Consequences

Updating a dependency also updates `THIRD_PARTY_NOTICES` through `make gen`.
Showing the notices under Settings › About is left for later.
