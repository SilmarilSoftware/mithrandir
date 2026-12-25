#!/usr/bin/env bash
# What the harness's run service runs for each suite, inside Railway, from
# the uploaded tree. The service's environment holds the test servers'
# addresses and tokens; nothing here prints them.
set -euo pipefail

harness_name() { echo "harness/${1//:/-}"; }

# ollama_setup posts JSON $2 to Ollama's $1, giving each try $3 seconds. Railway
# can put Ollama to sleep in the second a suite starts: on 2026-12-25 it
# answered the first request and dropped the next (#694). Waking takes about
# 10 seconds, so try for half a minute. Only the setup uses this; the tests
# never repeat a request.
ollama_setup() {
	local i
	for i in $(seq 6); do
		curl -fsS --max-time "$3" "$OLLAMA_URL$1" -d "$2" && return 0
		[ "$i" = 6 ] && return 1
		echo "harness: Ollama did not take $1; trying again in 5s" >&2
		sleep 5
	done
}

# Ollama is private, sleeps when idle and wakes on the first request. Pulling
# a model it already has only checks it, so this is quick after the first
# run; the models live on its volume. Sets chat and embedders to the names the
# suites use, and check to the pull that start_ticker repeats.
prepare_models() {
	: "${OLLAMA_URL:?the harness needs OLLAMA_URL}"
	local model="${OLLAMA_MODEL:-qwen3:1.7b}"
	local embeds="${OLLAMA_EMBED_MODELS:-embeddinggemma,qwen3-embedding:0.6b}"
	local i m
	for i in $(seq 30); do
		curl -fsS --max-time 10 "$OLLAMA_URL/api/version" >/dev/null && break
		[ "$i" = 30 ] && { echo "harness: Ollama did not answer" >&2; exit 1; }
		sleep 5
	done
	# llama.cpp sizes its thread pool from the host's cores (96 on Railway),
	# not the container's CPU limit, and 48 threads on 8 vCPUs crawl. So each
	# model is copied as harness/<name> with its own num_thread: half the limit
	# of 8. The threads wait for each other at every step, so on a busy host
	# one that loses its CPU holds up the rest. Measured in turns on
	# 2026-12-23, 4 threads wrote about twice the tokens a second that 8 did
	# (#692).
	local threads="${OLLAMA_NUM_THREAD:-4}"
	for m in "$model" ${embeds//,/ }; do
		echo "harness: pulling $m"
		ollama_setup /api/pull "$(jq -cn --arg m "$m" '{model: $m, stream: false}')" 1800 | jq -r .status
		ollama_setup /api/create "$(jq -cn --arg n "$(harness_name "$m")" --arg m "$m" --argjson t "$threads" \
			'{model: $n, from: $m, parameters: {num_thread: $t}, stream: false}')" 300 | jq -r .status
	done
	chat=$(harness_name "$model")
	check=$(jq -cn --arg m "$model" '{model: $m, stream: false}')
	embedders=""
	for m in ${embeds//,/ }; do embedders="${embedders:+$embedders,}$(harness_name "$m")"; done
	# Load the chat model before the clock of the first test starts.
	echo "harness: loading $chat"
	ollama_setup /api/generate "$(jq -cn --arg m "$chat" '{model: $m}')" 600 >/dev/null
}

# A reply on a CPU can take minutes with nothing printed; say so each minute,
# or Railway's edge closes the quiet stream.
#
# Railway also puts Ollama to sleep 5 to 10 minutes after the last packet
# Ollama sends out, and its answers to the suite on the private network do
# not count: only its pulls from the registry do. On 2026-12-16 it stopped
# Ollama in the middle of the journey's chat reply, 7 minutes after the
# suite's pulls (#660). So each minute Ollama checks the chat model with its
# registry too, which for a model it has fetches only the manifest. Run after
# prepare_models.
#
# Neither sleep nor curl gets a copy of the log's stdout or stderr, so killing
# the loop leaves nothing holding the stream open when the suite ends.
start_ticker() {
	(while sleep 60 </dev/null >/dev/null 2>&1; do
		echo "harness: $1 suite still running"
		curl -fsS --max-time 30 "$OLLAMA_URL/api/pull" -d "$check" </dev/null >/dev/null 2>&1 ||
			echo "harness: Ollama did not check its model, so Railway may put it to sleep"
	done) &
	ticker=$!
	trap 'kill $ticker 2>/dev/null' EXIT
}

# model_speed prints how many tokens a second the chat model generates now,
# timed on a short reply, and fails if Ollama does not answer in $1 seconds.
model_speed() {
	curl -fsS --max-time "$1" "$OLLAMA_URL/api/generate" -d "$(jq -cn --arg m "$chat" '{model: $m,
		prompt: "Count from one to one hundred in words.", stream: false,
		options: {num_predict: 64, temperature: 0}}')" |
		jq -r 'if (.eval_duration // 0) > 0 then .eval_count * 1e9 / .eval_duration | floor else 0 end'
}

# Railway's hosts are shared, and on a busy one the chat model generates a
# fraction of its usual speed. On 2026-12-18 it managed 2 to 7 tokens a
# second where the week's other runs managed 14 to 43, and the journey's
# tools check timed out (#667); the job log showed only that timeout. The
# journey needs about 8 tokens a second to fit its waits. So time a short
# reply first. On a slow host, measure twice more a minute apart, which rides
# out a short spell, then stop with a `harness: not ready` line that names the
# host. A longer wait would not fit Railway's 15-minute stream, so on that line
# scripts/harness.sh waits and sends the suite again. Run after start_ticker,
# which keeps Ollama awake while this waits.
check_model_speed() {
	local floor="${OLLAMA_MIN_TOKENS_PER_SEC:-8}" rate i
	for i in 1 2 3; do
		rate=$(model_speed 120) || rate=""
		if [ -z "$rate" ]; then
			echo "harness: Ollama did not answer the speed check"
		else
			echo "harness: $chat generates $rate tokens a second; the journey needs $floor"
			[ "$rate" -ge "$floor" ] && return 0
		fi
		[ "$i" = 3 ] || sleep 60
	done
	if [ -z "$rate" ]; then
		echo "harness: not ready: Ollama did not answer::Ollama did not answer the harness's last speed check, though it had just loaded the chat model."
	else
		echo "harness: not ready: Railway's host is too slow::Ollama generated $rate tokens a second, under the $floor the journey needs, for two minutes. Railway's shared host was busy, so the journey would have timed out; Mithrandir was not at fault. Run the harness again later."
	fi
	exit 1
}

# A host can also slow down once the journey runs: on 2026-12-25 the check
# read 16 tokens a second and the chat got 3 (#694). So when the journey fails,
# time one more reply at once. Under the floor, the failure says nothing about
# Mithrandir, and the same line has scripts/harness.sh run the journey again.
# On a host that is fast enough the failure stands. Only one short reply: the
# journey may have used 12 of the stream's 15 minutes.
check_slow_failure() {
	local floor="${OLLAMA_MIN_TOKENS_PER_SEC:-8}" rate
	rate=$(model_speed 60) || rate=0
	if [ "$rate" -ge "$floor" ]; then
		echo "harness: the journey failed, and the host is not to blame: $chat generates $rate tokens a second"
	else
		echo "harness: not ready: Railway's host is too slow::The journey failed, and right after it Ollama generated $rate tokens a second, under the $floor the journey needs. Railway's shared host was busy, so this does not show whether Mithrandir was at fault. Run the harness again later."
	fi
}

# The test server has no public address and advertises none of its own:
# Mithrandir reaches it as it reaches a home server behind NAT, through the
# connections plex.tv lists. Plex keeps a custom address in its preferences
# on the volume, so clear it here rather than trust the service's variables.
private_plex() {
	curl -fsS --max-time 30 -X PUT -H @- "$PLEX_TEST_URL/:/prefs?customConnections=" \
		<<<"X-Plex-Token: $PLEX_TEST_OWNER_TOKEN" >/dev/null
}

# Each suite but perf runs with coverage on, so the report shows what real
# Plex and real models reach. report_coverage prints a suite's product
# coverage per package as a notice on the GitHub run, and the blocks that ran
# in a folded group of the log. Coverage never fails a suite. perf stays
# uninstrumented: coverage slows what it times.
cover_dir="$PWD/bin/harness-coverage"
mkdir -p "$cover_dir"
report_coverage() {
	go run ./internal/buildtools/cmd/coverage -profile "$2" -packages \
		-notice "Harness coverage: $1" -blocks "$1" ||
		echo "harness: could not report the $1 suite's coverage" >&2
}

# all_blocks writes every product block, none run, to all.out, so a go test
# suite counts against all product code, not only the packages its tests
# link: a test binary of cmd/mithrandir links it all, and here runs nothing.
# It takes the suite's go test flags, to reuse the suite's build cache.
all_blocks() {
	go test -count=1 "$@" -coverpkg=./... -coverprofile="$cover_dir/all.out" -run '^$' ./cmd/mithrandir/ >/dev/null ||
		echo "harness: could not list every product block" >&2
}

case "${1:?usage: make harness-suite SUITE=<suite>}" in
plex)
	private_plex
	scripts/plex-test-health.sh
	go run ./cmd/plexseed -server "$PLEX_TEST_URL"
	# The disposable write suites create and delete mithrandir-test-* items on
	# the test server only.
	MITHRANDIR_CONTRACT_PLEX_TOKEN="$PLEX_TEST_OWNER_TOKEN" \
		MITHRANDIR_CONTRACT_PLEX_SERVER="$PLEX_TEST_SERVER" \
		MITHRANDIR_CONTRACT_PLEX_WRITES=disposable \
		make contract-plex TESTFLAGS="-coverpkg=./... -coverprofile=$cover_dir/plex.out"
	all_blocks -race
	report_coverage plex "$cover_dir/plex.out,$cover_dir/all.out"
	;;
model)
	prepare_models
	start_ticker model
	MITHRANDIR_CONTRACT_OLLAMA_URL="$OLLAMA_URL" \
		MITHRANDIR_CONTRACT_OLLAMA_MODEL="$chat" \
		MITHRANDIR_CONTRACT_OLLAMA_EMBED_MODELS="$embedders" \
		go test -count=1 -timeout 30m -coverpkg=./... -coverprofile="$cover_dir/model.out" \
		-run '^TestContractOllama' -v ./internal/ai/
	all_blocks
	report_coverage model "$cover_dir/model.out,$cover_dir/all.out"
	;;
plex-journey)
	# The owner's browser journey (web/e2e/plex-real.spec.ts) with nothing
	# fake: Mithrandir built from the uploaded tree, not in demo mode and
	# started by Playwright for this run only, the test Plex and the private
	# Ollama.
	private_plex
	scripts/plex-test-health.sh
	go run ./cmd/plexseed -server "$PLEX_TEST_URL"
	prepare_models
	start_ticker plex-journey
	check_model_speed
	mkdir -p "$cover_dir/plex-journey"
	make web-deps >/dev/null
	# The image holds Playwright's Chromium; this downloads one only if web/
	# moved to a newer Playwright since the image was built.
	(cd web && pnpm exec playwright install chromium)
	PLEX_REAL_OLLAMA_URL="$OLLAMA_URL" \
		PLEX_REAL_CHAT_MODEL="$chat:latest" \
		PLEX_REAL_EMBED_MODEL="${embedders%%,*}:latest" \
		PLEX_REAL_RUN_ID="harness$(date +%s)" \
		GOCOVERDIR="$cover_dir/plex-journey" \
		CI=1 make e2e-plex-real BUILDFLAGS="-cover -coverpkg=./..." || {
		check_slow_failure
		exit 1
	}
	# The binary links all product code, so its profile lists every block.
	if go tool covdata textfmt -i="$cover_dir/plex-journey" -o="$cover_dir/plex-journey.out"; then
		report_coverage plex-journey "$cover_dir/plex-journey.out"
	else
		echo "harness: the plex-journey suite recorded no coverage" >&2
	fi
	;;
perf)
	# The load test at one size on this fixed-size service. The report's raw
	# numbers follow the Markdown between two marker lines, so railway-test-harness.yml can
	# compare them with earlier nights (internal/loadtest/cmd/perfcheck).
	out=bin/loadtest/harness
	make loadtest SIZES="${PERF_SIZES:-50k}" LOADTEST_OUT="$out"
	cat "$out/report.md"
	echo "harness: report.json begins"
	cat "$out/report.json"
	echo
	echo "harness: report.json ends"
	;;
providers)
	echo "harness: the $1 suite is not built yet" >&2
	exit 2
	;;
*)
	echo "harness: unknown suite $1" >&2
	exit 2
	;;
esac
