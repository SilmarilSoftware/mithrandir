# Installing and running Mithrandir

This guide covers everything after the [quick start](../README.md#quick-start):
Docker and Unraid installs, addresses and reverse proxies, AI providers,
keeping libraries fresh, monitoring, backups and running without Docker.

## Install with an AI agent

This guide is written so an AI coding agent (Claude Code, Codex, Cursor and
the like) can install Mithrandir for you. Give your agent shell access to the
machine that will run it and a prompt such as:

> Install Mithrandir on this machine by following
> https://github.com/SilmarilSoftware/mithrandir/blob/main/docs/install.md,
> section "Install with an AI agent". Ask me before changing anything else.

### Runbook for agents

Follow these steps in order. Run each check and stop to report if one fails;
do not improvise around a failure.

1. **Collect inputs.** Ask the person for anything below that you cannot
   find out yourself, and confirm the defaults with them:

   | Input | Default | How to find it |
   | --- | --- | --- |
   | Platform | Docker Compose | `docker compose version` works; Unraid if `/etc/unraid-version` exists |
   | Host port | `8080` | Must be free: `ss -ltn` shows nothing on it |
   | Config folder | Docker volume `mithrandir-config`; on Unraid `/mnt/user/appdata/mithrandir` | |
   | Image tag | `latest` | `edge` only if the person asks for the newest unreleased build |
   | Server address | The machine's LAN IP, such as `192.168.1.10` | `hostname -I` (first address) |

2. **Check prerequisites.** `docker version` must answer for both client and
   server. Plex Media Server must be running somewhere this machine can reach;
   Mithrandir finds it through the person's Plex account, so you need no Plex
   address or token.

3. **Pick the config folder's owner.** With a named volume, skip this. With
   a host folder, set `PUID` and `PGID` to the user and group that should
   own it (`id -u` and `id -g` of the person; on Unraid `99` and `100`), and
   the container makes the folder theirs on start.

4. **Start the container** as in [Start the container](#1-start-the-container)
   or [On Unraid](#on-unraid), with the inputs from step 1. Set no
   environment variables: Mithrandir needs none.

5. **Check it is up.** Within 30 seconds:
   - `curl -fsS http://localhost:<host port>/readyz` prints JSON with
     `"status":"ok"`.
   - The logs (`docker compose logs mithrandir` with Compose, otherwise
     `docker logs mithrandir`) show a `"msg":"serving"` line and, on a fresh
     install, a warning that starts `no users yet`.
   - A log line saying `the data directory /config is not writable` means
     the container was started with `--user` as someone who cannot write
     the folder: drop `--user` and set `PUID` and `PGID`, or fix the
     folder's owner, and restart.

6. **Hand over to the person.** The rest needs a human with a browser and
   their Plex account; an agent cannot sign in for them. Tell them to open
   `http://<server address>:<host port>` (the IP address, not a public name)
   and sign in with the Plex account that owns their Plex server, then follow
   the welcome page. Give them the details of
   [Become the admin](#2-become-the-admin) and
   [Connect Plex and pick a model](#3-connect-plex-and-pick-a-model).

7. **Optional, only if the person asks:** a reverse proxy
   ([HTTPS and reverse proxies](#https-and-reverse-proxies)), Ollama on the
   same machine ([AI models](#ai-models)), or Prometheus scraping
   ([Monitoring](#monitoring)).

8. **Report** the URL to open, the config folder, the image tag and how to
   upgrade: `docker compose pull && docker compose up -d` (Compose) or
   **Check for Updates** in the Unraid Docker tab.

Never put API keys or Plex tokens in environment variables, files or the
chat: people add model providers in the app, and Mithrandir stores their keys
encrypted.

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
  for Anthropic, Google Gemini, OpenAI or OpenRouter. You add it in the web interface after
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

Mithrandir keeps everything in `/config`: the database and
`deployment.key`, which it generates on the first start and which encrypts
the Plex tokens and API keys it stores. A named volume just works.

To bind-mount a host folder instead, set `PUID` and `PGID` to the IDs that
should own it, such as `-e PUID=1000 -e PGID=1000`, as in other Unraid and
linuxserver.io images. The container starts as root only long enough to
give `/config` and everything in it to that user, then runs as them; it
never serves as root. Without them it runs as user 65532. `UMASK`, such as
`002`, sets the permissions of the files it creates. If you prefer to keep
root out entirely, start the container as the folder's owner with
`user: "1000:1000"` in Compose or `--user 1000:1000` with Docker: then
`PUID` and `PGID` are ignored and Mithrandir leaves the folder's owner
alone. Kubernetes with `runAsNonRoot` needs `runAsUser: 65532` for the same
reason.

The image is built for `linux/amd64` and `linux/arm64`.

#### On Unraid

In the **Apps** tab (Community Applications), search for **Mithrandir** and
install it. The template fills in everything below; change the host port if
8484 is taken, then **Apply**. **Show more settings** holds `PUID`, `PGID`,
`UMASK` and two optional variables from [Configuration](#configuration).

If Mithrandir is not listed yet, add it by hand under
**Docker › Add Container**:

| Field | Value |
| --- | --- |
| Name | `mithrandir` |
| Repository | `ghcr.io/silmarilsoftware/mithrandir:latest` |
| Port | Container port `8080`, host port of your choice, such as `8484` |
| Path | Container path `/config`, host path `/mnt/user/appdata/mithrandir` |
| Variable `PUID` | `99` (Unraid's `nobody`, which owns appdata) |
| Variable `PGID` | `100` (`users`) |
| Variable `UMASK` | `022`, or `002` if other containers in `users` write the folder |

Mithrandir makes the appdata folder `nobody:users` on each start, so there
is nothing to chown first. Earlier guides used `--user 99:100` in Extra
Parameters; that still works, and you can swap it for the variables.

Apply, then open `http://<Unraid IP>:<host port>`, such as
`http://192.168.1.10:8484`, and carry on with the next step. Back up
`/mnt/user/appdata/mithrandir` with the rest of your appdata.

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

1. Connect your Plex server and choose which movie and TV libraries to use. The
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
| `MITHRANDIR_PUBLIC_DEMO` | `false` | Run the demo for anyone to visit: nobody signs in, deletes, settings and sign-out show a pop-up instead, and it starts over every hour. |
| `PUID`, `PGID` | `65532` in Docker | The user and group Mithrandir runs as and gives `/config` to. Apply only when the container starts as root, so not with `--user`. |
| `UMASK` | Docker's `022` | The permission mask, in octal, for the files Mithrandir creates. |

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
  Mithrandir asks Ollama for the tier's context window (4k, 8k or 16k tokens)
  on every request, so there is no need to set `OLLAMA_CONTEXT_LENGTH`.
  Any other OpenAI-compatible server, such as llama.cpp, LM Studio, vLLM or
  LocalAI, works through "Other OpenAI-compatible server".
- **Anthropic.** Paste an API key from the Anthropic Console. Anthropic has no
  embedding models, so keep the built-in model for Embed.
- **Google Gemini.** Paste an API key from Google AI Studio. Gemini
  embedding models can serve Embed too.
- **OpenAI.** Paste an API key.
- **OpenRouter.** Paste an API key. The model list shows which models support
  tools and structured output.

Press **Test** on a provider before using it: it checks that the model can
call tools and answer in the shape Mithrandir needs. You can set a monthly
token cap per provider.

A cloud provider receives movie titles, summaries, cast and your chat
messages. Nothing from your library goes to a model host until you add one. The built-in
embedding model
([granite-embedding-small-english-r2](https://huggingface.co/ibm-granite/granite-embedding-small-english-r2)
by IBM, Apache 2.0) runs inside the container on the CPU.

## Keeping libraries fresh

Mithrandir syncs each Plex server every 6 hours by default. An admin can
change that, or turn the schedule off, in Settings › Libraries, and you can
sync by hand from the interface. (`MITHRANDIR_SYNC_INTERVAL` is no longer
read; if it is still set, startup logs a warning.)

With Plex Pass you can also have Plex tell Mithrandir about new movies and
shows as soon as it adds them:

1. In Mithrandir, open **Settings › Plex servers** and copy the URL on the
   **Plex webhook** card.
2. In Plex Web, open **Settings › Webhooks**, choose **Add Webhook**, paste
   the URL and press **Save Changes**.
3. Still in Plex's Settings, open **Network** under your server, tick
   **Webhooks** and press **Save Changes**. Plex sends no webhooks at all
   while this is off.

The card builds the URL from the address you opened Mithrandir at, and Plex
has to be able to reach it, so open Mithrandir at an address your Plex server
can reach, such as its LAN address (`http://192.168.1.10:8484`), not
`localhost`. To test it, play anything in
Plex for a few seconds: the card then says when the last event from Plex
arrived. The URL holds a secret; use **Rotate** on the card if it leaks.

After each sync, Mithrandir checks new movies against your existing
collections and proposes additions for you to review. On a collection's page
you can turn on **Add new movies that fit**, so the next movie in a series
joins its collection without asking. The rule only adds new movies, only to
that collection, and you can turn it off whenever you like.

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
not in `/config`, so keep it somewhere safe beside your backups.
Mithrandir is a single process on one SQLite file, so run one container per
database.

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

To build it from source instead, you need Go (the version in `go.mod`), Node
22.17 or later and pnpm (`corepack enable` gives you the pinned one):

```sh
make build   # builds the web interface, then bin/mithrandir with it embedded
make model   # downloads the built-in embedding model into models/
MITHRANDIR_SERVER_PUBLIC_URL=https://mithrandir.example.com bin/mithrandir
```

Outside Docker the database defaults to `data/mithrandir.db` under the
current directory, with the generated `data/deployment.key` beside it, and the embedding model to
`models/granite-embedding-small-english-r2`. Without the model files Embed
stays unpicked until you choose another embedding model. `bin/mithrandir
--demo` runs the demo on http://127.0.0.1:8080, and `bin/mithrandir
--public-demo` the no-sign-in version.
