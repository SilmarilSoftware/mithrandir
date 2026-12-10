# Mithrandir

A self-hosted assistant for Plex. Mithrandir reads your Plex server's movie
libraries, uses an AI model to propose collections and playlists, and writes
to Plex only after a person approves.

- **Auto-categorize.** When you ask, it groups your films into proposed
  collections for you to review, and can look again after each sync.
- **Chat with your library.** Ask for "silent comedies" or "something like
  Arrival" and turn the answer into a collection or playlist.
- **You stay in charge.** Nothing reaches Plex until you approve it. Server
  owners manage collections; people you share with manage their own
  playlists.
- **Stays fresh.** A scheduled sync, and optionally a Plex webhook, picks up
  new films. You can let a collection take in new films that fit it.
- **Any model.** Ollama or another local server, Anthropic, OpenAI or
  OpenRouter. Search embeddings run inside Mithrandir by default, so your
  library never has to leave the box for them.
- **One container.** A single Go binary with the web interface and a SQLite
  database. No Postgres, no Redis.

Mithrandir has not had its first release yet. Expect rough edges.

## Try the demo

The demo runs against a bundled fake Plex server and model, so it needs no
setup and touches nothing real:

```sh
docker run --rm -p 8080:8080 -e MITHRANDIR_DEMO=true ghcr.io/silmarilsoftware/mithrandir:latest
```

Open http://localhost:8080 and sign in as the demo owner.

The image is published to `ghcr.io/silmarilsoftware/mithrandir`: `latest`
and a version tag with each release, and `edge` from every change merged to
main. Edge gets new features first and may break; use `latest` for a steady
install. You can also build it yourself from a clone with `make image`, which
tags it `mithrandir:dev`.

## Install with Docker

You need:

- A Plex Media Server and the Plex account that owns it. Shared users can
  sign in too once the owner has set things up.
- An address to open it at. At home that is just `http://<server IP>:8080`,
  such as `http://192.168.1.10:8080`, or a LAN name such as
  `http://tower.local:8080`. For access from outside your home, use HTTPS
  through a reverse proxy or a Cloudflare Tunnel (see
  [HTTPS and reverse proxies](#https-and-reverse-proxies)).
- A model for chat and categorizing: Ollama on your network, or an API key
  for Anthropic, OpenAI or OpenRouter. You add it in the web interface after
  setup.

### 1. Start the container

With Docker Compose, save this as `compose.yaml`:

```yaml
services:
  mithrandir:
    image: ghcr.io/silmarilsoftware/mithrandir:latest
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      - mithrandir-config:/config

volumes:
  mithrandir-config:
```

Then run `docker compose up -d`. Or with plain Docker:

```sh
docker volume create mithrandir-config
docker run -d --name mithrandir --restart unless-stopped \
  -p 8080:8080 \
  -v mithrandir-config:/config \
  ghcr.io/silmarilsoftware/mithrandir:latest
```

The image runs as the non-root user 65532 and keeps everything in `/config`:
the database and `deployment.key`, which Mithrandir generates on the first
start and which encrypts the Plex tokens and API keys it stores.
A named volume just works. To bind-mount a host folder instead, make it
writable by that user (`sudo chown 65532:65532 /path/to/config`), or run the
container as the folder's owner with `user: "1000:1000"` in Compose or
`--user 1000:1000` with Docker.

The image is built for `linux/amd64` and `linux/arm64`.

### 2. Become the admin

Open Mithrandir at its IP address, such as `http://192.168.1.10:8080`, and
sign in with the Plex account that owns your Plex server. The first server
owner to sign in becomes the admin; any other Plex account is turned away
until the admin invites it. The address you set it up at becomes the one
people sign in at, and Mithrandir refuses changes from any other address.
Add more later under **Settings › Network**.

For safety, a fresh install is set up from its IP address or a home network
name (such as `tower.local` or `unraid`), never a public name such as
`mithrandir.example.com`: a web page you visit could otherwise point a
public name at your server and set it up before you do. Set up at the IP
address first, then add the public name, or set
`MITHRANDIR_SERVER_PUBLIC_URL`.

### 3. Connect Plex and pick a model

The welcome page walks you through the rest, and you can change all of it
later under **Settings**:

1. Connect your Plex server and choose which movie libraries to use. The
   first sync starts straight away.
2. Add a model provider and pick a model for **Chat** and for
   **Categorize** (later, under **Settings › AI models**). Each job shows a
   suggested model for the provider you add. **Embed** (the search index)
   already uses the built-in model.
3. Open **Review** to see the proposed collections, approve the ones you
   like, and apply them to Plex.

To let other people in, create an invite link under **Settings › People**
(it lasts 24 hours). People you share a Plex library with sign in through it
with their own Plex account and build their own playlists.

## Configuration

You configure Mithrandir in the app. A few environment variables remain for
what has to be known before the database opens. None is required.

| Variable | Default | What it does |
| --- | --- | --- |
| `MITHRANDIR_SERVER_PUBLIC_URL` | none | Fixes the address people open Mithrandir at, such as `https://mithrandir.example.com`, instead of learning it at setup. Must be HTTPS, except plain HTTP on a home network address (see [Plain HTTP at home](#plain-http-at-home)). It is also the way back in if you lock yourself out of Settings › Network: set it to an address you can reach, restart, and fix the list. |
| `MITHRANDIR_DEPLOYMENT_KEY` | none | Base64 of 32 random bytes (`openssl rand -base64 32`). Without it, the key is read from `deployment.key` beside the database, which is generated on the first start. Set it to keep the key out of your `/config` backup. |
| `MITHRANDIR_SERVER_ADDRESS` | `:8080` | Where the server listens inside the container. `PORT` also works, for hosting platforms. |
| `MITHRANDIR_SERVER_TRUSTED_PROXIES` | none | Comma-separated IPs or CIDRs of your reverse proxies. Usually you set these in **Settings › Network** instead; when this is set, it replaces that list and the page is read-only. |
| `MITHRANDIR_DATABASE_PATH` | `/config/mithrandir.db` in Docker | The SQLite file. |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | none | Send traces, metrics and logs over OTLP/HTTP to this base URL, such as `http://otel-collector:4318`. The other standard `OTEL_EXPORTER_OTLP_*` variables apply too. |
| `MITHRANDIR_DEMO` | `false` | Run the demo against the bundled fakes. |

There is no config file: everything else is set in the app. Startup fails
with a message naming every bad variable, and a variable Mithrandir no
longer reads logs a warning naming what replaced it.

Model providers and API keys are not configuration. Admins add them in the
web interface, and keys are stored encrypted with the deployment key.

## Plain HTTP at home

At home you need no proxy: open Mithrandir at `http://<server IP>:<port>`.
Plain HTTP works when the host is a private IP (such as `192.168.x.x` or
`10.x.x.x`), `localhost`, a single-label name such as `tower`, or a name
ending in `.local`, `.lan`, `.home.arpa` or `.internal`. Every other address
must be HTTPS. Settings › Network marks plain-HTTP addresses "Not
encrypted": anyone on your network can read what is sent there, sign-in
included, so use HTTPS for anything reachable from outside your home.

## HTTPS and reverse proxies

For access from outside your home, run Mithrandir behind the reverse proxy
you already use (Caddy, Traefik, Nginx Proxy Manager, SWAG and so on), or a
Cloudflare Tunnel, and add that HTTPS address under **Settings › Network**
(set up a fresh install at its IP address first). Mithrandir refuses changes
that come from any address not on that list.
It takes HTTPS from the address, not from the connection, so a
proxy that talks plain HTTP to Mithrandir is fine.

Your proxy must pass the original `Host` header through. One that rewrites
it (cloudflared's `httpHostHeader`, or Nginx's
`proxy_set_header Host localhost`) makes Mithrandir fall back to plain cookie
names without HSTS, and it logs this once.

Also add your proxy's address under **Trusted proxies** in **Settings ›
Network**, so sign-in limits and `/metrics` see each visitor's own address.
Open the page through the proxy and it offers the proxy's address to add. Live
progress uses server-sent events, so turn off response buffering for
Mithrandir if your proxy buffers by default (in Nginx, `proxy_buffering off`).

A Caddy example:

```
mithrandir.example.com {
    reverse_proxy mithrandir:8080
}
```

### Cloudflare Tunnel

Cloudflare serves HTTPS, and cloudflared talks plain HTTP to Mithrandir:

1. Point the tunnel's public hostname, such as `mithrandir.example.com`, at
   `http://mithrandir:8080` (or the server's IP and port).
2. Keep cloudflared's `Host` header: leave **HTTP Host Header**
   (`httpHostHeader`) empty.
3. Add `https://mithrandir.example.com` under **Settings › Network**.
4. Under **Trusted proxies** on the same page, add the network cloudflared
   runs on, such as its Docker network `172.18.0.0/16`, or press **Trust
   private networks** if its address changes when it restarts.

### Locked out

If you remove the address you use, or your proxy's name changes, set
`MITHRANDIR_SERVER_PUBLIC_URL` to an address you can open, restart, and sign
in there. While it is set it is the only address; fix the list under
**Settings › Network**, then unset it and restart.

Mithrandir reaches your Plex server through the addresses Plex itself
publishes, the `*.plex.direct` HTTPS names, so it works on the same network
as Plex without extra setup.

## AI models

Add providers under **Settings › AI models**. Each of the three jobs can use a
different provider and model:

| Job | Used for | Good fit |
| --- | --- | --- |
| Chat | Conversations with tools | The strongest model you are happy to pay for or run |
| Categorize | Bulk proposals when you ask (or after each sync, if turned on) | A cheaper or local model |
| Embed | The search index | The built-in model (the default) |

Providers:

- **Ollama.** Pick the Ollama preset and set its base URL to where Ollama
  listens, such as `http://ollama:11434` in the same Compose project or
  `http://192.168.1.20:11434` on your network. Choose your hardware tier
  (a CPU or 4 GB GPU, an 8 GB GPU, or 16 GB and up) and Mithrandir suggests a
  model that fits. Pull the model in Ollama first (`ollama pull <model>`).
  Any other OpenAI-compatible server, such as llama.cpp, LM Studio, vLLM or
  LocalAI, works through "Other OpenAI-compatible server".
- **Anthropic.** Paste an API key from the Anthropic Console. Anthropic has no
  embedding models, so keep the built-in model (or Voyage AI) for Embed.
- **OpenAI.** Paste an API key.
- **OpenRouter.** Paste an API key. The model list shows which models support
  tools and structured output.
- **Voyage AI.** Embeddings only, if you would rather not use the built-in
  model.

Press **Test** on a provider before using it: it checks that the model can
call tools and answer in the shape Mithrandir needs. You can set a monthly
token cap per provider.

A cloud provider receives film titles, summaries, cast and your chat
messages. No film data goes to a model host until you add one. The built-in
embedding model
([granite-embedding-small-english-r2](https://huggingface.co/ibm-granite/granite-embedding-small-english-r2)
by IBM, Apache 2.0) runs inside the container on the CPU.

## Keeping libraries fresh

Mithrandir syncs each Plex server every 6 hours by default. An admin can
change that, or turn the schedule off, in Settings › Libraries, and you can
sync by hand from the interface. (`MITHRANDIR_SYNC_INTERVAL` is no longer
read; if it is still set, startup logs a warning.)

With Plex Pass you can also have Plex tell Mithrandir about new films as soon
as it adds them:

1. In Mithrandir, open **Settings › Plex servers** and copy the URL on the
   **Plex webhook** card.
2. In Plex Web, open **Settings › Webhooks**, choose **Add Webhook**, paste
   the URL and save.

Plex has to be able to reach Mithrandir's public URL for this. The URL holds
a secret; use **Rotate** on the card if it leaks.

After each sync, Mithrandir checks new films against your existing
collections and proposes additions for you to review. On a collection's page
you can turn on **Add new films that fit automatically**, so the next film in
a series joins its collection without asking. The rule only adds new films,
only to that collection, and you can turn it off whenever you like.

## Monitoring

- `GET /healthz` answers when the process is up; `GET /readyz` answers when
  the database is ready. Point Uptime Kuma or your load balancer at
  `/readyz`.
- Turn on Prometheus metrics in **Settings › Monitoring**, and Prometheus can
  scrape `/metrics`. Make a token there to scrape from anywhere; it is shown
  once. Without a token, only localhost and your trusted proxies can read
  it. The page gives you this job to copy:

  ```yaml
  scrape_configs:
    - job_name: mithrandir
      scheme: http
      authorization:
        credentials: <your token>
      static_configs:
        - targets: ["mithrandir:8080"]
  ```

- With an OTLP endpoint set, traces, metrics and logs go to your collector
  (Grafana Alloy, the OpenTelemetry Collector, and so on). Prompts, replies
  and keys never go into telemetry.
- Logs are JSON on standard error.

## Backups and upgrades

Back up the `/config` volume. It holds the database and `deployment.key`,
the key that encrypts the Plex tokens and API keys in it; one is no use
without the other, and if the key is lost everyone has to sign in and add
their keys again. If you set `MITHRANDIR_DEPLOYMENT_KEY` instead, the key is
not in `/config`, so keep it somewhere safe beside your backups. Mithrandir is a single process on one SQLite file, so
run one container per database.

To upgrade, pull the new image and recreate the container
(`docker compose pull && docker compose up -d`). The database schema upgrades
itself on start.

## Run without Docker

Each release has a binary archive for Linux and macOS on amd64 and arm64,
with the web interface built in, and one
`mithrandir-model-granite-embedding-small-english-r2.tar.gz` holding the
built-in embedding model. Unpack both into the same directory and run the
binary from there:

```sh
tar -xzf mithrandir_<version>_linux_amd64.tar.gz
tar -xzf mithrandir-model-granite-embedding-small-english-r2.tar.gz   # unpacks to models/
MITHRANDIR_SERVER_PUBLIC_URL=https://mithrandir.example.com ./mithrandir
```

To build it from source instead, you need Go (the version in `go.mod`), Node 22 or
newer and pnpm (`corepack enable` gives you the pinned one):

```sh
make build   # builds the web interface, then bin/mithrandir with it embedded
make model   # downloads the built-in embedding model into models/
MITHRANDIR_SERVER_PUBLIC_URL=https://mithrandir.example.com bin/mithrandir
```

Outside Docker the database defaults to `data/mithrandir.db` under the
current directory, with the generated `data/deployment.key` beside it, and the embedding model to
`models/granite-embedding-small-english-r2`. Without the model files Embed
stays unpicked until you choose another embedding model. `bin/mithrandir
--demo` runs the demo on http://127.0.0.1:8080.

## Development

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

Before contributing, read [AGENTS.md](AGENTS.md) for the commands and rules,
and [docs/architecture.md](docs/architecture.md),
[docs/testing.md](docs/testing.md) and [docs/ui.md](docs/ui.md) for how it
is built, tested and designed.

## Security

To report a vulnerability, follow [SECURITY.md](SECURITY.md). Please do not
open a public issue for it.

## Licence

Mithrandir is licensed under the [Apache License 2.0](LICENSE). See
[NOTICE](NOTICE) for attribution and third-party components, and
[THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) for their licence texts (`make gen`
writes it).
