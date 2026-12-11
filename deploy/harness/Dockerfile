# The test harness's run service (cmd/mithrandirtest), deployed in Railway's
# `production` environment beside the test Plex. Suites run `make` and `go`
# from the uploaded tree, so the image keeps the Go toolchain, make and git,
# plus curl and jq for scripts/plex-test-health.sh, and warms the module
# cache once at build time.
FROM golang:1.27-bookworm
RUN apt-get update \
	&& apt-get install -y --no-install-recommends make git ca-certificates curl jq \
	&& rm -rf /var/lib/apt/lists/* \
	&& useradd --create-home harness
USER harness
ENV GOPATH=/home/harness/go
WORKDIR /home/harness/src
COPY --chown=harness go.mod go.sum ./
RUN go mod download
COPY --chown=harness cmd/mithrandirtest ./cmd/mithrandirtest
RUN CGO_ENABLED=0 go build -trimpath -o /home/harness/mithrandirtest ./cmd/mithrandirtest
CMD ["/home/harness/mithrandirtest"]
