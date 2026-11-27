#!/usr/bin/env bash
# Fetches the builtin embedding model's files into internal/ai/builtinmodel
# from their pinned source and checks each sha256 (docs/adr/0015). The files
# are committed, so this is only for re-checking where they came from or
# restoring them. Hugging Face is the upstream; cloud sessions cannot reach it,
# so the pinned source is an npm package that carries the same bytes.
set -euo pipefail

pkg="https://registry.npmjs.org/@maycombhq/embed-model/-/embed-model-2.0.0-beta.1.tgz"
dest="$(cd "$(dirname "$0")/.." && pwd)/internal/ai/builtinmodel"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

curl -fsSL "$pkg" | tar -xz -C "$tmp"
while read -r sum file; do
  echo "$sum  $tmp/package/$file" | sha256sum --check --quiet
  cp "$tmp/package/$file" "$dest/$file"
done <<'SUMS'
759c3cd2b7fe7e93933ad23c4c9181b7396442a2ed746ec7c1d46192c469c46e model.onnx
da0e79933b9ed51798a3ae27893d3c5fa4a201126cef75586296df9b4d2c62a0 tokenizer.json
SUMS
echo "builtin model files match their pinned sha256"
