#!/usr/bin/env bash
# Runs Mithrandir for local development: the Go server on 127.0.0.1:8080 and
# the Vite dev server on http://localhost:5173, which reloads the UI on every
# save and proxies the API to Go. Ctrl-C stops both.
#
#   scripts/dev.sh demo   bundled fake Plex and model, fresh database each run
#   scripts/dev.sh plex   your real Plex, with settings from .env (created on
#                         first run with a new deployment key)
#
# Use `make dev` and `make dev-plex` rather than calling this directly.
# Written for the bash 3.2 that ships with macOS.
set -euo pipefail

mode="${1:-demo}"
web_url="http://localhost:5173"
api_addr="127.0.0.1:8080"

cd "$(dirname "$0")/.."

need() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "make dev: $1 is not installed. $2" >&2
    exit 1
  fi
}
need go "Install the Go version named in go.mod."
need node "Install Node 22 or newer."
need pnpm "Run \`corepack enable\` (it comes with Node) to get the pinned pnpm."
need curl "Install curl."

case "$mode" in
  demo)
    export MITHRANDIR_DEMO=true
    ;;
  plex)
    if [ ! -f .env ]; then
      if command -v openssl >/dev/null 2>&1; then
        key="$(openssl rand -base64 32)"
      else
        key="$(head -c 32 /dev/urandom | base64 | tr -d '\n')"
      fi
      umask 077
      cat >.env <<EOF
# Settings for \`make dev-plex\`. Never commit this file: the deployment key
# seals the Plex tokens and API keys stored in the database, and losing it
# makes them unreadable. Every MITHRANDIR_* setting can go here; see
# internal/config/config.go.
MITHRANDIR_DEPLOYMENT_KEY=$key
MITHRANDIR_SERVER_PUBLIC_URL=$web_url
MITHRANDIR_DATABASE_PATH=data/dev.db
EOF
      echo "make dev-plex: created .env with a new deployment key."
    fi
    set -a
    # shellcheck disable=SC1091
    . ./.env
    set +a
    ;;
  *)
    echo "usage: $0 demo|plex" >&2
    exit 2
    ;;
esac

# The browser talks to Vite, so that is the origin the server must expect on
# writes and use in the setup link.
export MITHRANDIR_SERVER_PUBLIC_URL="${MITHRANDIR_SERVER_PUBLIC_URL:-$web_url}"
export MITHRANDIR_SERVER_ADDRESS="$api_addr"

make --no-print-directory web-deps >/dev/null
go build -o bin/mithrandir-dev ./cmd/mithrandir

log="$(mktemp "${TMPDIR:-/tmp}/mithrandir-dev.XXXXXX")"
pids=""
cleanup() {
  trap - EXIT INT TERM
  # shellcheck disable=SC2086
  [ -n "$pids" ] && kill $pids 2>/dev/null || true
  wait 2>/dev/null || true
  rm -f "$log"
}
trap cleanup EXIT
# Ctrl-C is how you stop this, so it is not an error.
trap 'exit 0' INT TERM

bin/mithrandir-dev > >(tee "$log") 2>&1 &
pids="$!"

ready=""
for _ in $(seq 1 60); do
  if ! kill -0 "$pids" 2>/dev/null; then
    echo "make dev: the Go server stopped; see its output above." >&2
    exit 1
  fi
  if curl -fsS "http://$api_addr/readyz" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.5
done
if [ -z "$ready" ]; then
  echo "make dev: the Go server did not become ready in 30 seconds." >&2
  exit 1
fi

(cd web && exec ./node_modules/.bin/vite dev --port 5173 --strictPort) &
pids="$pids $!"
for _ in $(seq 1 60); do
  curl -fsS -o /dev/null "$web_url" 2>/dev/null && break
  sleep 0.5
done

setup_link="$(sed -n 's/.*"setup_link":"\([^"]*\)".*/\1/p' "$log" | tail -n 1)"
{
  echo
  echo "  Mithrandir ($mode) is running. Open $web_url"
  if [ -n "$setup_link" ]; then
    echo "  No users yet. Become the admin within 30 minutes at:"
    echo "  $setup_link"
  fi
  echo "  UI changes reload in the browser. Restart this command after Go changes."
  echo
} >&2

# Stop when either process does. bash 3.2 has no `wait -n`.
while :; do
  for pid in $pids; do
    kill -0 "$pid" 2>/dev/null || exit 1
  done
  sleep 1
done
