#!/usr/bin/env bash
# What the harness's run service runs for each suite, inside Railway, from
# the uploaded tree. The service's environment holds the test servers'
# addresses and tokens; nothing here prints them.
set -euo pipefail
case "${1:?usage: make harness-suite SUITE=<suite>}" in
plex)
	scripts/plex-test-health.sh
	go run ./cmd/plexseed -server "$PLEX_TEST_URL"
	# The disposable write suites create and delete mithrandir-test-* items on
	# the test server only.
	MITHRANDIR_CONTRACT_PLEX_TOKEN="$PLEX_TEST_OWNER_TOKEN" \
		MITHRANDIR_CONTRACT_PLEX_SERVER="$PLEX_TEST_SERVER" \
		MITHRANDIR_CONTRACT_PLEX_WRITES=disposable \
		make contract-plex
	;;
plex-journey | model | perf | providers)
	echo "harness: the $1 suite is not built yet" >&2
	exit 2
	;;
*)
	echo "harness: unknown suite $1" >&2
	exit 2
	;;
esac
