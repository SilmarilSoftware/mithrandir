# Contributing

Thanks for your interest in Mithrandir. It is a small project with one
maintainer and a lot of help from AI agents, so here is how outside
contributions fit in.

## Run it locally

You need Go 1.27, Node 22.17 or later with pnpm, and `make`.

```sh
make dev         # the real setup, against your own Plex server
make dev-demo    # bundled fake Plex and model, no Plex needed
make dev-reset   # wipe the make dev database and start setup again
make check       # everything CI checks: format, lint, generated code, tests
```

Open http://localhost:5173. When the database has no users yet, sign in with
the Plex account that owns your Plex server to become the admin. Ctrl-C
stops everything.

`make dev` needs no configuration. On the first run it writes `.env`
(gitignored) with a new deployment key, the public URL
http://localhost:5173 and the database path `data/dev.db`. Later runs read
it, so your users, servers and settings survive restarts. Keep `.env`: the
key seals the Plex tokens and API keys in the database. Add any other
`MITHRANDIR_*` setting there.

Both run commands start the Go server on 127.0.0.1:8080 and the Vite dev
server on port 5173, which reloads the UI as you save and passes `/api`
through to Go. Go changes need a restart of the command. Use port 5173, not
8080: the server refuses writes from any other origin. `make dev-demo`
starts with a fresh database every run, so each run starts at setup: sign in
as Demo Owner to become the admin.

Before you change anything, read [AGENTS.md](AGENTS.md) for the commands and
rules, and [docs/architecture.md](docs/architecture.md),
[docs/testing.md](docs/testing.md) and [docs/ui.md](docs/ui.md) for how it
is built, tested and designed.

## Issues

- **Bugs:** open a bug report. Say what happened, the version, and how you
  run it.
- **Ideas:** open an issue and describe the problem you want solved before
  the solution.
- **Security problems:** never in a public issue. Follow
  [SECURITY.md](SECURITY.md).

New issues are labelled `triage`. The maintainer reads them and, for work we
take on, writes a new issue in the repository's own format. That is the one
the work happens on, and it links back to yours.

## Pull requests

- Open an issue first for anything bigger than a typo, so we can agree on the
  change before you spend time on it.
- Follow `AGENTS.md`: it holds the rules every change must keep, the commands
  (`make check` must pass), and the layout. `docs/architecture.md`,
  `docs/testing.md` and `docs/ui.md` say how the app is built, tested and
  designed.
- Fill in the pull request template. The description is the decision record,
  so say why, not only what.
- Pull requests from forks run CI after the maintainer approves the run, and
  the maintainer reviews and merges them.

By contributing you agree that your contribution is licensed under the
[Apache License 2.0](LICENSE), the same as the project.
