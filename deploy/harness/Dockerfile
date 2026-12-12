# The test harness's run service (cmd/mithrandirtest), deployed in Railway's
# `production` environment beside the test Plex. Suites run `make` and `go`
# from the uploaded tree, so the image keeps the Go toolchain, make and git,
# plus curl and jq for the scripts, and warms the module cache once at build
# time. The plex-journey suite builds the web app and drives it in a browser,
# so the image also holds Node 22, the pnpm web/package.json pins, a warm
# pnpm store and Playwright's Chromium with its system libraries.
FROM node:22-bookworm-slim AS node

FROM golang:1.27-bookworm
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
ENV COREPACK_HOME=/opt/corepack \
	COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
	PLAYWRIGHT_BROWSERS_PATH=/opt/playwright
RUN apt-get update \
	&& apt-get install -y --no-install-recommends make git ca-certificates curl jq \
	&& rm -rf /var/lib/apt/lists/* \
	&& ln -s ../lib/node_modules/corepack/dist/corepack.js /usr/local/bin/corepack \
	&& corepack enable pnpm \
	&& useradd --create-home harness \
	&& install -d -o harness "$COREPACK_HOME" "$PLAYWRIGHT_BROWSERS_PATH"
USER harness
ENV GOPATH=/home/harness/go
WORKDIR /home/harness/src
COPY --chown=harness go.mod go.sum ./
RUN go mod download
# The web app's dependencies, without its scripts (the source is not here):
# this fills the pnpm store each run installs from, and brings the pinned
# Playwright, which downloads its Chromium.
COPY --chown=harness web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./web/
RUN cd web \
	&& pnpm install --frozen-lockfile --ignore-scripts \
	&& pnpm exec playwright install chromium
# Chromium's system libraries need root.
USER root
RUN cd web \
	&& pnpm exec playwright install-deps chromium \
	&& rm -rf /var/lib/apt/lists/*
USER harness
COPY --chown=harness cmd/mithrandirtest ./cmd/mithrandirtest
RUN CGO_ENABLED=0 go build -trimpath -o /home/harness/mithrandirtest ./cmd/mithrandirtest
CMD ["/home/harness/mithrandirtest"]
