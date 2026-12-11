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

curl -sS -N --fail-with-body -H @"$work/auth" -H 'Content-Type: application/gzip' \
	--data-binary @"$work/bundle.tgz" "$HARNESS_URL/runs?suite=$suite" | tee "$work/log"
code=$(tail -n 1 "$work/log" | sed -n 's/^harness: exit \([0-9][0-9]*\)$/\1/p')
exit "${code:-1}"
