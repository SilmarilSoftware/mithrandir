# syntax=docker/dockerfile:1

# The web and Go stages run on the build machine's own platform and
# cross-compile, so a multi-arch build needs no emulation.

FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
# Node 25+ no longer bundles corepack, so install it before enabling it.
# corepack then reads the pnpm version from package.json's packageManager.
RUN npm install -g corepack@0.36.0 && corepack enable
COPY web/package.json web/pnpm-lock.yaml web/.npmrc ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
COPY api/openapi.json /src/api/openapi.json
RUN pnpm run build

# The builtin embedding model. Its files
# are not in the repository: fetchmodel downloads them from their pinned
# source and checks each sha256 against internal/ai/builtinmodel/pins.sha256.
# This stage only reruns when the pins or the fetcher change.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS model
WORKDIR /src
COPY go.mod go.su[m] ./
COPY internal/ai/builtinmodel/ ./internal/ai/builtinmodel/
COPY internal/ai/cmd/fetchmodel/ ./internal/ai/cmd/fetchmodel/
RUN go run ./internal/ai/cmd/fetchmodel -dir /out/model \
 && cp internal/ai/builtinmodel/LICENSE internal/ai/builtinmodel/NOTICE /out/model/

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.su[m] ./
RUN go mod download
COPY . .
COPY --from=web /src/internal/web/dist ./internal/web/dist
ARG VERSION=dev
ARG COMMIT=none
ARG TARGETOS
ARG TARGETARCH
# The build cache is deleted in the same step, so this layer holds only the
# binary. Otherwise every main push exported about 450 MB of build cache that
# no later build can reuse (the COPY above changes on every commit) to the
# Actions cache. A cache mount would also work, but Railway requires its own
# id prefix on cache mounts.
# GOEXPERIMENT=simd makes the builtin embedder several times faster on amd64;
# other architectures build with it and run the plain Go code.
RUN CGO_ENABLED=0 GOEXPERIMENT=simd GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w \
      -X github.com/SilmarilSoftware/mithrandir/internal/version.Version=${VERSION} \
      -X github.com/SilmarilSoftware/mithrandir/internal/version.Commit=${COMMIT}" \
    -o /out/mithrandir ./cmd/mithrandir \
 && go clean -cache \
 && mkdir -p /out/config

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/mithrandir /usr/local/bin/mithrandir
# /config is owned by the nonroot user (65532) so a fresh volume is writable,
# also when the container is started with --user 65532.
COPY --from=build --chown=65532:65532 /out/config /config
COPY --from=model /out/model /usr/share/mithrandir/models/granite-embedding-small-english-r2
# Mithrandir's licence and notice, and the licences of everything compiled
# into the binary or bundled into its web interface (make gen writes
# THIRD_PARTY_NOTICES).
COPY LICENSE NOTICE THIRD_PARTY_NOTICES /usr/share/doc/mithrandir/
# The server listens on :8080 by default, or on $PORT when a platform sets it.
ENV MITHRANDIR_DATABASE_PATH=/config/mithrandir.db
ENV MITHRANDIR_MODELS_BUILTIN_DIR=/usr/share/mithrandir/models/granite-embedding-small-english-r2
# PUID, PGID and UMASK work as in Unraid and linuxserver.io images. The
# container starts as root only so the binary can give /config to PUID:PGID;
# it then switches to that user before it reads its settings or opens a file
# or a port, so it never serves as root. With --user it starts as that user
# and leaves /config alone.
ENV PUID=65532 PGID=65532
USER 0:0
# No VOLUME instruction: Railway rejects it, and homelab users mount /config
# themselves (docker run -v ...:/config).
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/mithrandir"]
