# Architecture

What Mithrandir is built with, how it fits together, and the rules that keep
it that way. This is a map, not a specification: the code and its tests are
the detail, and a pull request's description records why a change was made.
When you change something this page describes, change the page in the same
pull request. Testing is in [testing.md](testing.md) and the interface in
[ui.md](ui.md).

## What it is

Mithrandir is a self-hosted assistant for Plex admins. It reads a Plex
server's movie and TV libraries, uses an AI model to propose collections and
playlists, and writes to Plex only after a person approves. It ships as one Go
binary in one Docker image, with an embedded SvelteKit UI and one SQLite file.
The people the admin shares Plex with can sign in and use it too.

Two features share one engine:

- **Auto-categorize.** A background job proposes collections for a library,
  a batch of candidate groups at a time, when an admin asks. Results land in
  the review queue.
- **Chat.** A conversation scoped to one library. The model searches and
  filters the catalog with server-owned tools and drafts a collection or
  playlist; the user presses Send to review to stage it.

Both stage proposals into the same review queue, and an approved proposal is
applied to Plex by a job. Applied or adopted collections and playlists become
managed outputs that can be updated and deleted. When a sync finds one
changed in Plex, it says so and writes nothing: the user picks Sync from
Plex (`output.pull` records what Plex holds) or Sync to Plex
(`output.resync` puts Mithrandir's films back).

## Technology choices

| Area | Choice | Why |
| --- | --- | --- |
| Backend | Go, `net/http` with chi route groups, `slog` | One static binary, easy to self-host, strong standard library |
| Database | SQLite through pure-Go `modernc.org/sqlite`, WAL, CGO off | One file in `/config`, nothing else to run, cross-compiles cleanly |
| Queries and migrations | sqlc; Goose migrations from `0001` | Typed SQL with the tenancy scope in one place; versioned schema changes |
| Jobs | goqite queue in SQLite with Mithrandir's own runner | Persistent retries and recovery without a second service |
| Live updates | Server-Sent Events, one stream per session | Works through reverse proxies, needs no library, no polling |
| API | Huma operations on chi, emitting OpenAPI 3.1; generated TypeScript client | The browser and server types cannot drift. oapi-codegen is the fallback if Huma goes stale |
| Frontend | SvelteKit 3, Svelte 5, Tailwind v4, source-owned shadcn-svelte, static build embedded in the binary | Small, fast, no Node at runtime |
| AI | Genkit Go behind Mithrandir's own `ai` interface | One way to reach Ollama, OpenAI-compatible hosts, Anthropic and Google with native tools and structured output |
| Embeddings | Builtin `granite-embedding-small-english-r2` in pure Go (hugot) by default | Search works with no model server and no data leaves the box; Apache 2.0 |
| Vector search | Exact cosine scan in Go over float32 vectors | The pure-Go driver cannot load `sqlite-vec`; exact is fast enough at homelab sizes |
| Plex | Hand-written plex.tv and PMS clients | No usable official spec; plexgo did not fit |
| Auth | Plex PIN sign-in, opaque cookie sessions, bearer agent tokens for MCP clients, standard-library crypto | No passwords to store; Plex already knows who may do what |
| MCP | The official Go SDK (`modelcontextprotocol/go-sdk`), stateless streamable HTTP | Claude Code, Cursor and other agent harnesses can use the library tools; a restart drops nothing |
| Observability | `slog` JSON, Prometheus `/metrics`, optional OTLP export | Homelab-friendly by default, standard when wanted |
| Build | Go `tool` directive for pinned tools, pnpm with a frozen lockfile, GoReleaser, distroless multi-arch image | Reproducible builds and releases |

Considered and not chosen: TypeScript or Rust for the backend; Postgres,
libSQL or pgvector for storage; React, HTMX or SolidJS for the UI; Eino,
LangChainGo, the LiteLLM proxy or a hand-rolled multi-SDK layer for AI.
Mostly because one binary and one file beat running a second service, and
Genkit covered every provider with native tools.

## Rules that must hold

These are the decisions that outlive any one feature. Break one only on
purpose, and change this list in the same pull request.

1. **The AI proposes and a person approves.** Nothing writes to Plex without
   an explicit user action, and only for a user Plex currently allows to write
   that target. One standing exception exists, the **collection auto-apply
   rule**. Turning it on is the explicit action. Only a user Plex currently
   reports as the server owner can turn it on, it covers adding single new
   films to that one collection, it is off by default, it can be turned off at
   any time, and it turns itself off when the collection is deleted, drifts or
   goes missing in Plex, or the user loses write access. Playlists never have
   one.
2. **Roles come from Plex.** A server owner gets collections (library-wide).
   A shared user gets their own playlists, written with their own token.
   Every collection write checks a fresh entitlement first
   (`server_owner_required` otherwise).
3. **Tenancy is central.** Every query is scoped to the signed-in user
   through `store.Tenant` and the `tenant_users` view. Foreign or
   inaccessible IDs answer 404, never 403. Admin-only work goes through
   `store.Admin`, which rechecks in SQL that the user is still an active
   admin.
4. **Never send the whole library in one prompt, and work on small models.**
   Categorize makes one call per candidate group from compact item cards; the
   new-media step splits collections across calls to fit the context window.
   A bigger library makes a run longer, never a prompt bigger. Prompts and
   tools must work on a 1.7B-parameter local model.
5. **Never combine tools and a JSON-schema constraint in one request.** Small
   local models fail at it. Chat runs its tool loop with tools only and makes
   a separate structured call when it needs one (`ai.ErrToolsWithSchema`).
6. **Only `internal/ai` imports Genkit.** The rest of the app uses
   Mithrandir's own `ai` interface. A test in `internal/buildtools` enforces
   it.
7. **The Plex client is hand-written** (`plex.PMSClient` and
   `plex.TVClient`), not generated and not plexgo. A package that needs a
   seam declares the narrow interface it uses, as `catalog.PMS` does. Each
   call is checked against the official PMS reference and its doc comment
   names the operation ID. When the reference and python-plexapi disagree,
   follow python-plexapi and real Plex. fakeplex implements every call.
8. **Configure in the app.** There is no config file and no `--config` flag.
   `docker run -p 8080:8080 -v <dir>:/config ghcr.io/silmarilsoftware/mithrandir`
   needs no environment variables. Settings live in the database and apply
   without a restart. Environment variables exist only for what is needed
   before the database opens, or for platform plumbing.
9. **The first admin is a Plex server owner at a home address.** While the
   instance has no users, the first sign-in by an account that owns a Plex
   server becomes admin, in one transaction. That sign-in must come from an
   IP address or a home network name (loopback, single-label, `.local`,
   `.lan`, `.home.arpa`, `.internal`) so a DNS-rebinding page cannot claim a
   fresh instance. Demo mode and `MITHRANDIR_SERVER_PUBLIC_URL` lift the
   address rule. Everyone after that needs an invitation.
10. **Plain HTTP on the LAN is supported.** Homelabs run on
    `http://192.168.x.x:8080`. Cookie names and HSTS follow the stored
    address's scheme (`__Host-` and `Secure` only for HTTPS), never the
    connection or `X-Forwarded-Proto`, so a TLS proxy in front still gets
    secure cookies.
11. **Secrets are sealed and never leave.** Plex tokens, model API keys, CSRF
    tokens and PIN codes are sealed with AES-256-GCM bound to their table,
    column and row, under one deployment key. Capabilities, session tokens
    and agent tokens are stored only as SHA-256 hashes. None is logged, put in a span or
    returned to the browser. A model API key only goes to the host it was
    entered for.
12. **Outbound calls are guarded.** Plex-advertised URLs must be public,
    except `*.plex.direct` over HTTPS after the certificate verifies.
    Link-local and cloud metadata addresses are refused for every host,
    including model hosts. Neither client follows redirects or uses proxy
    settings. The shared list is `internal/netguard`.
13. **Open-source clean.** Mithrandir is Apache 2.0. No dependency or bundled
    model may carry non-commercial or restrictive terms. Model weights stay
    out of git and are fetched pinned by sha256 at build time.
    `THIRD_PARTY_NOTICES` is generated by `make gen`.
14. **One process, one SQLite file, single node.** No replicas against one
    database. Slow work never runs on the request path.

## Architecture

![One binary owns the UI, API, jobs and data; Plex and models stay outside](images/architecture.png)

A modular monolith. One Go process serves the embedded UI and the API, runs
jobs, and owns one SQLite file. plex.tv, the Plex Media Server and the model
servers are the only outside systems, and each is reached at a configurable
URL so tests can swap in a fake.

Requests flow HTTP handler, then domain package, then store or outside
adapter. Slow work is queued as a job and reports progress over Server-Sent
Events. There is no process-wide Plex client: each call resolves one from the
user's stored, verified connection.

| Package | Holds |
| --- | --- |
| `app` | Wiring, startup, shutdown, demo mode |
| `config` | Bootstrap environment variables and the deployment key file |
| `httpapi` | chi route groups (public, signed in, admin), Huma operations, middleware, SSE. The only package that imports Huma |
| `auth` | Plex PIN sign-in, sessions, CSRF, invitations, roles, agent tokens, sealing (`auth/seal`) |
| `plex` | plex.tv and PMS clients, endpoint verification |
| `netguard` | The dial-time address guard shared by Plex and model clients |
| `connections` | Server discovery, connect, entitlement freshness, owner or shared role |
| `catalog` | Library sync |
| `index` | Item documents, embeddings, atomic index publish |
| `candidates` | The candidate engine both features use |
| `proposals` | Proposal model, state machine, staging |
| `categorize` | The categorize job |
| `chat` | Agent loop, tool registry, budgets |
| `mcpserver` | The MCP endpoint: the chat's library tools for agent harnesses. The only package that imports the MCP SDK |
| `outputs` | Apply, update, re-sync, delete, adopt and reconcile; new media |
| `ai` | Mithrandir's model interface, its Genkit providers, presets and suggested models |
| `jobs` | The job runner and schedules |
| `events` | The per-session event broker behind the SSE stream |
| `store` | sqlc queries, the tenancy scope, migrations |
| `metrics`, `telemetry` | Prometheus registry and OTLP export |
| `web` | The embedded static UI |
| `demo`, `fakeplex`, `fakellm` | Demo mode and the owned fakes it runs on |
| `errcode` | Errors that carry a code for the API and the web app |
| `buildtools` | Guard tests for pinned tools and import rules, and the notices generator |

Keep it testable: inject the clock, ID generator and randomness; keep the
candidate engine, budgets and state machines as plain functions over data; let
tests drain the job queue on demand. No global state.

**Startup** loads config, opens SQLite, runs migrations, checks the deployment
key against the database's sealed check value, recovers in-flight jobs, moves
abandoned apply claims to `apply_uncertain`, starts schedules, then serves.

## Data

- **SQLite** through pure-Go `modernc.org/sqlite`, WAL, CGO off. One write
  connection (`_txlock=immediate`) so writes queue in `database/sql` instead
  of failing with `SQLITE_BUSY`, and a separate read-only pool.
- **Free pages stay in the file** (no `auto_vacuum`): SQLite reuses them.
  An admin gives them back with Compact in Settings › Monitoring, a
  `database.compact` job that runs `VACUUM` on the write connection. It never
  runs on its own: it needs free disk about the data's size and holds writes.
- **Queries** are sqlc. **Migrations** are Goose, numbered from `0001`; a
  shipped migration is never edited.
- Text UUID primary keys, UTC Unix milliseconds in `INTEGER` columns, sealed
  secrets in `BLOB` columns named `*_sealed`. Composite foreign keys such as
  `(id, user_id)` stop a child row pointing at another user's parent.
- **Per-user catalog, shared details.** Libraries and items are per user and
  come from that user's own Plex token, so they hold exactly what Plex shows
  them. The heavy rows under an item (facets, GUIDs, vectors) hang off an
  `item_details` row keyed by a hash of the shared details, so two users of
  one server store and embed them once. They are only ever read by joining
  from the tenant's own items, and a test over every query enforces it.
- **Activity.** Every change to a managed output, in Plex or in
  Mithrandir's record of it, writes one `activity_log` row in the same
  transaction as the change: made, added to, auto-added to, edited, synced
  to or from Plex, adopted, deleted, and its auto-apply rule turning on or
  off. A row keeps the title and up to 50 film names on each side as they
  were, so it reads right after the output is renamed or deleted. It hangs
  off the library and is pruned with usage history. Sync to Plex saves the
  films it is about to write on the output (`resync_films`) before writing,
  and records them when a run finishes, so retries after a partial write
  still record every film written. It records only those that still agree
  with the record then, so a film an edit took out or put in meanwhile is
  not claimed as written.
- **Disconnecting a server** deletes the user's connection, and through
  `ON DELETE CASCADE` everything under it, items first a batch per
  transaction. Every table that hangs off a library or item cascades, and a
  store test checks no row of the server is left. Plex is never touched, and
  other users' connections to the server stay.
- Tables that reference items have an `(item_id, user_id)` index, and a plan
  test fails when a query that filters by item scans by user.
- Re-syncs skip unchanged items by a per-item details hash.
- **TV libraries are read at show level.** A show is one item with its season
  and episode counts; episodes are never stored. The counts live on the
  user's own item row, out of the shared details hash, so a new episode
  rewrites no shared details or vectors. TV libraries are indexed and
  chatted with like film libraries; their collections are Plex type 2
  collections. A Plex playlist holds episodes, never shows: adding a show
  puts in all its episodes, and each entry counts as its show, so a
  playlist records, compares and edits by show like a film playlist.
- Item tables carry a media type, so other library kinds need no redesign.
- **One media-type seam.** `internal/media` lists the kinds of library
  (`media.Kinds`: films, shows) and what differs between them: the words
  prompts use, what a chat model must be told about the items, what Plex's
  studio field means, which Plex sections a sync reads. Code asks `media.Of(mediaType)` instead of comparing type strings,
  and each package's tests check that every kind has what it needs, so a new
  kind is one more entry. The web app's words live in
  `web/src/lib/library/nouns.ts` and match it.

**Proposal lifecycle.** `staged`, `approved` and `rejected` move freely among
themselves; items are editable only in the first two. Apply runs
`approved → applying → apply_pending → applied`, or ends `apply_uncertain`.
The store changes a state only as a compare-and-swap. A durable remote result
means finishing an apply never creates a second collection. `output.reconcile`
settles an uncertain apply by reading Plex for an output with the proposal's
title and exactly its items.

## AI

- **One provider interface** in `internal/ai`: chat with tools, streaming and
  optional structured output; embed; capability flags. Genkit Go implements
  it, pinned and upgraded on purpose. Provider types: OpenAI-compatible
  (covers OpenAI, OpenRouter and most hosts), Ollama, Anthropic, Google (Gemini API, with
  a key) and `builtin`. Chat with OpenAI's own API (`api.openai.com`) uses
  the Responses API, stateless (`store: false`), because its reasoning models
  refuse function tools on chat completions; every other OpenAI-compatible
  host keeps chat completions. A tool call carries an opaque `signature`, because
  Gemini refuses a function call sent back without the thought signature it
  came with. Thinking tokens count as output. Gemini embeddings are asked
  for at 768 dimensions.
- **Three roles**, each a provider and a model: `chat`, `categorize` and
  `embed`. No model is hard-coded. Presets (`internal/ai/presets.json`) and
  suggested models per hardware tier (`internal/ai/defaults.go`) are data;
  a suggestion is offered, never picked automatically.
- **Chat models.** An admin offers several chat models (`chat_models`), each
  with the name and note people see. The `chat` role is the default, which
  new chats start on; triggers keep it in the list, and removing a provider
  removes the models it offered. Each person picks one (`chat_model_picks`,
  back to the default when it stops being offered); a message records the
  model it was sent to, and its turn answers with that model while it is
  still offered, else the default.
- **Embeddings stay local by default.** The `builtin` provider runs
  `granite-embedding-small-english-r2` (384 dimensions) in pure Go, from
  files the image ships and checks against pinned sha256 sums. Startup picks
  it for Embed when nothing is picked, so a new instance indexes with no
  setup. It serves only `embed`.
- **Vector search** is an exact cosine scan in Go over float32 vectors kept in
  memory per library, stored in `sqlite-vec`'s byte format. No ANN index. The
  index fingerprint is provider type, model, dimensions and document format;
  changing any re-embeds.
- **Categorize.** The candidate engine finds groups by heuristics (series by
  title, director, studio, Plex label; 2 to 30 films). A TV library's groups
  are franchises, networks (Plex's studio) and labels, judged with prompts
  that speak of shows. The model judges and
  names one group per call with structured output and no tools, may only
  remove films, and is validated, retried once, then dropped. A run judges at
  most "Collections per run" groups, strongest first, and remembers verdicts
  so no group is judged twice unless it gained a film. A run sends a cloud
  preset's host (OpenAI, OpenRouter, Anthropic, Google) up to 4 calls at once
  (`parallelCalls` in `internal/ai/presets.json`); Ollama and any host filled
  in by hand get one at a time. A series whose films
  are mostly in a collection Mithrandir manages is never a new collection:
  the model is asked whether the films that collection lacks belong in it,
  and a yes stages a proposal to add them. Nothing categorizes on
  its own unless an admin turns on "Look for new collections after each
  sync" (off by default).
- **Chat.** The agent loop is Mithrandir's own: each model call gets tools,
  hands calls back, and the turn checks them against budgets, runs them and
  saves everything as it goes. Tools are defined once in Go. Item cards carry
  aliases that keep meaning the same film for the whole conversation; replies
  name films by title. Drafts stage nothing until the user presses Send to
  review; nothing is staged by parsing the user's words. One AI request per
  user at a time. Each turn may use the model's whole context window. When
  earlier turns no longer fit, they shed detail oldest first: tool results
  are cut to each card's alias and title, then tool rounds go, and only then
  whole turns, so the user's questions and the replies are sent the longest.
  A conversation's detail measures its next message the same way
  (`chat.Budget.Context`), for the gauge under the chat box.
- **Titles.** A title the model gives, in Categorize or Chat, loses a last
  word Plex already shows (`proposals.CleanTitle`): "Evangelion", not
  "Evangelion Collection". It keeps one that its films' studio or label has
  ("The Criterion Collection"). A title a person types is theirs.
- **New media.** After a sync adds films to a library with managed
  collections, `outputs.new_media` asks the categorize model which collection
  each new film fits. A collection with auto-apply on gets it added; others
  get a proposal.
- **Cost and privacy.** Tokens, latency, failure kind and tool calls are
  recorded per call in `ai_usage`. Settings › Usage shows admins counts read
  from the database (people and who was active, servers, libraries,
  managed outputs, chats and reply times, tokens, failures and proposals by
  model, vectors, syncs per server, webhook events, films written to Plex,
  outputs changed in Plex, work waiting and database size); nothing about
  usage leaves the instance. Usage
  history beyond the app's own rows is kept by triggers and the outputs
  writer: the hours each person was active (`user_activity`) and hourly
  counts of webhook events, films written to Plex and proposals by model
  (`usage_counts`). It, `ai_usage` and the Activity page's `activity_log`
  are pruned hourly past the retention an admin picks (a year by default). Anthropic requests use prompt caching.
  The settings page says plainly that a cloud provider receives titles,
  summaries and chat text.

## Plex

- plex.tv: PIN sign-in, the user, and resources (servers, connections,
  server tokens). Every call sends the stable client identifier headers.
- PMS reads: `/identity` before trusting an endpoint, sections, paged movies
  or shows with GUIDs and cast in the page (500 a page, no per-item
  requests), collections and the user's own playlists.
- PMS writes follow python-plexapi where the reference is wrong: collection
  remove is `DELETE /library/collections/{id}/items/{item}` and delete is
  `DELETE /library/collections/{id}`. Before deleting, the client reads the
  item and refuses anything but a collection or playlist, because the general
  metadata delete removes a film and its files.
- Freshness: a scheduled sync of each server (default every 6 hours) plus an
  optional Plex webhook (`POST /api/v1/webhooks/plex/{secret}`, needs Plex
  Pass). Its `library.new` re-reads only the library it names
  (`plex.sync_library`), since the new film's details must come from Plex
  before new-media handling or categorizing can judge it. A sync of the
  library still waiting stands in for a new one; a running one does not, as
  it may have read the library before the addition, so no `library.new` is
  lost and a burst costs one sync running and one waiting. Only a server
  sync finds libraries added, removed or turned on.
- Entitlements are revalidated every 15 minutes and fail closed. A Plex 401
  revokes the credential and its sessions.

## Auth and security

- Plex-only identity through the PIN flow. Opaque session cookies stored as
  hashes, 30-day idle and 90-day absolute expiry. CSRF token on every unsafe
  method plus an exact `Origin` check against the instance's addresses.
- Route groups: public, signed in, admin. Anyone but an admin gets 404 on
  admin routes.
- Security headers on every response (`nosniff`, `Referrer-Policy:
  same-origin`, frame denial, HSTS on HTTPS addresses). The app shell's CSP is
  SvelteKit's hash-based `csp`, set in `web/vite.config.ts`.
- Public routes are rate limited per client address. The client address is
  the peer's unless the peer is a trusted proxy (Settings > Network).
- Metrics labels come only from small sets the code controls, never from
  user data. Prompts, replies, tokens and keys never go in logs or spans.

## Configuration

The standard install is the image with a `/config` volume holding the SQLite
file and the generated `deployment.key`; backing up `/config` backs up the
instance. Setup and Settings hold everything else: addresses, trusted
proxies, sync schedule, categorize settings, metrics, models, webhook.

The few environment variables live in `internal/config` with their defaults:
database path, listen address (or `PORT`), demo mode, the public demo,
deployment key, public URL, trusted proxies, standard
`OTEL_EXPORTER_OTLP_*`, the builtin model
directory, migrate on start, and test-only switches honoured only with
`MITHRANDIR_TEST_MODE=1`. A removed variable that is still set logs one
warning naming its replacement.

Demo mode (`--demo`) runs the whole app against in-process fakeplex and
fakellm with a temporary database.

The public demo (`--public-demo`) is demo mode for anyone to visit. At
start it signs the demo owner in to fake Plex, syncs, adopts the fake
collections and runs First look, so a visitor lands on a set-up library.
`POST /api/v1/auth/demo` signs each visitor in as that owner, and the web
app calls it instead of showing sign-in. A Huma middleware refuses every
unsafe operation not on its allow list (approving, chat, drafts,
playlists, syncs) with a 403 `demo_mode` error, which the web app shows
as a pop-up. Chat takes only the suggested questions, which fakellm
answers every time (`repeat` scripts), so nothing a visitor types reaches
the next one. Every hour the app restarts in-process on a new temporary
database and fresh fakes, keeping its listener; old cookies then get a
401 and the web app signs in again.

## Jobs, API and UI

- **Jobs** run on a goqite queue in SQLite with Mithrandir's own runner;
  `job_runs` holds what people see. Each kind of job has its own queue (the
  type up to its first dot), one at a time in order, so a chat reply never
  waits behind a sync. Job types: `plex.sync`, `plex.sync_library`, `index.library`,
  `proposals.categorize`, `chat.turn`, `output.*`, `outputs.new_media`.
- **Live updates**: one SSE stream per session (`GET /api/v1/events`) for job
  progress and chat tokens. No polling.
- **API**: Huma operations on chi generate OpenAPI 3.1
  (`api/openapi.json`, committed). The browser client is generated from it.
  Each operation's handler is a method on `httpapi.Deps` named after its
  operation ID; it maps domain errors to HTTP errors, and `internalError`
  logs anything else and answers 500. Error codes the web app matches on,
  such as `server_owner_required`, are `errcode.Error` values, sent as
  `<code>: <message>`. List and summary endpoints read the store with a
  fixed number of queries.
- **MCP**: `/mcp` on the same port serves the chat's library tools
  (`internal/mcpserver`) to agent harnesses, each with a `library` argument,
  plus `list_libraries`, `propose` and `propose_addition`. A request carries an agent token
  (`Authorization: Bearer mth_…`) and acts as its user through the tenancy
  scope; every library a tool names is checked with Plex as the web API
  checks it, and owner-only tools stay owner-only. It keeps no MCP session;
  item aliases last per token (`agent_token_aliases`), so a number means
  the same item across calls and restarts. The read tools only read. The
  propose tools run the chat's draft checks and stage the result straight
  into Review as a run named for the token (`proposal_runs.agent`; the API
  calls its source `agent`) and send a `staged` event so open Review and
  Home pages reload; proposing what Review already holds stages nothing
  new. Only a person's approval in Review reaches Plex. It skips
  the router's Origin check, since MCP clients send none, but refuses any
  Origin that is not Mithrandir's own.
- **UI**: a static SvelteKit build embedded in the binary. Its design
  language and rules are in [ui.md](ui.md).

## Releases

GoReleaser builds Linux and macOS binaries (amd64, arm64) with the UI
embedded, plus one archive of the builtin model, into a draft GitHub release
when a `v*` tag is pushed. Publishing the draft by hand builds the multi-arch
image's version tag and `latest`; every push to main builds `edge`. The image is distroless, listens on 8080 and keeps its data in
`/config`. It starts as root only so the binary can give `/config` to
`PUID`:`PGID` (default 65532) and switch to that user before anything else
runs (`cmd/mithrandir/user.go`); with `--user` it starts as that user.
The Unraid Community Applications listing is `deploy/unraid/mithrandir.xml`
plus `ca_profile.xml` at the root. CA reads both from main, so a merge
updates the listing; `unraid_test.go` checks them against the image, the
release tags and the install guide. The template's `<Changes>` block is the
change log Unraid shows. Nothing fills it in, so each release adds a dated
entry at the top with a few highlights and a link to its release notes, and
drops the oldest so only the last three releases remain.
The homepage, https://silmarilsoftware.github.io/mithrandir/, is `site/`
plus the README's media, built by `make site`. `pages.yml` publishes it to
GitHub Pages when either changes on main and after each release, so it names
the newest version; `site_test.go` checks it against the README, the media
and the app's wizard.
