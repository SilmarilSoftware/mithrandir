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
model)
	# Ollama is private, sleeps when idle and wakes on the first request.
	# Pulling a model it already has only checks it, so this is quick after
	# the first run; the models live on its volume.
	: "${OLLAMA_URL:?the harness needs OLLAMA_URL}"
	model="${OLLAMA_MODEL:-qwen3:1.7b}"
	embeds="${OLLAMA_EMBED_MODELS:-embeddinggemma,qwen3-embedding:0.6b}"
	for i in $(seq 30); do
		curl -fsS --max-time 10 "$OLLAMA_URL/api/version" >/dev/null && break
		[ "$i" = 30 ] && { echo "harness: Ollama did not answer" >&2; exit 1; }
		sleep 5
	done
	# llama.cpp sizes its thread pool from the host's cores (96 on Railway),
	# not the container's CPU limit, and 48 threads on 8 vCPUs crawl. So each
	# model is copied as harness/<name> with num_thread set to the limit.
	threads="${OLLAMA_NUM_THREAD:-8}"
	harness_name() { echo "harness/${1//:/-}"; }
	for m in "$model" ${embeds//,/ }; do
		echo "harness: pulling $m"
		curl -fsS --max-time 1800 "$OLLAMA_URL/api/pull" \
			-d "$(jq -cn --arg m "$m" '{model: $m, stream: false}')" | jq -r .status
		curl -fsS --max-time 300 "$OLLAMA_URL/api/create" \
			-d "$(jq -cn --arg n "$(harness_name "$m")" --arg m "$m" --argjson t "$threads" \
				'{model: $n, from: $m, parameters: {num_thread: $t}, stream: false}')" | jq -r .status
	done
	chat=$(harness_name "$model")
	embedders=""
	for m in ${embeds//,/ }; do embedders="${embedders:+$embedders,}$(harness_name "$m")"; done
	# Load the chat model before the clock of the first test starts.
	echo "harness: loading $chat"
	curl -fsS --max-time 600 "$OLLAMA_URL/api/generate" \
		-d "$(jq -cn --arg m "$chat" '{model: $m}')" >/dev/null
	# A reply on a CPU can take minutes with nothing printed; say so each
	# minute, or Railway's edge closes the quiet stream.
	# sleep gets no copy of the log's stdout or stderr, so killing the loop
	# leaves nothing holding the stream open when the suite ends.
	(while sleep 60 </dev/null >/dev/null 2>&1; do echo "harness: model suite still running"; done) &
	ticker=$!
	trap 'kill $ticker 2>/dev/null' EXIT
	MITHRANDIR_CONTRACT_OLLAMA_URL="$OLLAMA_URL" \
		MITHRANDIR_CONTRACT_OLLAMA_MODEL="$chat" \
		MITHRANDIR_CONTRACT_OLLAMA_EMBED_MODELS="$embedders" \
		go test -count=1 -timeout 30m -run '^TestContractOllama' -v ./internal/ai/
	;;
plex-journey | perf | providers)
	echo "harness: the $1 suite is not built yet" >&2
	exit 2
	;;
*)
	echo "harness: unknown suite $1" >&2
	exit 2
	;;
esac
