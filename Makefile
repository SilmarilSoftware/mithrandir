# The only commands people, agents and CI run. See AGENTS.md.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -s -w \
	-X github.com/SilmarilSoftware/mithrandir/internal/version.Version=$(VERSION) \
	-X github.com/SilmarilSoftware/mithrandir/internal/version.Commit=$(COMMIT)
IMAGE ?= mithrandir:dev
# Extra docker buildx flags, such as the layer cache CI passes.
BUILDX_FLAGS ?=

.PHONY: dev dev-demo dev-public-demo dev-reset check fmt fmt-check lint repo-check test coverage model model-archive release-smoke contract-plex contract-providers eval-embeddings loadtest harness harness-suite gen gen-check migrate-check web web-deps web-check web-audit secrets build image image-smoke image-scan budgets image-multiarch e2e e2e-plex-real site clean

## dev: run the real setup locally with a live-reloading UI at http://localhost:5173; settings in .env, made on first run
dev:
	scripts/dev.sh

## dev-demo: like dev, against the bundled fake Plex and model with a fresh database
dev-demo:
	scripts/dev.sh demo

## dev-public-demo: the public demo locally: no sign-in, destructive changes refused, a fresh start every hour
dev-public-demo:
	scripts/dev.sh public-demo

## dev-reset: delete the make dev database so the next run starts fresh
dev-reset:
	scripts/dev.sh reset

## check: the gate before every pull request
check: fmt-check lint web-check gen-check test coverage migrate-check

## fmt: format Go code
fmt:
	gofmt -w .

fmt-check:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed on:"; echo "$$out"; exit 1; fi

## lint: go vet and golangci-lint, pinned in go.mod
lint:
	go vet ./...
	go tool golangci-lint run ./...

## repo-check: check the site, Unraid template, harness and build rules without building the app
repo-check:
	go test -race -count=1 .
	go test -race -count=1 -run '^Test(CI|Edge|Distributions)' ./internal/buildtools

## test: Go tests with the race detector (fetches the builtin model first).
## The 20-minute package timeout is headroom for a busy shared runner.
test: model
	go test -race -count=1 -timeout 20m ./...

## coverage: fail unless 90% of the Go statement lines changed since COVERAGE_BASE are run by a test, and product coverage stays at COVERAGE_FLOOR or above
# Runs without -race (make test has it), which takes under a minute. Raise
# the floor when coverage rises; never lower it to get a change through.
COVERAGE_BASE ?= origin/main
COVERAGE_FLOOR ?= 90.0
coverage: model
	@mkdir -p bin
	go test -count=1 -timeout 20m -coverpkg=./... -coverprofile=bin/coverage.out ./...
	go run ./internal/buildtools/cmd/coverage -profile bin/coverage.out -base $(COVERAGE_BASE) -min-changed 90 -floor $(COVERAGE_FLOOR) -markdown bin/coverage.md

## model: fetch the builtin embedding model into models/ and check its pinned sha256
MODEL_DIR ?= models/granite-embedding-small-english-r2
model:
	go run ./internal/ai/cmd/fetchmodel -dir $(MODEL_DIR)

## model-archive: pack the builtin model with its LICENSE and NOTICE for a release; it unpacks to models/ (goreleaser runs it)
MODEL_ARCHIVE ?= bin/release/mithrandir-model-granite-embedding-small-english-r2.tar.gz
model-archive: model
	rm -rf bin/release/stage
	mkdir -p bin/release/stage/models
	cp -R $(MODEL_DIR) bin/release/stage/models/
	cp internal/ai/builtinmodel/LICENSE internal/ai/builtinmodel/NOTICE bin/release/stage/models/$(notdir $(MODEL_DIR))/
	tar -C bin/release/stage -czf $(MODEL_ARCHIVE) models
	rm -rf bin/release/stage

## release-smoke: check a goreleaser snapshot in dist/: every archive, the model archive, and the binary serving the UI with the model
release-smoke:
	scripts/release-smoke.sh dist $(MODEL_ARCHIVE)

## contract-plex: the Plex contract suites; fakeplex unless MITHRANDIR_CONTRACT_PLEX_TOKEN is set (writes also need MITHRANDIR_CONTRACT_PLEX_WRITES=disposable, test server only)
# TESTFLAGS adds go test flags, such as the harness's coverage flags.
TESTFLAGS ?=
contract-plex:
	go test -race -count=1 $(TESTFLAGS) -run '^TestContract' -v ./internal/plex/

## contract-providers: the model provider contract suites; recordings unless a provider key is set
contract-providers:
	go test -race -count=1 -run '^TestContract' -v ./internal/ai/

## eval-embeddings: recall@10 and speed of embedding models (not in CI); builtin by default, add Ollama models to EMBED_MODELS (pull them first)
OLLAMA_URL ?= http://localhost:11434
EMBED_MODELS ?= builtin
eval-embeddings: model
	go run ./internal/index/cmd/embedeval -builtin-dir $(MODEL_DIR) -ollama $(OLLAMA_URL) -models $(EMBED_MODELS) -v

## harness: run SUITE (plex, plex-journey, model, perf, providers) on the Railway test harness; needs HARNESS_URL and HARNESS_KEY (not in required CI)
harness:
	scripts/harness.sh $(SUITE)

## harness-suite: what the harness's run service runs for SUITE inside Railway; not for laptops
harness-suite:
	scripts/harness-suite.sh $(SUITE)

## loadtest: time sync, indexing, search and the API against generated libraries (not in CI); SIZES=5k,50k,200k or 20k+3k (movies+shows), EMBED=fake|builtin, USERS=1|2, LOADTEST_OUT=<dir>
SIZES ?= 5k
EMBED ?= fake
USERS ?= 1
loadtest: model
	CGO_ENABLED=0 GOEXPERIMENT=simd go build -trimpath -o bin/loadtest/mithrandir ./cmd/mithrandir
	CGO_ENABLED=0 GOEXPERIMENT=simd go run ./internal/loadtest/cmd/loadtest -binary bin/loadtest/mithrandir -sizes $(SIZES) -embed $(EMBED) -users $(USERS) -model-dir $(MODEL_DIR) $(if $(LOADTEST_OUT),-out $(LOADTEST_OUT))

## gen: regenerate generated code, tidy modules and refresh THIRD_PARTY_NOTICES (tools pinned in go.mod)
# CI checks notices when the dependency files, generator or notices change.
GEN_NOTICES ?= true
gen:
	@if [ -f sqlc.yaml ]; then go tool sqlc generate; fi
	go run ./internal/httpapi/cmd/openapi -o api/openapi.json
	$(MAKE) --no-print-directory web-deps
	cd web && pnpm run gen:api
	go mod tidy
ifneq ($(GEN_NOTICES),false)
	go run ./internal/buildtools/cmd/notices
endif

.PHONY: notice-modules-check
## notice-modules-check: compare shipped Go modules with the notices without regenerating them
notice-modules-check:
	go run ./internal/buildtools/cmd/notices -check-go-modules

## gen-check: fail when running gen changes a tracked file
gen-check:
	@set -e; before="$$(git diff)"; $(MAKE) --no-print-directory gen; after="$$(git diff)"; \
	if [ "$$before" != "$$after" ]; then \
		echo "generated files are stale; run 'make gen' and commit the result:"; git diff --stat; exit 1; fi

## migrate-check: run every migration from empty, down to zero, then up again
migrate-check:
	@db="$$(mktemp -d)/migrate-check.db"; set -e; \
	for step in up "down-to 0" up; do go tool goose -dir internal/store/migrations sqlite3 "$$db" $$step; done

## web-deps: install web dependencies from the lockfile
web-deps:
	cd web && pnpm install --frozen-lockfile

## web: build the SvelteKit app into internal/web/dist for embedding
web: web-deps
	cd web && pnpm run build
	@# The build empties dist; keep the tracked placeholder go:embed needs.
	touch internal/web/dist/.gitkeep

## web-check: Prettier, ESLint, svelte-check and the unit (component) tests
web-check: web-deps
	cd web && pnpm run lint && pnpm run check && pnpm run test

## web-audit: fail on a high or critical advisory in web/'s shipped dependencies
# Accepted advisories, each with its reason, are in web/pnpm-workspace.yaml.
# It reads the lockfile and asks the npm registry, so it needs the network.
web-audit:
	cd web && pnpm audit --prod --audit-level high

## secrets: scan every commit behind HEAD for leaked tokens and keys (gitleaks, pinned in go.mod; needs the full history). Other branches are not scanned: they get their own check
secrets:
	go tool gitleaks git --redact --no-banner --log-opts=HEAD .

## build: build bin/mithrandir
# GOEXPERIMENT=simd makes the builtin embedder several times faster on amd64,
# as in the image and release builds. Tests run without it. BUILDFLAGS adds
# go build flags, such as -cover for the harness's plex-journey suite.
BUILDFLAGS ?=
build: web
	CGO_ENABLED=0 GOEXPERIMENT=simd go build -trimpath $(BUILDFLAGS) -ldflags "$(LDFLAGS)" -o bin/mithrandir ./cmd/mithrandir

## budgets: rewrite the query budgets (statements per API read) in testdata/budgets/queries.json
budgets:
	MITHRANDIR_UPDATE_BUDGETS=1 go test -count=1 -run TestReadsStayInTheirQueryBudget ./internal/httpapi

## image: build the Docker image
image:
	docker buildx build --load $(BUILDX_FLAGS) --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t $(IMAGE) .

## image-smoke: start the image in demo mode and wait for /readyz
image-smoke:
	scripts/image-smoke.sh $(IMAGE)

## image-scan: fail on a fixable high or critical vulnerability in the image (Grype, pinned in the script)
image-scan:
	scripts/image-scan.sh $(IMAGE)

## image-multiarch: build the image for linux/amd64 and linux/arm64 (needs a buildx builder)
image-multiarch:
	docker buildx build $(BUILDX_FLAGS) --platform linux/amd64,linux/arm64 --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) .

## e2e: build the binary and run Playwright against it, in demo mode and once with no settings against fakeplex
e2e: build
	go build -o bin/fakeplex ./cmd/fakeplex
	cd web && pnpm exec playwright test

## e2e-plex-real: the owner's browser journey against the real Plex test server and a real model (the harness's plex-journey suite)
e2e-plex-real: build
	cd web && PLEX_REAL=1 pnpm exec playwright test --trace off

## site: build the homepage into bin/site for GitHub Pages (pages.yml publishes it); preview with python3 -m http.server -d bin/site
SITE_VERSION ?= $(shell git describe --tags --abbrev=0 2>/dev/null || echo dev)
SITE_URL ?= https://silmarilsoftware.github.io/mithrandir/
site: web-deps
	scripts/site.sh bin/site $(SITE_VERSION) $(SITE_URL)

clean:
	rm -rf bin dist
