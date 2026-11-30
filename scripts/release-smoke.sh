#!/usr/bin/env bash
# Checks what a goreleaser run left in dist/ (ci.yml runs it after
# `goreleaser release --snapshot`). It fails unless there is a binary archive
# for every release platform, checksums.txt covers the builtin model archive,
# the model archive's files match their pins, and this machine's binary,
# unpacked beside the model archive with no settings but the public URL, turns
# ready, serves the web UI and picks the builtin model as the embedding model.
# Until #419 lands the public URL is the one variable it still needs.
set -euo pipefail

dist="${1:-dist}"
model_archive="${2:-bin/release/mithrandir-model-granite-embedding-small-english-r2.tar.gz}"
port="${SMOKE_PORT:-18090}"
work="$(mktemp -d)"
pid=""

cleanup() {
  status=$?
  if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  if [ "$status" -ne 0 ] && [ -f "$work/run/mithrandir.log" ]; then cat "$work/run/mithrandir.log" >&2; fi
  rm -rf "$work"
  exit "$status"
}
trap cleanup EXIT

fail() { echo "release smoke: $*" >&2; exit 1; }

for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
  compgen -G "$dist/mithrandir_*_${platform}.tar.gz" >/dev/null || fail "no archive for $platform in $dist"
done

[ -f "$model_archive" ] || fail "model archive $model_archive is missing; run make model-archive"
grep -q " $(basename "$model_archive")\$" "$dist/checksums.txt" \
  || fail "$dist/checksums.txt does not list $(basename "$model_archive")"

case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "no release binary for $(uname -m)" ;;
esac
os="$(uname -s | tr '[:upper:]' '[:lower:]')"

# Unpack the way the README tells people to: the binary archive and the model
# archive into the same directory, then run the binary from there.
mkdir -p "$work/run"
tar -xzf "$(compgen -G "$dist/mithrandir_*_${os}_${arch}.tar.gz" | head -n1)" -C "$work/run"
tar -xzf "$model_archive" -C "$work/run"
model_dir="$work/run/models/granite-embedding-small-english-r2"
# The pins name the files by their path upstream; fetchmodel stores each
# under its base name.
sed 's#  .*/#  #' internal/ai/builtinmodel/pins.sha256 | (cd "$model_dir" && sha256sum --quiet -c -) \
  || fail "model archive files do not match internal/ai/builtinmodel/pins.sha256"
for f in LICENSE NOTICE; do [ -s "$model_dir/$f" ] || fail "model archive has no $f"; done

(cd "$work/run" && PORT="$port" MITHRANDIR_SERVER_PUBLIC_URL="http://localhost:$port" \
  exec ./mithrandir >mithrandir.log 2>&1) &
pid=$!

ready=false
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:$port/readyz" >/dev/null 2>&1; then ready=true; break; fi
  sleep 1
done
[ "$ready" = true ] || fail "/readyz did not answer 200 within 30 seconds"

curl -fsS "http://127.0.0.1:$port/" | grep -q '<div' || fail "the web UI is not built into the binary"
grep -q 'the builtin model is now the embedding model' "$work/run/mithrandir.log" \
  || fail "the binary did not pick the builtin model from models/"

echo "release smoke passed: 4 archives, model archive checksummed and pinned, ${os}_${arch} binary serves the UI and picks the builtin model"
