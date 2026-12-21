#!/usr/bin/env bash
# Starts the image in demo mode with a fresh /config volume and fails unless
# /readyz answers 200 within 30 seconds, the UI is served, the database was
# created at /config/mithrandir.db, the server runs as non-root, it
# listens on $PORT, the binary was built with GOEXPERIMENT=simd and the
# licence notices are in /usr/share/doc/mithrandir. Then it
# starts the real setup with only a /config volume and no deployment key, and
# fails unless it turns ready and wrote /config/deployment.key (mode 600).
# Last it starts Unraid-style with PUID, PGID and UMASK on a root-owned
# /config and fails unless the server runs as that user and owns /config.
# Until #419 lands the public URL is the one variable it still needs.
set -euo pipefail

image="${1:-mithrandir:dev}"
port="${SMOKE_PORT:-18080}"
name="mithrandir-smoke-$$"
volume="mithrandir-smoke-$$"
real="mithrandir-smoke-real-$$"
realvol="mithrandir-smoke-real-$$"
puid="mithrandir-smoke-puid-$$"
puidvol="mithrandir-smoke-puid-$$"

cleanup() {
  status=$?
  # A failed run prints each container's output and exit state. The server
  # logs to stderr, and a binary that cannot start says why only there.
  if [ "$status" -ne 0 ]; then
    for c in "$name" "$real" "$puid"; do
      docker container inspect "$c" >/dev/null 2>&1 || continue
      echo "--- $c: $(docker container inspect --format '{{.State.Status}}, exit code {{.State.ExitCode}}' "$c")" >&2
      docker logs "$c" >&2 2>&1 || true
    done
  fi
  docker rm -f "$name" "$real" "$puid" >/dev/null 2>&1 || true
  docker volume rm "$volume" "$realvol" "$puidvol" >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT

# The image starts as root so it can give /config to PUID:PGID, then switches
# to that user; its own default is 65532.
env_puid="$(docker image inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$image" | sed -n 's/^PUID=//p')"
[ "$env_puid" = 65532 ] || { echo "image sets PUID=\"$env_puid\", want 65532" >&2; exit 1; }

# server_user prints the uid:gid the server in container $1 runs as.
server_user() {
  docker top "$1" -o pid,uid,gid,comm | awk '$4 == "mithrandir" { print $2 ":" $3 }'
}

# The builtin embedder is several times faster with Go's SIMD experiment.
# The Go build info inside the binary records the setting.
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
user="$(server_user "$name")"
[ "$user" = 65532:65532 ] || { echo "server runs as \"$user\", want 65532:65532" >&2; exit 1; }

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

# Unraid-style: PUID, PGID and UMASK on a /config that root owns, as a host
# folder Docker created would be.
puidport=$((port + 2))
docker volume create "$puidvol" >/dev/null
docker run --rm -v "$puidvol:/config" --entrypoint "" busybox:1.37 chown -R 0:0 /config
docker run -d --name "$puid" -p "127.0.0.1:$puidport:8080" \
  -e PUID=99 -e PGID=100 -e UMASK=027 -e MITHRANDIR_DEMO=true \
  -v "$puidvol:/config" "$image" >/dev/null
wait_ready "$puidport"
got="$(server_user "$puid")"
[ "$got" = 99:100 ] || { echo "with PUID=99 PGID=100 the server runs as \"$got\"" >&2; exit 1; }
# SQLite creates the database 644, so UMASK=027 shows as 640.
owners="$(docker run --rm -v "$puidvol:/config" --entrypoint "" busybox:1.37 stat -c '%u:%g' /config) $(
  docker run --rm -v "$puidvol:/config" --entrypoint "" busybox:1.37 stat -c '%u:%g %a' /config/mithrandir.db)"
[ "$owners" = "99:100 99:100 640" ] \
  || { echo "with PUID=99 PGID=100 UMASK=027, /config and its database are: $owners" >&2; exit 1; }

echo "image smoke passed: $image ready, UI served, /config/mithrandir.db created, runs as 65532 or PUID:PGID, SIMD build, notices shipped, deployment.key generated"
