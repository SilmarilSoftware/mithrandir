#!/usr/bin/env bash
# Starts the image in demo mode with a fresh /config volume and fails unless
# /readyz answers 200 within 30 seconds, the UI is served, the database was
# created at /config/mithrandir.db, the container runs as non-root, it
# listens on $PORT, the binary was built with GOEXPERIMENT=simd and the
# licence notices are in /usr/share/doc/mithrandir. Then it
# starts the real setup with only a /config volume and no deployment key, and
# fails unless it turns ready and wrote /config/deployment.key (mode 600).
# Until #419 lands the public URL is the one variable it still needs.
set -euo pipefail

image="${1:-mithrandir:dev}"
port="${SMOKE_PORT:-18080}"
name="mithrandir-smoke-$$"
volume="mithrandir-smoke-$$"
real="mithrandir-smoke-real-$$"
realvol="mithrandir-smoke-real-$$"

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then docker logs "$name" >&2 2>/dev/null || true; fi
  if [ "$status" -ne 0 ]; then docker logs "$real" >&2 2>/dev/null || true; fi
  docker rm -f "$name" "$real" >/dev/null 2>&1 || true
  docker volume rm "$volume" "$realvol" >/dev/null 2>&1 || true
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
# The licence notices ship in /usr/share/doc/mithrandir (#388).
for doc in LICENSE NOTICE THIRD_PARTY_NOTICES; do
  docker cp "$name:/usr/share/doc/mithrandir/$doc" - >/dev/null \
    || { echo "/usr/share/doc/mithrandir/$doc is missing from the image" >&2; exit 1; }
done
docker rm "$name" >/dev/null

docker volume create "$volume" >/dev/null
# PORT is set the way Railway and similar platforms set it, so this also
# proves the app listens on it.
docker run -d --name "$name" -p "127.0.0.1:$port:9090" -e PORT=9090 \
  -v "$volume:/config" -e MITHRANDIR_DEMO=true "$image" >/dev/null

# wait_ready fails unless /readyz on port $1 answers 200 within 30 seconds.
wait_ready() {
  for _ in $(seq 1 30); do
    if curl -fsS "http://127.0.0.1:$1/readyz" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  echo "/readyz on port $1 did not answer 200 within 30 seconds" >&2
  exit 1
}
wait_ready "$port"

curl -fsS "http://127.0.0.1:$port/" | grep -q '<div' || { echo "UI not served at /" >&2; exit 1; }
curl -fsS "http://127.0.0.1:$port/api/v1/version" | grep -q '"version"' || { echo "/api/v1/version failed" >&2; exit 1; }

docker run --rm -v "$volume:/config" --entrypoint "" busybox:1.37 test -s /config/mithrandir.db \
  || { echo "/config/mithrandir.db was not created" >&2; exit 1; }

# The real setup with no deployment key generates one in /config.
realport=$((port + 1))
docker volume create "$realvol" >/dev/null
docker run -d --name "$real" -p "127.0.0.1:$realport:8080" \
  -e MITHRANDIR_SERVER_PUBLIC_URL="http://localhost:$realport" \
  -v "$realvol:/config" "$image" >/dev/null
wait_ready "$realport"
mode="$(docker run --rm -v "$realvol:/config" --entrypoint "" busybox:1.37 stat -c %a /config/deployment.key)" \
  || { echo "/config/deployment.key was not created" >&2; exit 1; }
[ "$mode" = 600 ] || { echo "/config/deployment.key has mode $mode, want 600" >&2; exit 1; }

echo "image smoke passed: $image ready, UI served, /config/mithrandir.db created, user $user, SIMD build, notices shipped, deployment.key generated"
