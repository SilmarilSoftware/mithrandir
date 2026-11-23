# Mithrandir

A self-hosted Plex assistant for homelab admins. It reads a Plex server's movie
libraries, uses an AI model to propose collections and playlists, and writes to
Plex only after a person approves.

This repository is the rebuild. The proof of concept lives in
`SilmarilSoftware/mithrandir-poc` and is read-only reference.

## Run it locally

You need Go (the version in `go.mod`), Node 22 and pnpm.

```sh
make build                 # builds the web UI, then bin/mithrandir with it embedded
bin/mithrandir --demo      # bundled fake Plex and model; no config needed
```

Open http://127.0.0.1:8080. A plain `go build` leaves the UI out, and the
binary then answers every page with a message to run `make web`. The API still
works without the UI.

The database defaults to `data/mithrandir.db` under the current directory. Set
`MITHRANDIR_DATABASE_PATH` to use a fresh one, for example
`MITHRANDIR_DATABASE_PATH=/tmp/m.db bin/mithrandir --demo`. Every setting has a
`MITHRANDIR_*` variable; see `internal/config/config.go`.
