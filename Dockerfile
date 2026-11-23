# syntax=docker/dockerfile:1

FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.su[m] ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=none
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w \
      -X github.com/SilmarilSoftware/mithrandir/internal/version.Version=${VERSION} \
      -X github.com/SilmarilSoftware/mithrandir/internal/version.Commit=${COMMIT}" \
    -o /out/mithrandir ./cmd/mithrandir

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/mithrandir /usr/local/bin/mithrandir
VOLUME /config
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/mithrandir"]
