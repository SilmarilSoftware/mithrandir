<p align="center">
  <img src="docs/media/wizard.svg" width="160" alt="">
</p>

<h1 align="center">Mithrandir</h1>

<p align="center">
  Your personal AI curator for Plex.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/licence-Apache%202.0-ff9585" alt="Licence: Apache 2.0"></a>
  <a href="https://github.com/SilmarilSoftware/mithrandir/actions/workflows/ci.yml"><img src="https://github.com/SilmarilSoftware/mithrandir/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/SilmarilSoftware/mithrandir/pkgs/container/mithrandir"><img src="https://img.shields.io/badge/docker-ghcr.io-3a3140" alt="Docker image on ghcr.io"></a>
</p>

![Mithrandir's home page, half in the dark Twilight theme and half in the light Linen theme](docs/media/hero.png)

Mithrandir is a self-hosted assistant for your Plex server. It reads your film and TV
libraries, uses an AI model of your choosing to suggest collections and
playlists, and lets you chat with your library to find something to watch.
Every change waits for a person to approve it, and it runs as one small
container next to Plex.

**[Try the live demo](https://mithrandir-demo.up.railway.app)** in your browser, with nothing to install
and no sign-in. It runs on a pretend Plex server and a scripted model, and
starts afresh every hour.

> [!NOTE]
> Mithrandir is new, so expect rough edges and please
> [open an issue](https://github.com/SilmarilSoftware/mithrandir/issues) when
> you find one.

## What it does

### Chat with your library

Ask for "Christmas movies", "a thriller for tonight" or "something like
Aliens". Mithrandir searches your own films, not the whole internet, explains
what it found and can turn the answer into a draft collection or playlist in
one step. Keep talking to change the draft before you send it to review.
A new chat offers a few places to start and titles from your own library,
and replies show what they found as posters you can open.

![Asking for Christmas movies, getting a draft collection, sending it to review and adding it to Plex](docs/media/chat.gif)

### Add to the collections you already have

Type **@** in chat to name one of your collections, then say what belongs in
it: "@Alien Anthology add the prequels and Romulus". Mithrandir finds the
films, leaves out the ones already there and drafts an addition. Review shows
which collection it adds to, and Plex changes only when you press
**Add to collection**.

![Mentioning the Alien Anthology collection in chat, getting a draft that adds three films, and adding them in Review](docs/media/mention.gif)

### Suggestions you approve

Ask Mithrandir to take a first look at a library and it proposes collections:
a director's run of films, a series, a theme. When most of a series is
already in a collection Mithrandir looks after, it proposes adding the rest
instead. Each proposal says why it was suggested. Rename it, add or remove
films, then add it to Plex or reject it. Nothing reaches Plex until you press
**Add to Plex**.

![Reviewing the proposed Harry Potter collection and adding it to Plex](docs/media/review.gif)

### TV libraries too

TV libraries work the same way, show by show: a franchise and its spin-offs,
a network's shows, a Plex label. Chat in a TV library finds shows, and a
playlist of shows plays every episode of each in Plex.

![Review showing a suggested Star Trek collection of three shows from a TV library](docs/media/review-dark.png)

### Bring the collections you already have

Collections and playlists you made in Plex can be adopted on day one, so
Mithrandir looks after them alongside its own and never suggests them again.

![The setup step that offers to adopt existing Plex collections and playlists](docs/media/onboarding-adopt-light.png)

### Every collection in one place

**Collections** shows every collection and playlist Mithrandir looks after,
across all your libraries, as a poster gallery or a sortable list. Search by
name, filter by library, sort by title or size, and see which collections add
new films on their own. **Browse media** opens any library's films and shows.

<table>
  <tr>
    <td><img src="docs/media/collections-dark.png" alt="The Collections page as a poster gallery of eight collections and playlists, in the dark theme"></td>
    <td><img src="docs/media/collections-list-light.png" alt="The same collections as a sortable list with type, library, size and auto-add, in the light theme"></td>
  </tr>
</table>

### Collections that keep up

Mithrandir syncs on a schedule, or the moment Plex tells it about a new film
through a webhook (Plex Pass). It checks new films against your collections and proposes
additions. For a collection you trust, turn on **Add new films that fit** and
the next film in a series joins it without asking. The rule only ever adds to
that one collection, and every film it adds can be undone.

If someone changes a collection in Plex, Mithrandir leaves the change alone
and shows you what differs. Press **Sync from Plex** to keep what Plex has,
or **Sync to Plex** to put Mithrandir's films back.

![A collection page showing a film removed in Plex, with Sync from Plex and Sync to Plex buttons](docs/media/collection-dark.png)

### Every change in one place

**Activity** lists everything Mithrandir has done to your collections and
playlists, newest first: collections it made, films it added or removed,
syncs to and from Plex, and collections you adopted. Films it added on its
own have an **Undo** button right there.

![The Activity page listing films added to collections, new collections and a sync from Plex](docs/media/activity-light.png)

### Playlists for everyone you share with

Server owners and admins manage collections. Friends you share a library with
sign in with their own Plex account and build their own playlists, and only
see the libraries Plex lets them see.

### Any model, including your own

Use Ollama or any OpenAI-compatible server on your own network, or an API key
for Anthropic, OpenAI, Gemini or OpenRouter. Chat and auto-categorize can use
different models, and Mithrandir suggests one that fits your hardware. Search
uses a small embedding model built into Mithrandir, so finding films by what
they are about works without sending your library anywhere.

A small model in your homelab is enough. Mithrandir never sends your whole
library in one prompt, so every request fits a 4k-token context window, and
our real-model tests run the whole journey on qwen3:1.7b in Ollama, on a CPU
with 8 GB of RAM.

An admin can offer several chat models, each with a short note, and everyone
picks the one they want beside **Send**. Each model says whether it runs on
your network or in the cloud.

![The chat model menu offering a cloud model and two models that run on your network](docs/media/chat-models-dark.png)

### See how it's used

**Settings › Usage** shows the admin who uses Mithrandir and how: people
active each day, chats and messages, model tokens by model, how long replies
take, how many of each model's proposals were approved, and how Plex syncs
are going. It is counted from Mithrandir's own database, and nothing is sent
anywhere.

![The Usage page with people, chats and model tokens, and charts of active people and chats started](docs/media/usage-dark.png)

### Light and dark

<table>
  <tr>
    <td><img src="docs/media/library-dark.png" alt="The film library in the dark Twilight theme"></td>
    <td><img src="docs/media/library-light.png" alt="The film library in the light Linen theme"></td>
  </tr>
  <tr>
    <td><img src="docs/media/chat-welcome-dark.png" alt="A new chat in the dark theme, with places to start and titles from the library"></td>
    <td><img src="docs/media/chat-light.png" alt="A chat that drafted a collection, in the light theme"></td>
  </tr>
</table>

Mithrandir follows your system theme, and you can pick one under your
account menu. It works on a phone too.

<sub>Screenshots come from the built-in demo library, whose posters are
generated from each film's title. Your own library shows its Plex
posters.</sub>

## Quick start

### Try the demo

The quickest way is the live demo at https://mithrandir-demo.up.railway.app: nothing to install,
nothing to sign in to. Visitors share it, and it starts afresh every hour.

To run the demo yourself, start it against the bundled fake Plex server and
model. It needs no setup and touches nothing real:

```sh
docker run --rm -p 8080:8080 -e MITHRANDIR_DEMO=true ghcr.io/silmarilsoftware/mithrandir:latest
```

Open http://localhost:8080 and sign in as **Demo Owner**.

### Install with Docker Compose

You need a Plex Media Server, the Plex account that owns it, and a model:
Ollama on your network, or an API key from Anthropic, OpenAI, Gemini or OpenRouter.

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

Run `docker compose up -d`, open `http://<server IP>:8080`, such as
`http://192.168.1.10:8080`, and sign in with the Plex account that owns your
server. That account becomes the admin, and the welcome page walks you
through the rest: connect Plex, pick libraries, choose a model, adopt your
existing collections and take a first look.

There is no config file. You set Mithrandir up in the app, and everything it
keeps, the database and the key that encrypts your Plex tokens and API keys,
lives in the `/config` volume. Back that up.

On Unraid, install Mithrandir from the **Apps** tab (Community
Applications); [the install guide](docs/install.md#on-unraid) has the
details and how to add it by hand.

### Learn more

[The install guide](docs/install.md) covers the rest:

- [Unraid](docs/install.md#on-unraid) and [running without Docker](docs/install.md#run-without-docker)
- [Environment variables](docs/install.md#configuration), for the few things the app can't set
- [Plain HTTP at home](docs/install.md#plain-http-at-home), [reverse proxies and Cloudflare Tunnel](docs/install.md#https-and-reverse-proxies)
- [AI providers](docs/install.md#ai-models) and what each one receives
- [Sync schedule and the Plex webhook](docs/install.md#keeping-libraries-fresh)
- [Health checks, Prometheus and OpenTelemetry](docs/install.md#monitoring)
- [Backups and upgrades](docs/install.md#backups-and-upgrades)

## Privacy

Mithrandir talks to plex.tv (to sign people in and find your servers), your
Plex server, and the model providers you add, and nothing else. No film data goes to a model host until you add one, and a
local model such as Ollama keeps everything on your network. A cloud provider
receives film titles, summaries and cast, and your chat messages. Mithrandir
has no telemetry; OpenTelemetry export goes only to a collector you set up.

To remove a Plex server, **Disconnect** it under **Settings › Plex servers**.
Mithrandir deletes everything it kept about that server for you and leaves
Plex as it is.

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
