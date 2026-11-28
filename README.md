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
make dev         # the real setup, against your own Plex server
make dev-demo    # bundled fake Plex and model, no Plex needed
make dev-reset   # wipe the make dev database and start setup again
```

Open http://localhost:5173. The terminal prints a setup link when the
database has no users yet; open it to become the admin. Ctrl-C stops
everything.

`make dev` needs no configuration. On the first run it writes `.env`
(gitignored) with a new deployment key, the public URL
http://localhost:5173 and the database path `data/dev.db`. Later runs read
it, so your users, servers and settings survive restarts. Keep `.env`: the
key seals the Plex tokens and API keys in the database. Add any other
`MITHRANDIR_*` setting there; see `internal/config/config.go`. Plex servers
must be reachable at a public address or a `*.plex.direct` URL.

Both run commands start the Go server on 127.0.0.1:8080 and the Vite dev
server on port 5173, which reloads the UI as you save and passes `/api`
through to Go. Go changes need a restart of the command. Use port 5173, not
8080: the server refuses writes from any other origin. `make dev-demo`
starts with a fresh database every run, so each run prints a new setup link.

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

## Security

To report a vulnerability, follow [SECURITY.md](SECURITY.md). Please do not
open a public issue for it.

## Licence

Mithrandir is licensed under the [Apache License 2.0](LICENSE). See
[NOTICE](NOTICE) for attribution and third-party components.
