# Mithrandir

A self-hosted Plex assistant for homelab admins. It reads a Plex server's movie
libraries, uses an AI model to propose collections and playlists, and writes to
Plex only after a person approves.

This repository is the rebuild. The proof of concept lives in
`SilmarilSoftware/mithrandir-poc` and is read-only reference.

## Run it locally

You need Go (the version in `go.mod`), Node 22 and pnpm (`corepack enable`
gives you the pinned one).

```sh
make dev        # demo mode: bundled fake Plex and model, no config needed
make dev-plex   # the same against your real Plex server
```

Open http://localhost:5173. The terminal prints a setup link when the
database has no users yet; open it to become the admin. Ctrl-C stops
everything.

`make dev` runs the Go server on 127.0.0.1:8080 and the Vite dev server on
port 5173, which reloads the UI as you save and passes `/api` through to Go.
Go changes need a restart of the command. Use port 5173, not 8080: the
server refuses writes from any other origin.

Demo mode starts with a fresh database every run, so each run prints a new
setup link. `make dev-plex` keeps its database in `data/dev.db` and reads its
settings from `.env`, which it creates on the first run with a new deployment
key and the public URL set to http://localhost:5173. Keep `.env`: the key
seals the Plex tokens and API keys in the database. Add any other
`MITHRANDIR_*` setting there; see `internal/config/config.go`. Plex servers
must be reachable at a public address or a `*.plex.direct` URL.

### Run the built binary

```sh
make build                 # builds the web UI, then bin/mithrandir with it embedded
bin/mithrandir --demo      # serves everything on http://127.0.0.1:8080
```

A plain `go build` leaves the UI out, and the binary then answers every page
with a message to run `make web`. The API still works without the UI.

The database defaults to `data/mithrandir.db` under the current directory
(demo mode uses a temporary one). Set `MITHRANDIR_DATABASE_PATH` to choose
another. Every setting has a `MITHRANDIR_*` variable; see
`internal/config/config.go`.
