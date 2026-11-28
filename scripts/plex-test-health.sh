#!/usr/bin/env bash
# Checks that the real-Plex test server is ready for the real-Plex workflow
# (docs/specs/real-plex-test-env.md, "What runs against it"): the server
# answers /identity, the owner token is valid, and plex.tv lists the server
# for the owner with the test server's URL among its connections. With
# PLEX_TEST_SHARED_TOKEN set it also checks the shared account; without it
# those checks are skipped, not failed.
#
# Every check runs, and each failure says what broke, so a red run tells Mike
# what to fix. Tokens come from the environment and reach curl on stdin, so
# they stay out of process lists and logs.
#
#   PLEX_TEST_OWNER_TOKEN=... scripts/plex-test-health.sh
#
# Environment: PLEX_TEST_OWNER_TOKEN (required), PLEX_TEST_SHARED_TOKEN,
# PLEX_TEST_URL, PLEX_TEST_SERVER, PLEX_TV_URL. In GitHub Actions the
# failures also go to the step output `broke` and the job summary.
set -uo pipefail

url="${PLEX_TEST_URL:-https://plex-test-production.up.railway.app}"
url="${url%/}"
name="${PLEX_TEST_SERVER:-mithrandir-test}"
tv="${PLEX_TV_URL:-https://plex.tv}"
tv="${tv%/}"

for tool in curl jq; do
	command -v "$tool" >/dev/null || { echo "plex-test-health: $tool is required" >&2; exit 2; }
done
if [ -z "${PLEX_TEST_OWNER_TOKEN:-}" ]; then
	echo "plex-test-health: PLEX_TEST_OWNER_TOKEN is not set. See docs/factory.md, \"Real-Plex workflow\"." >&2
	exit 2
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
problems=()

fail() {
	problems+=("$1")
	if [ -n "${GITHUB_ACTIONS:-}" ]; then
		echo "::error title=Real-Plex health::$1"
	else
		echo "FAIL: $1"
	fi
}
ok() { echo "ok: $1"; }

# plextv PATH TOKEN: GET a plex.tv API path into $tmp/body; prints the status
# (000 when curl could not connect).
plextv() {
	curl -sS --max-time 30 -o "$tmp/body" -w '%{http_code}' \
		-H 'Accept: application/json' \
		-H 'X-Plex-Client-Identifier: mithrandir-ci-health' \
		-H 'X-Plex-Product: Mithrandir CI' \
		-H @- "$tv$1" <<<"X-Plex-Token: $2" 2>"$tmp/err"
}

# account LABEL TOKEN WANT_OWNED: the token is valid and plex.tv lists the
# server for it, owned or shared as expected.
account() {
	local label="$1" token="$2" owned="$3" status
	status="$(plextv /api/v2/user "$token")"
	case "$status" in
	200) ok "$label token is valid" ;;
	401 | 422) fail "$label token is not valid (plex.tv answered $status): replace it in the plex-test environment"; return ;;
	*) fail "$label token could not be checked: plex.tv answered $status $(head -c 200 "$tmp/err")"; return ;;
	esac

	status="$(plextv '/api/v2/resources?includeHttps=1&includeRelay=1' "$token")"
	if [ "$status" != 200 ]; then
		fail "plex.tv resources for the $label account answered $status"
		return
	fi
	local listed
	listed="$(jq -r --arg name "$name" --argjson owned "$owned" --arg url "$url" '
		def ep: capture("^(?<s>https?)://(?<h>[^/:]+)(:(?<p>[0-9]+))?")
			| "\(.s)://\(.h | ascii_downcase):\(.p // (if .s == "https" then "443" else "80" end))";
		[.[] | select(.name == $name and (.provides | split(",") | index("server")) and .owned == $owned)]
		| if length == 0 then "missing"
		  elif any(.[0].connections[]?; (.uri | ep) == ($url | ep)) then "advertised"
		  else "unadvertised" end' "$tmp/body" 2>/dev/null || echo "unreadable")"
	case "$listed" in
	advertised) ok "plex.tv lists $name for the $label account at $url" ;;
	unadvertised) fail "plex.tv lists $name for the $label account but not at $url: check ADVERTISE_IP on the plex-test service" ;;
	missing) fail "plex.tv lists no server named $name for the $label account: the server is down long enough to drop off plex.tv, was renamed, or (shared) the share is gone" ;;
	*) fail "plex.tv resources for the $label account could not be read" ;;
	esac
}

status="$(curl -sS --max-time 30 -o /dev/null -w '%{http_code}' "$url/identity" 2>"$tmp/err")"
if [ "$status" = 200 ]; then
	ok "$url/identity answers"
else
	fail "the test server is down: $url/identity answered $status $(head -c 200 "$tmp/err"). Check the plex-test service on Railway"
fi

account owner "$PLEX_TEST_OWNER_TOKEN" true
if [ -n "${PLEX_TEST_SHARED_TOKEN:-}" ]; then
	account shared "$PLEX_TEST_SHARED_TOKEN" false
else
	msg="PLEX_TEST_SHARED_TOKEN is not set, so the shared-account checks are skipped (#273)"
	if [ -n "${GITHUB_ACTIONS:-}" ]; then echo "::notice title=Real-Plex health::$msg"; else echo "skip: $msg"; fi
fi

if [ "${#problems[@]}" -gt 0 ]; then
	if [ -n "${GITHUB_OUTPUT:-}" ]; then
		(IFS=';' && echo "broke=${problems[*]}") >>"$GITHUB_OUTPUT"
	fi
	if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
		{ echo "### Real-Plex health failed"; printf -- '- %s\n' "${problems[@]}"; } >>"$GITHUB_STEP_SUMMARY"
	fi
	exit 1
fi
