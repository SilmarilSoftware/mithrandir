<p align="center">
  <img src="docs/media/wizard.svg" width="160" alt="">
</p>

<h1 align="center">Mithrandir</h1>

<p align="center">
  Your personal AI curator for Plex.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-ff9585" alt="License: Apache 2.0"></a>
  <a href="https://github.com/SilmarilSoftware/mithrandir/actions/workflows/ci.yml"><img src="https://github.com/SilmarilSoftware/mithrandir/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/SilmarilSoftware/mithrandir/pkgs/container/mithrandir"><img src="https://img.shields.io/badge/docker-ghcr.io-3a3140" alt="Docker image on ghcr.io"></a>
</p>

![Mithrandir's home page, half in the dark Twilight theme and half in the light Linen theme](docs/media/hero.png)

Mithrandir helps you curate your Plex collections and playlists, and keeps
them up to date for you. Got a big library? It helps you rediscover what's in
there and turn it into collections worth browsing.

It works with the AI model you choose, you approve every change, and it runs
as one small container next to Plex.

**[Try the live demo](https://mithrandir-demo.up.railway.app)**. Nothing to
install, no sign-in. It runs on a pretend Plex server and resets every hour.

> [!NOTE]
> Mithrandir is new, so expect a few rough edges. Found one?
> [Open an issue](https://github.com/SilmarilSoftware/mithrandir/issues).

## What it does

### Chat with your library

Ask for "Christmas movies", "a thriller for tonight" or "something like
Aliens". Mithrandir searches your library, not the internet, and shows what
it found as posters. Like the list? Turn it into a collection or playlist,
keep chatting to tweak it, then send it to review.

![Asking for Christmas movies, getting a draft collection, sending it to review and adding it to Plex](docs/media/chat.gif)

### Add to the collections you have

Type **@** to pick a collection and say what's missing: "@Alien Anthology add
the prequels and Romulus". Mithrandir finds them, skips what's already
there, and drafts the addition. Plex changes only when you press
**Add to collection**.

![Mentioning the Alien Anthology collection in chat, getting a draft that adds three movies, and adding them in Review](docs/media/mention.gif)

### Suggestions you approve

Let Mithrandir look over a library and it suggests collections: a
director's work, a series, a theme. Each one says why. Already have most of
a series in a collection it manages? It suggests the rest instead. Rename,
add or remove movies, then add it to Plex or toss it. Nothing reaches Plex
until you press **Add to Plex**.

![Reviewing the proposed Harry Potter collection and adding it to Plex](docs/media/review.gif)

### TV shows too

TV libraries work the same way, show by show: a franchise and its spin-offs,
a network's shows, a Plex label. Chat finds shows, and a playlist of shows
plays every episode in Plex.

![Review showing a suggested Star Trek collection of three shows from a TV library](docs/media/review-dark.png)

### Bring your own collections

Already made collections and playlists in Plex? Adopt them on day one.
Mithrandir manages them alongside its own and won't suggest them again.

![The setup step that offers to adopt existing Plex collections and playlists](docs/media/onboarding-adopt-light.png)

### Every collection in one place

**Collections** shows everything Mithrandir manages, across all your
libraries, as a poster gallery or a sortable list. Search, filter by
library, and see which collections add new movies on their own.

<table>
  <tr>
    <td><img src="docs/media/collections-dark.png" alt="The Collections page as a poster gallery of eight collections and playlists, in the dark theme"></td>
    <td><img src="docs/media/collections-list-light.png" alt="The same collections as a sortable list with type, library, size and auto-add, in the light theme"></td>
  </tr>
</table>

### Collections that keep up

Mithrandir syncs on a schedule, or the moment Plex says something is new
(webhooks need Plex Pass), and suggests where new movies belong. Trust a
collection? Turn on **Add new films that fit** and the next movie in a series
joins on its own. It only ever adds to that one collection, and anything it
adds can be undone.

Changed a collection in Plex by hand? Mithrandir leaves your edit alone,
shows you what's different, and lets you keep either side with
**Sync from Plex** or **Sync to Plex**.

![A collection page showing a movie removed in Plex, with Sync from Plex and Sync to Plex buttons](docs/media/collection-dark.png)

### Every change in one place

**Activity** lists everything Mithrandir has done to your collections and
playlists, newest first. Anything it added on its own has an **Undo** button
right there.

![The Activity page listing movies added to collections, new collections and a sync from Plex](docs/media/activity-light.png)

### Any model, even a small one

Run Ollama or any OpenAI-compatible server at home, or bring an API key for
Anthropic, OpenAI, Gemini or OpenRouter. Chat and suggestions can use
different models, and Mithrandir recommends one for your hardware.

A small model is plenty. Mithrandir never sends your whole library in one
prompt, so every request fits a 4k context. Our tests run the full journey
on qwen3:1.7b in Ollama, on a CPU with 8 GB of RAM. Search uses an embedding
model built into Mithrandir, so finding movies by what they're about never
sends your library anywhere.

Admins can offer several chat models, and everyone picks their own. Each
one says whether it runs on your network or in the cloud.

![The chat model menu offering a cloud model and two models that run on your network](docs/media/chat-models-dark.png)

### Share with friends

Owners and admins manage collections. Friends you share libraries with sign
in with their own Plex account, build their own playlists, and only see what
Plex lets them see.

### See how it's used

**Settings › Usage** shows admins who uses Mithrandir and how: people active
each day, chats, model tokens, reply times, how often each model's
suggestions get approved, and how syncs are going. It's counted from
Mithrandir's own database, and nothing is sent anywhere.

![The Usage page with people, chats and model tokens, and charts of active people and chats started](docs/media/usage-dark.png)

### Light, dark and on your phone

<table>
  <tr>
    <td><img src="docs/media/library-dark.png" alt="The movie library in the dark Twilight theme"></td>
    <td><img src="docs/media/library-light.png" alt="The movie library in the light Linen theme"></td>
  </tr>
  <tr>
    <td><img src="docs/media/chat-welcome-dark.png" alt="A new chat in the dark theme, with places to start and titles from the library"></td>
    <td><img src="docs/media/chat-light.png" alt="A chat that drafted a collection, in the light theme"></td>
  </tr>
</table>

Mithrandir follows your system theme, or you can pick one from your account menu.

<sub>Screenshots use the built-in demo library, with posters generated from
each title. Your library shows your own Plex posters.</sub>

## Quick start

### Try the demo

Use the [live demo](https://mithrandir-demo.up.railway.app), or run it
yourself. It uses a bundled fake Plex server and model, needs no setup and
touches nothing real:

```sh
docker run --rm -p 8080:8080 -e MITHRANDIR_DEMO=true ghcr.io/silmarilsoftware/mithrandir:latest
```

Open http://localhost:8080 and sign in as **Demo Owner**.

### Install with Docker Compose

You need a Plex Media Server, the Plex account that owns it, and a model:
Ollama on your network, or an API key from Anthropic, OpenAI, Gemini or
OpenRouter.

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

Run `docker compose up -d`, open `http://<server IP>:8080` (such as
`http://192.168.1.10:8080`) and sign in with the Plex account that owns
your server. That account becomes the admin, and setup walks you through
the rest.

There's no config file: you set everything up in the app. Mithrandir keeps
its database, and the key that encrypts your Plex tokens and API keys, in
the `/config` volume. Back it up.

### Install on Unraid

Install Mithrandir from the **Apps** tab.
[The install guide](docs/install.md#on-unraid) has the details.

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

Mithrandir talks to plex.tv (to sign you in and find your servers), your
Plex server and the model providers you add. Nothing else. With a local
model such as Ollama, everything stays on your network. A cloud provider
sees movie titles, summaries and cast, and your chat messages. There's no
telemetry, and OpenTelemetry export only goes to a collector you set up.

To remove a Plex server, **Disconnect** it under **Settings › Plex servers**.
Mithrandir deletes what it kept about that server for you and leaves Plex
untouched.

## Contributing

Want to help, or run it from source? [CONTRIBUTING.md](CONTRIBUTING.md)
covers local setup, the rules and how changes get in.

## Security

Please report vulnerabilities privately as [SECURITY.md](SECURITY.md)
describes, not in a public issue.

## License

Mithrandir is licensed under the [Apache License 2.0](LICENSE). See
[NOTICE](NOTICE) for attribution and third-party components, and
[THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) for their license texts.
