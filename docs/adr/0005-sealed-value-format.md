# 0005. Sealed value format and associated data

Date: 2026-11-23. Status: accepted.

## Context

The spec says secrets are sealed with AES-256-GCM under the deployment key,
with associated data bound to each row. It does not fix the byte layout, how
the associated data is encoded, or where the code lives.

## Decision

- The package is `internal/auth/seal`, so the store, auth and AI settings can
  all use it without importing the rest of `auth`.
- A sealed value is one version byte (`1`), a random 12-byte GCM nonce, then
  the ciphertext and tag. The version byte leaves room for key rotation or a
  new algorithm without guessing.
- The associated data is the context string `mithrandir/seal/v1`, then the
  table name, column name and row ID, each prefixed with its length as a
  big-endian uint32. Length prefixes stop text moving between fields from
  producing the same bytes. All three fields are required.
- Every failure to open returns the single error `seal.ErrOpen`, so callers
  and logs cannot tell a wrong key from tampering.
- The random source is injected. Production passes `crypto/rand.Reader`.
- `Sealer` and `Sealed` redact themselves in `fmt` and `slog`, and no error
  text contains a key, plaintext or sealed bytes.

## Consequences

A value moved to another row, column or table no longer opens, so copying a
sealed column between rows needs an open and a re-seal. Changing the layout
later means a new version byte, not an edit to version 1.
