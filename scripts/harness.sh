#!/usr/bin/env bash
# Runs one suite on the Railway test harness (docs/testing.md, "Test
# harness"): uploads the working tree, tracked and untracked files alike but
# not ignored ones, and streams the suite's log. Exits with the suite's code.
set -euo pipefail
suite=${1:?usage: make harness SUITE=plex|plex-journey|model|perf|providers}
: "${HARNESS_URL:?set HARNESS_URL to the run service, such as https://mithrandirtest-harness.up.railway.app}"
: "${HARNESS_KEY:?set HARNESS_KEY to the run service key}"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# The key goes in a header file, never on the command line where ps shows it.
umask 077
printf 'Authorization: Bearer %s\n' "$HARNESS_KEY" > "$work/auth"

git ls-files -z --cached --others --exclude-standard |
	while IFS= read -r -d '' f; do
		if [ -f "$f" ] && [ ! -L "$f" ]; then printf '%s\0' "$f"; fi
	done |
	tar --null -T - -czf "$work/bundle.tgz"
echo "harness: uploading $(du -h "$work/bundle.tgz" | cut -f1) to run the $suite suite"

# The service runs one suite at a time and answers 409 while it is busy, so
# wait for a turn: every run gets its result, even when several start at once.
wait=${HARNESS_WAIT:-2700}
deadline=$((SECONDS + wait))
while :; do
	status=0
	curl -sS -N --fail-with-body -D "$work/headers" -H @"$work/auth" \
		-H 'Content-Type: application/gzip' \
		--data-binary @"$work/bundle.tgz" "$HARNESS_URL/runs?suite=$suite" |
		tee "$work/log" || status=$?
	if [ "$status" -ne 0 ] && grep -q '^HTTP/[0-9.]* 409' "$work/headers" 2>/dev/null; then
		if [ "$SECONDS" -ge "$deadline" ]; then
			echo "harness: the service stayed busy for ${wait}s; giving up" >&2
			exit 1
		fi
		echo "harness: another suite is running; trying again in 30s"
		sleep 30
		continue
	fi
	break
done
code=$(tail -n 1 "$work/log" | sed -n 's/^harness: exit \([0-9][0-9]*\)$/\1/p')
exit "${code:-1}"
