# 0004. SvelteKit 2 web shell, embedded, with inline styles allowed

Date: 2026-11-23. Status: accepted.

## Context

The spec names SvelteKit 2 with adapter-static, embedded in the binary, and
SvelteKit's hash-based `kit.csp`. SvelteKit 3.4 is out. Svelte 5 and SvelteKit
write `style` attributes at runtime (transitions, and the static adapter's
shell), which a hash-only `style-src` blocks.

## Decision

- Stay on SvelteKit 2 as the spec says. Moving to 3 is a separate issue.
- adapter-static writes to `internal/web/dist`, embedded with `go:embed`.
  The Go handler serves real files, gives `/_app/immutable/` a one-year
  immutable cache, returns 404 for unknown `/api/`, `/_app/` and file paths,
  and serves `index.html` for every other path so client routes work.
  Without a build it answers 503 and says to run `make web`.
- `kit.csp` runs in hash mode. `script-src` stays `'self'` plus hashes.
  `style-src` adds `'unsafe-inline'`, because style attributes cannot be
  hashed. Scripts are the injection risk that matters; inline styles cannot
  run code.
- `GET /api/v1/version` returns the build's version and commit, so the shell
  has one typed API call that proves the generated client works.

## Consequences

`make build` and `make check` need Node 22 and pnpm. CI's lint and generated
jobs install them. A future SvelteKit 3 upgrade must recheck the CSP.
