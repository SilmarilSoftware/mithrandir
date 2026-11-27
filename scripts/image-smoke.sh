#!/usr/bin/env bash
# Starts the image in demo mode with a fresh /config volume and fails unless
# /readyz answers 200 within 30 seconds, the UI is served, the database was
# created at /config/mithrandir.db, the container runs as non-root, it
# listens on $PORT and the binary was built with GOEXPERIMENT=simd.
set -euo pipefail

image="${1:-mithrandir:dev}"
port="${SMOKE_PORT:-18080}"
name="mithrandir-smoke-$$"
volume="mithrandir-smoke-$$"

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then docker logs "$name" >&2 2>/dev/null || true; fi
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm "$volume" >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT

user="$(docker image inspect --format '{{.Config.User}}' "$image")"
case "$user" in
  "" | 0 | 0:* | root | root:*) echo "image runs as root (User=\"$user\")" >&2; exit 1 ;;
esac

# The builtin embedder is several times faster with Go's SIMD experiment
# (ADR 0015). The Go build info inside the binary records the setting.
# grep -c reads the whole stream; -q would stop early and fail the pipe.
docker create --name "$name" "$image" >/dev/null
docker cp "$name:/usr/local/bin/mithrandir" - | grep -ac 'GOEXPERIMENT=simd' >/dev/null \
  || { echo "binary was not built with GOEXPERIMENT=simd" >&2; exit 1; }
docker rm "$name" >/dev/null

docker volume create "$volume" >/dev/null
# PORT is set the way Railway and similar platforms set it, so this also
# proves the app listens on it.
docker run -d --name "$name" -p "127.0.0.1:$port:9090" -e PORT=9090 \
  -v "$volume:/config" -e MITHRANDIR_DEMO=true "$image" >/dev/null

ready=""
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:$port/readyz" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 1
done
if [ -z "$ready" ]; then
  echo "/readyz did not answer 200 within 30 seconds" >&2
  exit 1
fi

curl -fsS "http://127.0.0.1:$port/" | grep -q '<div' || { echo "UI not served at /" >&2; exit 1; }
curl -fsS "http://127.0.0.1:$port/api/v1/version" | grep -q '"version"' || { echo "/api/v1/version failed" >&2; exit 1; }

docker run --rm -v "$volume:/config" --entrypoint "" busybox:1.37 test -s /config/mithrandir.db \
  || { echo "/config/mithrandir.db was not created" >&2; exit 1; }

echo "image smoke passed: $image ready, UI served, /config/mithrandir.db created, user $user, SIMD build"
