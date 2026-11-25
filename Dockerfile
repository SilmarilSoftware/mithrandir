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
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w \
      -X github.com/SilmarilSoftware/mithrandir/internal/version.Version=${VERSION} \
      -X github.com/SilmarilSoftware/mithrandir/internal/version.Commit=${COMMIT}" \
    -o /out/mithrandir ./cmd/mithrandir \
 && go clean -cache \
 && mkdir -p /out/config

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/mithrandir /usr/local/bin/mithrandir
# /config is owned by the nonroot user (65532) so a fresh volume is writable.
COPY --from=build --chown=65532:65532 /out/config /config
# The server listens on :8080 by default, or on $PORT when a platform sets it.
ENV MITHRANDIR_DATABASE_PATH=/config/mithrandir.db
USER 65532:65532
# No VOLUME instruction: Railway rejects it, and homelab users mount /config
# themselves (docker run -v ...:/config).
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/mithrandir"]
