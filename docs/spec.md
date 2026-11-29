# Mithrandir — Rebuild Specification

2026-11-22 · Mike

## Summary

Mithrandir is a self-hosted Plex assistant for homelab admins. It reads a Plex server's movie libraries, uses an AI model to propose collections and playlists, and writes to Plex only after a person approves. It ships as one Go binary in one Docker image, with an embedded web UI and a SQLite database.

The proof of concept is complete. This document is the basis for the real implementation. It combines two earlier documents and turns their recommendations into decisions:

- [Mithrandir POC — Technical Spec](https://claude.ai/artifact/813r7BgKe2Ub5u8cwAuahR): what the POC (SilmarilSoftware/mithrandir, commit `512f243`) does, and what went wrong.
- [Mithrandir rebuild — Technology Analysis](https://claude.ai/artifact/AEwV9SUde51phcqRWp9Vio): which technology to keep or change. Every verdict in its scorecard is accepted.

**What stays from the POC:** the product boundary (AI proposes, a person approves, only someone with the right Plex role writes), Plex-only sign-in, the security core, and the Go + SQLite + sqlc + SvelteKit stack.

**What changes:** one candidate engine behind two entry points (auto-categorization and chat), role-based outputs (owners get collections, shared users get playlists), pluggable model providers through Genkit Go with native tool calling, background jobs with live streaming, a schema-first API, real migrations, the official Plex API, and a testing setup built around owned fakes.

**Development platform:** the rebuild will be built with GitHub, Claude remote environments and Railway. How the work is broken down and how that setup works is out of scope here and follows approval of this document.

Labels used below: **Decided** means Mike made the call on 22 Nov 2026. **Verify** means a fact that still needs checking against official docs before code depends on it.

## Product

**Who it is for (Decided).** Plex admins who self-host. They run Mithrandir next to Plex and a model server, usually on the same homelab box or NAS. Multi-user is in scope: the people the admin shares Plex with can sign in and use it too.

**Two kinds of role.** Mithrandir has its own instance roles, and Plex decides what each person may write on each server. They are separate checks.

| Role | Where it comes from | What it can do |
| --- | --- | --- |
| Instance admin | Mithrandir (first claimant, or invited as admin) | Invite and manage users, configure model providers and keys, view instance status |
| Member | Mithrandir invitation | Connect the Plex servers they can reach and use them |
| Plex server owner | Plex reports the user owns that server | Full collection experience: auto-categorize, chat, review, apply, update, delete collections |
| Plex shared user | Plex reports the server is shared with them | Chat and suggestions, saved as their own Plex playlists that they create, edit and delete |

**Two core features (Decided).** Both are first class and share one candidate engine and one staging path.

1. **Auto-categorization.** After the first sync, a background job proposes collections for the whole library without being asked (once the semantic index exists, after the first ready index instead). It judges the library a batch at a time, strongest groups first: the library page offers the next batch, and a run after a later sync starts only when no proposals from an earlier run wait for review. It never judges the same group twice unless the group gained an item. It runs only for a server Plex reports the user as owning, with a categorize model picked. Results land in the review queue.
2. **Conversational builder (must have).** A chat scoped to one library. The model searches, filters and inspects the catalog with server-owned tools, then drafts a collection or playlist. The UI shows the draft as a card with its posters and a Send to review button that stages it; nothing is staged by parsing the user's words. Replies, saved and streaming, render a small Markdown subset (paragraphs, bold, italic, inline code, lists one level deep, headings as bold paragraphs) built as UI nodes, never as HTML: raw HTML, links, images and tables stay plain text, and unclosed markers show as text until they close. The user's own messages stay plain text.

**Role-based outputs (Decided).** Every proposal has a target: a **collection** (owner only, library-wide, visible to everyone with access to that library) or a **playlist** (personal, private to that user unless they share it in Plex). The target is set by the user's role on that server. Verify: the permission facts behind this come from Plex forum answers; confirm them against the official PMS API docs and a test shared account.

**Product boundary (kept).** The AI proposes, a person reviews and edits, and only a user Plex currently allows to write that target can apply it. Mithrandir never writes to Plex on its own, with one exception: after a sync finds an output the user applied or adopted changed in Plex, it re-syncs that output back to the films the user approved or adopted (F8, `output.resync`).

## Features

Each POC feature (F1 to F8 in the tech spec) carries forward with the changes listed. New features follow.

### Carried from the POC

| Feature | Keep from the POC | Change in the rebuild |
| --- | --- | --- |
| F1. Instance setup and membership | One-time setup link (single use, 30 min, in the URL fragment, rotated on restart); 24-hour member invite links, created by an admin, stored as hashes and shown once as `/invite#<capability>`; disable (ends their sessions) and purge (deletes the user and everything they own) users; an admin cannot disable or remove themselves, and the last active admin cannot be disabled or removed (409) | None beyond the new API contract |
| F2. Plex sign-in and sessions | Plex PIN flow with `login`, `setup`, `member` kinds and validated `returnTo`; opaque `HttpOnly; Secure; SameSite=Lax` session cookie stored as a hash; 30-day idle and 90-day absolute expiry; CSRF token plus exact `Origin` check; Plex `401` revokes the credential and sessions | Keep PIN sign-in. Track Plex's JWT device auth and adopt it only when Plex requires it |
| F3. Plex servers and sync | Discovery through plex.tv resources; identity check on each endpoint; endpoint preference (local direct, remote direct, relay); 15-minute entitlement revalidation that fails closed; one active sync per connection; soft delete of unseen items | Sync becomes a queued job with streamed progress; add scheduled sync; record the user's role (owner or shared) per connection; build on the official PMS API; a section the server no longer lists marks its library gone, which keeps its items and proposals but hides it from library lists, categorize, indexing and chat, makes its routes 404 and stops its proposals from applying, until a later sync sees the section again; sync, indexing and categorize skip a library an admin turned off (library selection, `docs/specs/ui-redesign.md`) |
| F4. Catalog browsing | Libraries with counts and index state; item list, search and detail | Fix the orphaned items page (app frame, search, paging) |
| F5. Semantic index | Deterministic per-item document, content hash and model fingerprint, incremental re-embed, atomic publish, chat waits for a ready index, never auto-pull models | Embedding provider configured separately; the builtin model is the default, so a new instance indexes with no setup |
| F6. Batch generation | Heuristic candidate discovery (existing collections, title roots and sequels, collection/label/studio buckets, shared tokens); 2 to 30 items per group; two-phase validation | Becomes **auto-categorization**: a background job using the shared candidate engine and native structured output |
| F7. Collection chat agent | Library-scoped conversations, auto titles, server-owned tools, budgets, one AI request per user | Native tool calling; `create_collection_proposal` replaced by `draft_proposal` plus a Send to review button; tokens streamed; works for playlists too |
| F8. Review and apply | Review with search-to-add, remove, approve, reject, re-stage; edits blocked once apply starts; claim-then-apply with a durable remote result | Apply runs as a job; adds update, re-sync and delete for managed collections and playlists; adopt existing Plex collections by rating key; reconcile `apply_uncertain` automatically |

The POC's prompt debug view stays as an admin-only diagnostic. Each chat turn records what it sent to the model, per model call: the system prompt, the names of the tools offered, the conversation after budgeting (stored once, since each call sends it followed by the earlier calls' replies and tool results), each reply's tool calls and results, its token usage, and the error of a failed turn. Only each user's last 20 turns are kept; saving a turn prunes older ones. An admin reads one of their own turns, named by the user message it answered, at `GET /api/v1/admin/chat-turns/{id}/debug` or on the page `/settings/debug/turns/{id}`, which a "Debug this turn" link on the answer to each of the admin's own messages in the chat opens; anyone else's turn, and any non-admin, gets 404. Chat requests never carry API keys or Plex tokens, so the view cannot show them.

### New in the rebuild

- **Playlists for shared users:** create, edit and delete personal Plex playlists from proposals.
- **Full lifecycle for managed outputs:** update membership, re-sync after library changes, and delete, for both collections and playlists Mithrandir created or adopted.
- **Model provider settings:** admins add local or cloud providers, pick a model per role (chat, categorize, embed), and test the connection from the UI.
- **Live progress:** one event stream per session shows sync, indexing, auto-categorization and chat progress without polling.
- **Scheduled sync:** catalogs and embeddings refresh on an interval (`sync.interval`, default 6 hours). Once a minute the schedule queues `plex.sync` for every connection whose last sync finished at least one interval ago, or never finished, skipping a connection with a sync queued or running. It is the same job as the Sync button, so indexing and auto-categorize follow it and its progress shows the same way; the run records its trigger (`schedule` or `manual`), and Home says "Syncing automatically" while it runs and "Synced automatically" on the library card afterwards. Library cards on Home show when the schedule next syncs the library's server ("Next sync in 4 hours"). Demo mode keeps the schedule off.
- **Demo mode:** `mithrandir --demo` runs the whole app against bundled fake Plex and model servers, with no Plex server or GPU.
- **Metrics:** a Prometheus `/metrics` endpoint and optional OpenTelemetry export.
- **Design for more than movies:** the item model, documents and prompts are not movie-specific, though v1 ships movies only.

## Technology decisions

All scorecard verdicts from the technology analysis are accepted (Decided). The table states each one as the choice for the rebuild.

| Area | Decision | Replaces in the POC |
| --- | --- | --- |
| Backend language | Go, `net/http` with `chi` for route groups and per-group middleware, `slog` | Same (kept) |
| Database | SQLite through pure-Go `modernc.org/sqlite`, WAL, CGO off; one file in the `/config` volume | Same (kept) |
| Query layer | `sqlc`, with the tenancy predicate centralized in one view or helper | Same, minus 65 pasted predicates |
| Migrations | Versioned Goose migrations from `0001`; a shipped migration is never edited | Single baseline plus "schema epoch" wipe |
| Vector search | Exact cosine scan over normal tables, run in Go because the pure-Go driver cannot load `sqlite-vec` (ADR 0011); vectors stored in `sqlite-vec`'s format; no ANN index | `sqlite-vec` |
| Embedding model | Swappable, configured separately from chat; the builtin `granite-embedding-small-english-r2`, run inside Mithrandir, is the default (ADR 0012, ADR 0015); `embeddinggemma` is the model suggested on Ollama | `embeddinggemma` hard default |
| LLM runtime interface | Chat-style APIs with native features (Ollama `/api/chat`, OpenAI-compatible, Anthropic, Gemini) | Ollama `/api/generate` only |
| Model output | Native tool calling, plus JSON-schema structured output generated from Go types | JSON described in the prompt with `format: json` |
| AI framework | Genkit Go, used thinly behind an internal interface Mithrandir owns | Hand-written Ollama adapter |
| Plex integration | Typed client built on the official PMS API docs (Sep 2025), behind an interface | Reverse-engineered calls |
| Background work | `goqite` persistent queue in SQLite with a jobs runner | Goroutines plus a sync-jobs table |
| Live updates | Server-Sent Events, one stream per session | 2-second polling |
| API contract | Huma generates OpenAPI 3.1 from Go handlers; `openapi-typescript` + `openapi-fetch` generate the browser client | Hand-mirrored Go and TS types |
| Frontend | SvelteKit 2 / Svelte 5 static build embedded in the binary, Tailwind v4, shadcn-svelte | Same (kept) |
| Auth | Plex PIN sign-in, opaque cookie sessions, standard-library crypto; watch Plex JWT device auth | Same (kept) |
| CSP | SvelteKit's built-in hash-based CSP (`kit.csp`) | Per-response nonce from a custom HTML tokenizer |
| Observability | `slog` with the OpenTelemetry bridge; OTLP export when configured; Prometheus `/metrics` | `slog` only |
| Build and CI | Go `tool` directive for sqlc, goose and linters; `pnpm install --frozen-lockfile` everywhere; GoReleaser for multi-arch binaries and image; amd64 image built and smoke-tested on every PR, arm64 on main | Makefile with `@latest` tools, no image build in CI |
| AI quality | Golden-set eval of proposal quality, run nightly and before model or prompt changes | None |

**Deployment shape (Decided).** One binary in one Docker image for homelab self-hosting. SQLite and goqite, no Postgres or River. The model server (Ollama or any compatible server) stays an external service the admin points Mithrandir at; it is not bundled.

**Rejected alternatives, for the record:** TypeScript on Bun or Node and Rust for the backend; Postgres, libSQL/Turso and pgvector for storage; React + Vite, HTMX and SolidJS for the frontend; Eino, Bifrost, LangChainGo, the LiteLLM proxy and a hand-rolled multi-SDK layer for AI. Reasons are in the technology analysis.

## Architecture

A modular monolith, as in the POC: one Go process serves the embedded UI and the API, runs jobs, and owns one SQLite file. plex.tv, the Plex Media Server and the model servers are the only outside systems, and each is reached at a configurable URL so tests can swap in a fake.

![Rebuild architecture · one binary, three outside systems](images/architecture.png)

Requests flow HTTP handler → domain core → store or outside adapter. Slow work is enqueued as a job and reports progress over SSE. There is no process-wide Plex client: each call resolves a client from the user's stored, verified connection.

**Packages** (`internal/`, adapted from the POC):

| Package | Responsibility |
| --- | --- |
| `app` | Wiring, startup, shutdown, demo mode |
| `config` | YAML plus environment overrides, validation |
| `httpapi` | chi router groups (public, signed in, tenant, admin), Huma operations, middleware, SSE |
| `auth` | Plex PIN flow, sessions, CSRF, invitations, roles |
| `plex` | Typed plex.tv and PMS clients from the official docs; endpoint verification and SSRF guard |
| `connections` | Discovery, connect, entitlement freshness, owner or shared role per server |
| `catalog` | Library sync and reconcile |
| `index` | Documents, embeddings, atomic publish |
| `candidates` | The one candidate engine: heuristics plus model validation, used by both features |
| `proposals` | Proposal model, review, targets (collection or playlist), staging |
| `categorize` | The `proposals.categorize` job: one model call per candidate group, validation and retry, the work table, staging the `auto` run |
| `chat` | Agent loop, tool registry, budgets |
| `outputs` | Apply, update, re-sync, delete and adopt for collections and playlists; the claim-then-apply state machine |
| `ai` | Mithrandir's provider interface and its Genkit implementation; provider settings |
| `jobs` | goqite runner, job types, schedules, progress events |
| `store` | sqlc queries, the central tenancy scope, migrations |
| `web` | Embedded static UI |

**Rules that keep it testable:** inject a clock, ID generator and randomness; keep the candidate engine, budgets and state machines as plain functions over data; let tests drain the job queue on demand.

**Startup:** load and validate config, open SQLite, run Goose migrations, ensure the Plex client identifier, let goqite recover in-flight jobs (replacing the POC's hand-written reconcile), move abandoned apply claims to `apply_uncertain`, issue a setup link if there are no users, start schedules, then serve.

## Data model

All state stays in one SQLite file. The POC's 25-table schema is the starting point; its tenancy design carries over unchanged: text UUID keys, composite foreign keys such as `(id, user_id)` so a child row cannot point at another user's parent, and every query scoped to the signed-in user with a fresh, connected entitlement. Foreign or inaccessible IDs return 404, never 403.

**Conventions (new):**

- Goose versioned migrations from `0001`; the `schema_meta` epoch table goes away.
- One timestamp convention for every column, instead of the POC's mix of `TEXT CURRENT_TIMESTAMP` and Unix integers. Proposal: UTC Unix milliseconds in `INTEGER` columns.
- The tenancy predicate lives in one place, with the POC's cross-tenant tests kept. In SQL it is the `tenant_users` view (active users only), which every tenant query joins; in Go it is `store.Tenant`, the only caller that supplies a `user_id`. Later per-library scoping builds on it (a view such as `active_libraries_for_user`). Instance-wide admin work (users, invitations) goes through `store.Admin`, reached from a `Tenant` whose user is an admin; each of its statements also checks in SQL that the acting user is still an active admin.
- Every row has a text UUID primary key, including sessions and sign-in flows, whose token and state hashes are unique columns rather than keys. Sealed secrets are `BLOB` columns named `*_sealed`.
- Item tables carry a media type so later libraries (shows, music) need no redesign, though v1 syncs movies only.

### Tables

| Area | Tables | Change from the POC |
| --- | --- | --- |
| Instance | `app_settings` | Kept: stable `X-Plex-Client-Identifier` |
| Identity | `users`, `plex_credentials`, `auth_sessions`, `invitations`, `auth_flows` | Kept as designed |
| Plex | `plex_connections` | Add the user's role on the server (`owner` or `shared`), refreshed with the entitlement |
| Jobs | goqite's queue table, plus `job_runs` | New: `job_runs` keeps history, progress and errors per job for the UI; replaces `plex_connection_syncs` |
| Catalog | `libraries`, `library_items`, `library_item_facets`, `library_item_guids`, `plex_collections`, `plex_collection_items` | Add media type and the item summary; facets are director, genre, actor, studio and Plex label; drop the unused per-item `raw_metadata` JSON |
| Playlists | `plex_playlists`, `plex_playlist_items` | New: mirror of each user's own playlists, for adoption and re-sync |
| Search | `library_item_embeddings`, `library_embedding_indexes` | Kept: model fingerprint, content hash, atomic `ready` publish |
| Proposals | `proposal_runs`, `proposals`, `proposal_items`, `proposal_apply_results`, `categorize_results` | Renamed from `collection_*`; runs belong to one library and record their source (`auto` or `chat`); proposals record their target (`collection` or `playlist`); items must come from the run's library. New: `categorize_results` is auto-categorization's work table, one row per judged group, cleared when the run stages; `categorize_verdicts` remembers each judged group with the items it had, so later runs skip it until it gains an item |
| Chat | `chat_conversations`, `chat_messages`, `chat_proposals` | Messages store native tool calls and results |
| Outputs | `managed_outputs`, `managed_output_items`, `managed_output_edits` | Replaces `managed_collections`: kind (`collection` or `playlist`), owning user, library, Plex rating key, last proposal, last sync; the films last written to it, in order; the films an edit asks for while its update runs; when it was deleted from Plex (a deleted output is kept but left out of every read) |
| AI settings | `ai_providers`, `ai_role_models`, `ai_usage` | New: provider type, base URL, sealed API key, capability flags; model per role; tokens and latency per call |

### Proposal lifecycle

The POC's states stay: `staged`, `approved` and `rejected` move freely among themselves, and items can be edited only while `staged` or `approved`. The state machine is a plain function in the `proposals` package; the store changes a state only as a compare-and-swap from the state the caller read. Apply runs `approved → applying → apply_pending → applied`, or `applying → apply_uncertain`. The durable remote result (`proposal_apply_results`) means finishing an apply never creates a second collection or playlist.

New in the rebuild: an `apply_uncertain` proposal is reconciled by a job that looks for the output in Plex by title and membership, instead of leaving the user to check by hand. The `output.reconcile` job is queued when an apply ends uncertain and, at startup, for every `apply_uncertain` proposal (after claims left `applying` move there). It only reads Plex: a collection in the run's library with the proposal's title and exactly its items moves the proposal `apply_uncertain → apply_pending → applied` with a managed output; otherwise it goes back to `approved` and can be applied again. If Plex cannot be read, the job retries and the proposal stays `apply_uncertain`. Only these jobs move a proposal out of the apply states: approve, reject and re-stage answer 409 for them. Applied outputs become `managed_outputs` that can later be updated, re-synced or deleted.

## AI layer

This is the part of the POC that changes most. The POC described tools and output in prose and asked Ollama's `/api/generate` for `format: json`; the rebuild uses each provider's native tool calling and JSON-schema output.

### One candidate engine, two entry points

Auto-categorization and chat share the `candidates` and `proposals` packages, one set of schemas and one staging path.

- **Auto-categorization job:** heuristic discovery (series by how titles start, director, studio and Plex label buckets; groups of 2 to 30, at least 3 for a director or studio) produces candidates, never a group the library already has as a Plex collection, proposal or output, nor a director or studio whose films are only one or two series; the `categorize` model judges and names one group per call from compact item cards, with structured output and no tools, and may only remove items, never add them; every answer is validated, retried once and otherwise dropped. A proposal's type comes from its group's source, and an answer that keeps the group as another kind of collection is a drop. Each result is saved as it arrives so the job can resume, and the whole run stages as one `auto` run at the end, after the kept results are consolidated so a run proposes each collection once (results named alike become one, one named like a Plex collection is dropped, and one that belongs to a collection proposal still in review adds its new items to that proposal instead of becoming a second one). A run judges a batch of at most 25 groups, strongest first, and remembers each verdict, so the next run judges the next batch and no group is judged twice unless it gained an item; no call contains the whole library. Card detail and the per-call budget come from the model's context window. It runs after syncs (until the semantic index exists) and again after later syncs when no proposals from an earlier run wait for review, and skips candidates that match an existing proposal or managed output. Details: `docs/specs/agent-context.md`.
- **Chat turn job:** the agent loop runs with the tools below, streams tokens over SSE, and ends with a draft the user can stage. The loop is Mithrandir's own, not the provider library's: each model call gets the tools only and hands its tool calls back, so the turn checks them against the budgets, runs them and saves every call, result and reply as it goes. `ask_user` ends the turn with its question as the reply. A `draft_proposal` call whose arguments fail validation (title, a known type, 2 to 200 item aliases of the library, `collection` only for the server owner; the target defaults to `collection` for the owner and `playlist` otherwise) gets the error as its result and one retry; a second failure gets one structured call without tools, and if that fails too the turn ends with a readable error. A turn is not retried: its error fails the `chat.turn` job and the user sends again. A turn a restart cut off runs again after recovery: it first deletes the messages, with their drafts, that the cut-off attempt saved after the user's message, so the round shows once. The aliases a conversation handed out are saved with it, so an alias means the same item in every turn. After its first turn an untitled conversation gets a short title from the `chat` model, in the same job; after a failed turn, or when the model gives no usable title, the first words of the user's first message stand in. Saving the title or the aliases happens after the turn, so a failure there is logged and does not fail it; an untitled conversation tries for a title again after its next turn.
- **One set of proposal types** for both paths: `series`, `universe`, `actor`, `director`, `genre`, `decade`, `year`, `studio`, `label`, `plex_collection` (the POC's batch path accepted only two).

### Chat tools

| Tool | Purpose |
| --- | --- |
| `search_library` | Semantic search over the index |
| `filter_library` | Metadata filters (actor, director, genre, collection, label, studio, year, year range, runtime range in minutes) in scoped SQL |
| `inspect_items` | Exact facts for known item IDs |
| `suggest_candidates` | The shared heuristic engine, on demand |
| `ask_user` | End the turn with a question |
| `draft_proposal` | Produce a structured draft (title, type, items, explanation, target). It stages nothing; the UI shows it with a Stage button |

Tool schemas are defined once in Go and generated for the provider. The tools live in a registry in `internal/chat` that does not depend on its caller, so another one (such as an MCP server) can serve them. Library tools answer with item cards, not raw rows: each card starts with an alias that keeps meaning the same item for the whole conversation, and the model uses aliases only in tool calls (`inspect_items`, drafts); its replies name films by title (with the year when two share a title), never by alias. `filter_library` text filters match exactly, ignoring case, and results are paged with an offset. Its `minMinutes` and `maxMinutes` bound the runtime, rounded to the minute, inclusive; an item whose runtime Plex did not report never matches them, and a runtime filter that matches nothing says so in a note. Chat item cards show the runtime after the year (`Alien (1979, 117 min)`); categorization cards do not. `search_library` embeds the query with the `embed` model and ranks the items of the ready index only; with no ready index, or one built by another model, it answers with a note that `filter_library` still works. `suggest_candidates` returns the same groups auto-categorization finds (optionally of one type), each with its evidence and item aliases, strongest first, as many as fit the item budget. The POC's budgets stay (message size, calls per response, tool argument and result sizes, history and total prompt caps, one AI request per user) and are now enforced around Genkit calls. Catch errors inside each tool and return them to the model as a tool result.

**Do not combine tools and a JSON-schema constraint in one request on small local models.** Testing reported in November 2026 found tool calls fail when both are set on Ollama. Run the loop with tools only and make a separate structured call for the final draft when the model needs it.

### Model providers and Genkit

**Goal (Decided):** an admin can plug in a local model or any major cloud provider (Anthropic, OpenAI, Google, OpenRouter) from the settings page, without a rebuild.

**Framework (Decided): Genkit Go, used thinly.** Mithrandir owns a small `ai` interface with two capabilities, chat with tools and optional structured output, and embed, plus capability flags (tools, JSON-schema output, streaming, context size). Genkit implements it. The rest of the app never imports Genkit.

- Use Genkit's stable generate, tool, structured output and embedder APIs. Skip flows, the dev UI and the preview agent APIs.
- Pin the Genkit version and upgrade on purpose; plugin APIs have been deprecated in recent releases.
- First implementation task: confirm the Ollama, OpenAI-compatible, Anthropic and Google GenAI plugins handle tools, structured output and embeddings for the models Mithrandir will recommend.

| Plugin group | Covers |
| --- | --- |
| OpenAI-compatible (base URL) and Ollama | OpenAI, OpenRouter, Ollama, llama.cpp server, LM Studio, vLLM, LocalAI, Groq, Together AI, Fireworks, DeepInfra, Cerebras, Mistral, xAI, DeepSeek, Vercel AI Gateway, Cloudflare AI Gateway, Portkey, a LiteLLM proxy, Azure OpenAI |
| Anthropic | Claude models, with native strict tool use and structured output |
| Google GenAI | Gemini models, on the Gemini API or Vertex AI |

AWS Bedrock is deferred until someone asks for it.

**Provider settings (Decided):** a provider row has a type (`openai_compatible`, `ollama`, `anthropic`, `google` or `builtin`), a name, a base URL (required for the first two), capability flags and an optional API key. A `builtin` provider takes no base URL and no key: it runs `granite-embedding-small-english-r2` (384 dimensions) inside Mithrandir, in pure Go, from files in `models.builtin_dir` that the image ships and that are checked against pinned sha256 sums before loading, and serves only the `embed` role; picking it for `chat` or `categorize`, or testing it as a chat model, is a 422 (ADR 0015). Each role (`chat`, `categorize`, `embed`) points at one provider and a model name. API keys are write-only: they are sealed with the deployment key, bound to their provider row, never logged, and the API only says whether one is set; an update without a key keeps it, unless the base URL now names another scheme, host or port, which removes it (a key only ever goes to the host it was entered for, and the settings form asks for it again), and an empty key removes it. Every request to a model host (model list, test, chat, categorize, embed) is checked at dial time: link-local and cloud metadata addresses are refused, with the same list as the Plex guard, while private and loopback addresses stay allowed because Ollama usually runs on the LAN; proxy settings are ignored so the check sees the real host, and a redirect to another host is refused (ADR 0016). A chat turn that fails because the model's host failed tells the user a short reason; the host's own error text, which can name its internal URL, is kept for the admin's turn debug view. A provider picked for a role cannot be deleted (409) until the role moves. Demo mode seeds one keyless provider at the bundled fakellm for every role, and only on an instance with no provider yet; since fakellm gets a new loopback port at each start, a demo on a kept database moves that provider to the current address at startup. Because any visitor to a demo is its admin, demo mode also fixes the model settings: adding, changing or deleting a provider and picking a role's model answer 403 "the demo's model settings are fixed", the model list, the test and every model call refuse any host but the bundled fakellm before sending anything, and the settings page and setup show them read-only (the provider list says `fixed`).

**Provider presets.** Ship common hosts as presets in the settings dropdown (name, base URL, auth header, how to list models, whether a key is required, and default capability flags), so an admin picks "OpenRouter" and pastes a key. Picking a preset fills in its endpoint (Anthropic's included), name and capability flags; a cloud preset requires a key; "Other OpenAI-compatible server" covers any other host. Presets are data (`internal/ai/presets.json`, served at `GET /api/v1/admin/model-provider-presets`), so adding a host is a config change. The first presets are OpenAI, OpenRouter, Anthropic, Ollama and Google; Google is listed as not yet supported until its plugin is wired in. Voyage AI (`https://api.voyageai.com/v1`, Bearer key, 200M free tokens per account) is a preset for Anthropic-only users who need embeddings: it is offered for Embed only (a preset's optional `roles` limits the roles its providers can be picked for, the providers list returns each provider's `roles`, and any other pick is refused with 422), it has no model list so the admin types a name with `voyage-4-lite` suggested (the model list API returns a preset's `suggested` model), and its embedding requests send `encoding_format: null` because Voyage accepts only null or base64 where Genkit sends `float`. A stored provider belongs to a preset when its type and base URL match. For OpenRouter, the model list reports price and support for tools and structured output; the model list API returns the reported tool, structured output and context size per model so the settings page can fill the capability flags, and price can feed cost tracking later. A **Test** button runs a tiny tool call and a schema call before any job uses the provider, because "OpenAI-compatible" support varies by host and model. The test always tries tools, uses native schema output only if the provider's flag is on, and reports each check as passed or failed with a readable reason; a failed check is a result, not an error. The model picker lists the host's models where it can (OpenAI-compatible `/models`, Ollama `/api/tags`, Anthropic `/v1/models`); otherwise, or when listing fails (with the reason shown), the admin types a model name. A role saves as soon as its model is picked. Anthropic has no embedding models, so it cannot be picked for Embed (422).

**A model per role.** Three roles, each naming a provider and a model: `chat` (conversation and tools), `categorize` (bulk auto-categorization, where a cheaper or local model fits) and `embed`.

**Embeddings stay local by default.** Anthropic has no embeddings endpoint, and a cloud embedding model would receive every film's text on the first index (later syncs send only the films whose text changed, since indexing is incremental). The embedding provider is configured separately from chat, and the default is the `builtin` provider, which embeds inside Mithrandir with no outside model server (ADR 0015): while no Embed model is picked and the builtin model's files are installed, startup adds a `builtin` provider named "Built-in (Granite small r2)" (or reuses one) and picks it for Embed, so a new instance builds its semantic index on the first sync. A picked Embed model is never changed, demo mode keeps its fake model, and without the files Embed stays unpicked. The model settings page marks the builtin provider as the default for Embed and offers no test or edit for it; Ollama and OpenAI-compatible models stay selectable. The builtin provider is listed first for Embed. When an OpenAI or OpenRouter provider exists, or any other OpenAI-compatible host lists the model, the Embed row suggests OpenAI's `text-embedding-3-small` on it (`openai/text-embedding-3-small` on OpenRouter) with a rough one-time cost for the enabled libraries (films × about 130 tokens × $0.02 per million) and a note that titles, cast and summaries are sent to that provider; one click picks it like any other Embed model. Changing the embedding model triggers an incremental re-embed through the stored fingerprint.

**Keys, privacy and cost.** API keys are sealed with the deployment key like Plex tokens and never returned to the browser. The settings page says plainly that a cloud provider receives movie titles, summaries and chat text. Tokens and latency are logged per call in `ai_usage` (provider, role, model, tokens in and out, latency, success), including the calls an admin's provider test makes. A call's tokens are the sum over every model round of its tool loop, and a call that fails after reaching the model still records the tokens it spent. Admins read the totals per provider for a period (default: the current calendar month in UTC) at `GET /api/v1/admin/model-usage`. Before a categorization, its panel shows a rough estimate of the next run (see docs/specs/agent-context.md, Cost and run size): a token range and, when the model's price is known, a cost range in US dollars. Prices come from optional per-model `prices` in the provider presets (Anthropic's are listed) or from the host's model list where it reports them (OpenRouter; looked up at most once an hour per provider, or once a minute after the lookup fails); a model without a known price, such as a local one, shows no cost. After a run the panel shows the calls and tokens `ai_usage` recorded while it ran. Each provider has an optional monthly token cap: once its calls this calendar month (UTC) reach it, further calls are refused before anything is sent, and the job fails with an error that names the provider and the cap.

**Model choice.** No hard-coded model. Ship a recommended default per hardware tier, chosen with the eval set. The POC's `gemma4:latest` default should be re-tested; generation models were not benchmarked for this document.

## Plex integration and security

### Plex

Build a typed client on the official Plex Media Server API documentation Plex published in September 2025 (developer.plex.tv), generated from its spec where one is available, and keep it behind an interface. No usable spec file is available yet, so the client is hand-written and each call is checked against the reference and named by its operation ID (ADR 0014). Plex does not review or endorse third-party tools.

**plex.tv (cloud):** PIN create and poll, current user, and resources (owned and shared servers with their connections and server tokens). Every call sends the `X-Plex-Client-Identifier`, product, version, platform and device headers from `app_settings`.

**Plex Media Server:**

- Read: `/identity` before trusting an endpoint; library sections; paged movies with GUIDs, cast and crew in the page (`includeGuids=1`, no per-movie requests); single-item metadata; existing collections and their items; the user's own playlists.
- Write, owners: create, update membership, and delete collections. The POC only created them. Verified calls: `POST /library/collections` (`type`, `title`, `smart=0`, `sectionId`, `uri=server://{machineIdentifier}/com.plexapp.plugins.library/library/metadata/{keys}`), `PUT /library/collections/{id}/items?uri=` to add, `DELETE /library/collections/{id}/items/{itemId}` to remove one item, and `DELETE /library/collections/{id}` to delete, as python-plexapi does. The reference documents a `PUT` for the remove and a section route for the delete; on the real test server the `PUT` answered not found and the section route left the collection in place (issue 301). Before deleting, the client reads the item and refuses anything but a collection, since the general `DELETE /library/metadata/{id}` removes a movie and its files. A 403 on a collection write means Plex does not take the token as the owner's and maps to `server_owner_required`.
- Write, shared users: create, update and delete their own playlists, each with their own server token: `GET /playlists?playlistType=video`, `GET /playlists/{id}/items`, `POST /playlists` (`type=video`, `title`, `smart=0`, the same `uri`), `PUT /playlists/{id}/items?uri=` to add (a movie already in it is added again), `DELETE /playlists/{id}/items/{playlistItemID}` to remove one entry, and `DELETE /playlists/{id}` after reading `GET /playlists/{id}` to check it is a playlist. Another account's playlist answers 404. The reference copy checked (1.1.1) lists only `uri` and `playQueueID` for create and names the entry segment `generatorId`; the calls follow python-plexapi there. Operation IDs are on each client method; see ADR 0014.
- Verify: the playlist calls against the official docs; then, on a disposable test server and a test shared account, the collection writes, the playlist calls, and that a shared user's server token can manage their own playlists but not collections, before building on them.

**Freshness:** scheduled sync on an interval is the baseline. Plex webhooks need Plex Pass and a public endpoint, so they are optional. The PMS notification stream may allow reacting to library changes; verify it before relying on it.

**Endpoint safety (kept):** the dialer rejects private, loopback and other non-public addresses (including carrier-grade NAT, NAT64 and 6to4) unless the host is a `*.plex.direct` name reached over HTTPS, which is how Plex issues certificates for LAN servers; that connection is used only after the certificate verifies for the name. Plain HTTP gets no `*.plex.direct` exception. Link-local addresses (169.254.0.0/16, fe80::/10) and cloud metadata addresses are rejected for every name, `*.plex.direct` included. The Plex client never follows redirects; a 3xx answer is an error. This is the SSRF guard for Plex-advertised URIs; ADR 0013 records why `*.plex.direct` is trusted.

### Auth and security

The POC's security core was its strongest part and carries over as designed:

- Plex-only identity, the setup capability, admin invitations, opaque cookie sessions, CSRF token plus exact-origin checks.
- AES-256-GCM sealing with associated data bound to each row, for Plex tokens, CSRF tokens, PIN codes and now model API keys, all under one deployment key that must be backed up with the database.
- Capabilities and session tokens stored only as SHA-256 hashes.
- Tenant scope enforced in SQL; 404 for foreign IDs.
- Middleware: request ID, security headers, panic recovery, trusted-proxy real IP (only through configured proxy CIDRs), JSON body cap, auth rate limit, one AI request per user.
- Security headers on every response: `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `X-Frame-Options: DENY` and `Content-Security-Policy: frame-ancestors 'none'` (beside the app shell's meta policy; the poster route sends its stricter `default-src 'none'; frame-ancestors 'none'`), plus `Strict-Transport-Security: max-age=31536000` when `server.public_url` is HTTPS ([ADR 0017](adr/0017-security-headers-and-host-cookies.md)).

**Public route limits.** The client address is the peer's, unless the peer is in `server.trusted_proxies`; then it is the nearest `X-Forwarded-For` entry that is not a trusted proxy, so entries a client wrote itself never count. IPv6 clients share a budget per /64. Each address may start 20 sign-ins at once and one more every 6 seconds (`POST /api/v1/auth/plex/start`), and make 60 requests at once and one more a second to `POST /api/v1/auth/plex/poll` and `POST /api/v1/setup/check` together; past that the answer is 429 with `Retry-After`. While 100 sign-ins wait for approval across every address, a new one gets 429 before any PIN is made at plex.tv. Sign-in flows, sessions and invitations that expired, were consumed or were revoked more than a day ago are deleted at startup and hourly. One AI request per user means one chat turn queued or running at a time across all of a user's conversations. The HTTP server closes idle connections after 2 minutes, caps request headers at 64 KB and gives each request body 30 seconds to arrive; it has no overall read or write timeout, which would cut off the event stream.

**Sessions.** The cookie is `__Host-mithrandir_session` when `server.public_url` is HTTPS, otherwise `mithrandir_session`; the sign-in state cookie follows the same rule (`__Host-mithrandir_signin` on `/`, or `mithrandir_signin` on `/api/v1/auth/plex`). Once the names are prefixed a plain-named cookie is never read: a request with only that cookie gets 401 and the cookie cleared, and logout clears both names. A request moves the idle expiry forward (at most one write a minute) but never past the absolute expiry. Routes sit in three chi groups: public, signed in, and admin, where anyone but an admin gets 404. `GET /api/v1/auth/session` returns the signed-in user and the session's CSRF token, which the browser sends as `X-CSRF-Token` on every unsafe method; `POST /api/v1/auth/logout` revokes the session and clears the cookie. Every unsafe request needs an `Origin` exactly equal to `server.public_url`'s origin; in demo mode without a public URL, the request's own host.

**Changes:** CSP comes from SvelteKit's hash-based `kit.csp` instead of a custom HTML tokenizer. Plex's newer JWT device auth (7-day tokens tied to a registered device key) is a security improvement, not new API access; adopt it when Plex requires it for third-party apps.

**Role checks.** Applying, adopting, updating, re-syncing or deleting a collection requires Plex to currently report the user as the server owner (`server_owner_required` otherwise). Playlist actions act only on the user's own playlists with their own token.

### Configuration

YAML file with environment overrides, as in the POC. Required: the public URL and the deployment key. Kept settings: listener address, public URL, trusted proxies, database path (`/config/mithrandir.db` in Docker), migrate on start. New: sync interval, metrics and OTLP settings, demo mode, and a test-only setting that allows fake Plex endpoints on loopback, honored only when `MITHRANDIR_TEST_MODE=1` is also set. Model providers move from config into the admin UI, with an optional bootstrap provider from config so a fresh install can start categorizing without opening settings.

| YAML key | Environment variable | Default |
| --- | --- | --- |
| `server.address` | `MITHRANDIR_SERVER_ADDRESS`, else `:$PORT` when `PORT` is set (for hosting platforms) | `:8080` |
| `server.public_url` | `MITHRANDIR_SERVER_PUBLIC_URL` | none; required unless demo mode |
| `server.trusted_proxies` | `MITHRANDIR_SERVER_TRUSTED_PROXIES` (comma-separated) | empty |
| `database.path` | `MITHRANDIR_DATABASE_PATH` | `data/mithrandir.db` |
| `database.migrate_on_start` | `MITHRANDIR_DATABASE_MIGRATE_ON_START` | `true` |
| `models.builtin_dir` | `MITHRANDIR_MODELS_BUILTIN_DIR` | `models/granite-embedding-small-english-r2`, where `make model` puts the builtin embedding model; `/usr/share/mithrandir/models/granite-embedding-small-english-r2` in Docker |
| `sync.interval` | `MITHRANDIR_SYNC_INTERVAL` | `6h`, a Go duration; `0` turns the schedule off, anything else under `15m` fails startup; demo mode never runs it |
| `deployment_key` | `MITHRANDIR_DEPLOYMENT_KEY` | none; required unless demo mode |
| `metrics.enabled` | `MITHRANDIR_METRICS_ENABLED` | `false` |
| `metrics.token` | `MITHRANDIR_METRICS_TOKEN` | none; without one, `/metrics` answers only loopback and the trusted proxies |
| `demo` | `MITHRANDIR_DEMO` | `false` |
| `testing.allow_loopback_plex` | `MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX` | `false`; honored only with `MITHRANDIR_TEST_MODE=1` |

**Metrics.** With `metrics.enabled`, `GET /metrics` serves Prometheus text from the app's own registry; off, it answers 404. With `metrics.token` set it needs `Authorization: Bearer <token>` (401 otherwise); without one it answers only a client on loopback or a trusted proxy, after the forwarded-for walk, and 404 to anyone else. It is outside sign-in, CSRF and the tenancy scope, and not in the OpenAPI document. Demo mode serves it when enabled. Labels are low-cardinality only, never a user, title, raw path, prompt or token ([ADR 0018](adr/0018-metrics-labels.md)). The series:

| Metric | Labels |
| --- | --- |
| `mithrandir_http_requests_total`, `mithrandir_http_request_duration_seconds` | `route` (the chi route pattern, or `unmatched`), `method`, `code`; duration by `route` only |
| `mithrandir_jobs_total`, `mithrandir_job_duration_seconds` | `type`, `outcome` (`succeeded`, `retried`, `failed`, `interrupted`); duration by `type` only |
| `mithrandir_jobs_queued` | `type` |
| `mithrandir_sync_items` | `change` (`added`, `updated`, `removed`), added up over every sync that read all its sections |
| `mithrandir_ai_requests_total` | `role`, `provider_kind` (the provider type), `outcome` (`ok`, `error`) |
| `mithrandir_ai_tokens_total` | `role`, `provider_kind`, `direction` (`input`, `output`) |
| `mithrandir_index_items` | `state`: `ready` (in published indexes), `building` and `pending` (embedded and still to embed by indexes being built) |
| `mithrandir_build_info` | `version` |

The Go and process collectors are included.

Demo mode (`--demo` or `demo: true`) starts in-process fakeplex and fakellm on loopback, needs no config file, accepts loopback Plex endpoints, and uses a temporary database unless `database.path` is set to something other than the default. Plex sign-in in demo mode opens a fake Plex page that the app serves at `/demo/plex/auth`, where the person approves the PIN as the demo owner or as a demo friend the owner's server is shared with. On an instance with no users yet, a plain sign-in as the demo owner makes them the first admin, as the setup link would, so a hosted demo whose logs nobody can read is still usable; the setup link works too. The bundled model keeps the first two groups the first categorization run judges in the demo library (the Buster Keaton and Charlie Chaplin films) and drops every other group, so the demo stages proposals to review and apply. The demo library is embedded after its first sync, so chat starts with the semantic index ready. Asked in chat for silent comedies, the bundled model filters the library for comedies up to 1929 and drafts a Silent Comedies collection to stage; other chat messages get its fallback answer. Its script is unordered: each request takes the first unused step it matches, so background jobs and chats can ask in any order. Each environment variable is `MITHRANDIR_` plus the YAML path in upper case with dots as underscores; an empty variable leaves the setting alone. Startup fails, naming every bad field, on an unknown YAML key, a value that does not parse, a public URL that is not an HTTPS origin (plain HTTP only on loopback), a trusted proxy that is not an IP or CIDR, a sync interval that is not `0` and under 15 minutes, or a deployment key that is not base64 of 32 bytes. The deployment key is redacted wherever it is printed, logged or encoded, and never appears in error text.

## Jobs, API and frontend

### Background jobs and streaming

No slow work runs on the request path. In the POC, generation and chat held an HTTP request open for up to 10 minutes.

| Job type | Started by |
| --- | --- |
| `plex.sync` | Connect, the manual Sync button, and the schedule (`sync.interval`; see Scheduled sync) |
| `index.library` | A successful sync |
| `proposals.categorize` | Each successful sync of a server the user owns, while a categorize model is picked and no auto proposals of the library wait for review (the first ready index once the semantic index exists), or the Run button |
| `chat.turn` | A chat message |
| `output.apply` | Apply on an approved proposal |
| `output.update`, `output.resync`, `output.delete` | Actions on a managed collection or playlist |
| `output.reconcile` | A proposal left `apply_uncertain` |

A `plex.sync` job reads every movie section of one connection, page by page with GUIDs, cast and crew, studio, labels, summary and runtime (Plex's `duration`) in the page, then records the section's existing collections. It also reads the user's own regular video playlists with the connection's token, so each user's sync sees only their own, and keeps each playlist under every synced library that holds one of its entries, with only that library's entries; a playlist emptied in Plex stays under the libraries that held it, smart playlists are left out, and a playlist the sync no longer sees is removed from the mirror. Items it no longer sees are soft-deleted only after every page has been read, so a failed sync leaves the catalog as it was. A section whose listing ends before the total Plex reported fails the sync instead of being finished, so a broken read never soft-deletes movies that are still there. `POST /api/v1/connections/{id}/sync` queues one; while a sync of that connection is queued or running it returns that job with `started: false` instead of queueing another.

An `index.library` job indexes one library; each successful sync queues one per synced library while an embed model is picked, and none otherwise. It embeds one short probe text to learn the model's vector size, which with the provider type and model name makes the fingerprint, then embeds, in batches, only the live items whose document hash or fingerprint changed, saving each batch as it returns so a retried or later run continues where a failed one stopped. Progress is items embedded out of items to embed. Once every item is embedded it publishes the index `ready` in one transaction, which drops the previous ready index, embeddings for other fingerprints and those of soft-deleted items; a failed run leaves the previous ready index in place. Mithrandir never pulls a model. A library's first ready index queues the auto-categorization that waits for it. `GET /api/v1/libraries/{id}/index` reports the library's index: `building` while an index job is queued or running (with the job), `failed` when the last one failed (with its error; a ready index it leaves stays in use), `ready` once an index is published, and `none` otherwise, with items embedded out of the total, the picked embed model and, when none is picked, a readable reason.

A `proposals.categorize` job judges one library (details in `docs/specs/agent-context.md`). It saves each judged group to `categorize_results` as the answer arrives, keyed by job run and group key; a recovered job skips the groups it saved, and a new run of the library first takes over the rows a failed run left, so it continues where that one stopped. Progress is groups judged out of the run's batch. A call that still fails after the provider's retries fails the attempt, and the job runner's retries and final failure apply; nothing is staged until the last group is judged. `GET /api/v1/libraries/{id}/categorize` says whether the user can run one (server owner, categorize model picked; otherwise a readable reason), the queued or running job, how many groups are judged and kept, how many earlier runs judged and how many are left for the next runs; `POST` queues one (409 with the reason when the user cannot) and, like sync, returns the active job with `started: false` instead of queueing another.

Jobs run on goqite (visibility timeouts, retries, priorities) and write progress to `job_runs`. One `GET /api/v1/events` Server-Sent Events stream per session pushes job progress and chat tokens, replacing 2-second polling. SSE works through reverse proxies and needs no library. Each stream opens with a `ready` event once it is subscribed, then sends a `job` event (id, type, status, attempts, progress, last error) whenever one of the user's own jobs starts, reports progress, is retried or finishes; instance jobs reach no stream. A chat turn sends `chat` events, each with the conversation ID and the ID of the user message it answers, and a `kind`: `token` (the next piece of the reply; a model without streaming sends the reply as one chunk), `tool_started` and `tool_finished` (the tool's name and a short summary of its arguments or of what it found, never the raw result), `draft` (a saved draft's ID), `title` (the conversation's automatic title), and last `finished` or `failed` (with the error). The stream keeps no history: a client that falls behind is disconnected, and after reconnecting it reloads job state and conversations from the API. Idle streams send a comment every 25 seconds so proxies keep them open.

### API contract

Schema-first and generated. Handlers are Huma operations on chi route groups; Huma emits the OpenAPI 3.1 spec and validates input. The browser client is generated with `openapi-typescript` and `openapi-fetch` at build time. The spec is snapshotted in the repo and CI fails on stale generated files or an unreviewed spec diff.

The POC's 33 routes carry over by area (session and Plex sign-in, Plex servers and connections, libraries and items, chats, proposal runs and proposals, admin invitations and users, health). Added up front, because their absence caused the POC's N+1 queries and "page through every run" detail page:

- Home summary: `GET /api/v1/home` returns, for the signed-in user, each live library's status (enabled, item count, last sync and sync state, semantic index state and progress, the latest finished auto-categorization, its queued or running sync, index and categorize jobs, staged proposals) and the total of staged proposals for the Review badge. It reads the store with a fixed number of queries however many libraries there are, and does not check with Plex: collection proposals count only on a server Plex last reported the user owns, and opening the review list checks again.
- Single proposal run and single proposal, and a filtered proposal list. Review routes: `GET /api/v1/libraries/{id}/proposals` (filter by state, target or run; paged; each row carries its run's `source` and its first four items as `posters` for the review queue), `GET /api/v1/proposals` (the same list across every live library, newest first, each row with its `libraryTitle`; the same filters and paging plus `library` to narrow to one; without `library` it does not check with Plex, so collection proposals are listed only on a server Plex last reported the user owns, as the home summary counts them, and its staged rows add up to the home summary's total; naming a library checks with Plex as the library's own list does, and a library the user cannot reach is 404), `GET /api/v1/proposal-runs/{id}`, `GET /api/v1/proposals/{id}` with its items, `PATCH /api/v1/proposals/{id}` (new title, new description (`explanation`, may be empty) and/or the full ordered item list; 409 once apply has started, 422 for an item outside the library) and `POST /api/v1/proposals/{id}/state` to approve, reject or re-stage (409 when the lifecycle refuses the move or another request moved it first). A collection proposal is visible only while Plex reports the user as the server owner; for anyone else it is 404 and left out of lists.
- Apply: `POST /api/v1/proposals/{id}/apply` queues `output.apply` for an approved collection or playlist proposal and answers 202 with the job (`started: false` when one is already queued or running); 409 unless the proposal is approved. For a collection the job checks with a fresh entitlement that Plex still reports the user as the server owner (the job fails with `server_owner_required` otherwise, before any write); a playlist is created with the user's own server token, so it lands in their own Plex account whatever their role. The job claims the proposal, creates the collection or playlist once, and records the result. Any failed or unanswered create leaves the proposal `apply_uncertain`; so does a retry that finds a claim with no recorded result. `output.reconcile` settles it by looking, without writing, for an output with the proposal's title and exactly its items: a collection in the library, or a regular playlist among the user's own (another account's playlists are never searched). Once applied, `GET /api/v1/proposals/{id}` adds `plexUrl`, the output's page in Plex Web (`app.plex.tv`, from the server's machine identifier and the recorded rating key; `/details?key=/library/metadata/{key}` for a collection, `/playlist?key=/playlists/{key}` for a playlist).
- Add to Plex in one step: `POST /api/v1/proposals/{id}/add-to-plex` approves a staged collection or playlist proposal and then queues its apply, answering 202 like apply plus `approved` (whether this request approved it). An approved proposal skips the approve step; one already being applied returns its job with `started: false`. A refusal names the step in an `errors` entry with location `step` and value `approve` (a rejected proposal, or another request moved it first) or `apply` (a proposal already applied, 409). If the apply step refuses after the approve step ran, the proposal stays approved.
- Why a proposal was suggested: `GET /api/v1/proposals/{id}` includes `why`, built from what the proposal already holds: its type, its run's source (`auto` or `chat`), its explanation, its item count, how many of its items are already in a Plex collection as of the last sync, and those collections with how many of its items each holds, most first. The collection the proposal's own apply created is left out.
- The SSE events stream and job status.
- Managed outputs: `GET /api/v1/libraries/{id}/outputs` lists the collections and playlists Mithrandir manages for the user in a library, newest first, each with its kind, title, item count, first four posters, `lastSyncedAt` (when Mithrandir last wrote it) and `plexUrl`; `GET /api/v1/outputs/{id}` adds its recorded items, the proposal it was last written from, and `drift`. Both check fresh access to the library's server; a collection exists only for a user Plex currently reports as the server owner (404 otherwise, as for a foreign output or a gone library), so the owner sees collections and their own playlists and a shared user sees their playlists. The recorded items are the live films Mithrandir last wrote to it: the proposal's items at apply, then each successful update's. `drift` compares them with the library's mirror of Plex, as a plain function (`outputs.ComputeDrift`): `unknown` until a sync finishes after Mithrandir's last write (and always for playlists until drift reads the playlist mirror), `missing` when that sync did not see the output, otherwise `in_sync` or `drifted` with `inPlexOnly` (items Plex holds that were not recorded) and `notInPlex` (recorded items Plex lacks); `checkedAt` is the library's last sync. Reading never calls Plex beyond the entitlement check. `PUT /api/v1/outputs/{id}/items` with `itemIds` (the full new list, in order, live films of the output's library, repeats dropped; 422 otherwise) saves the edit and queues `output.update` in one transaction, answering 202 with the job, or 409 without saving anything while an update of that output is queued or running (so a running job's edit never changes under it); access is checked as for reading (404). The job checks fresh access again: a collection needs Plex to report the user as the server owner (the job fails with `server_owner_required` otherwise, before any write), and a playlist is changed with the user's own token. It reads the output in Plex, then removes recorded films the edit dropped and adds films the edit added, skipping a film Plex already holds or already lacks (so a retry after a partial write writes nothing twice, and films someone added in Plex stay); removing a film from a playlist removes each of its entries. Only once Plex is changed does it record the edit as the output's items and stamp `lastSyncedAt`; a failed update leaves the recorded items as they were and the job's error says why (an output Plex no longer has fails without retrying). `DELETE /api/v1/outputs/{id}` queues `output.delete` and answers 202 with the job (with `started: false` and the queued job if a delete of it is already queued or running), or 409 while an update of it is queued or running; an update asked for while a delete is queued or running is 409 too. Access is checked as for reading (404). The job checks fresh access again, with the same rule as an update: a collection needs Plex to report the user as the server owner (`server_owner_required` otherwise, before any write), and a playlist is deleted with the user's own token. The Plex client reads the target back first and refuses anything that is not a collection (for a playlist, not a playlist) with the recorded rating key, so a key that now names a movie fails the job and deletes nothing. Once Plex no longer has it, the output is marked deleted: it leaves the list, its detail and every action answer 404, and the proposal it came from stays `applied`. An output Plex had already lost is marked deleted without a write; any other failure leaves it as it was, and the job's error says why. The films in it are never touched. `POST /api/v1/outputs/{id}/resync` queues `output.resync` and answers 202 with the job (with `started: false` and the queued job if a re-sync of it is already queued or running), or 409 while an update or delete of it is queued or running; access is checked as for reading (404). A sync also queues it, once it finishes, for each output of the synced libraries whose recorded films the sync found changed in Plex (`outputs.ComputeDrift` says `drifted`, from the collection mirror or the user's playlist mirror); an output the sync did not find, one with an update or delete in flight, and a collection of a user Plex does not report as the server owner are left alone. The job checks fresh access again, with the same rule as an update (`server_owner_required` before any write for a collection; the user's own token for a playlist). It reads the output in Plex, adds the recorded films Plex lacks and removes the films Plex holds that were not recorded, including ones someone added in Plex; with nothing to change it writes nothing. Recorded films that left the library are not written and are dropped from the record, so they do not come back if Plex sees them again. Only a re-sync that wrote stamps `lastSyncedAt`. If none of the recorded films are still in the library, the job fails and writes nothing; an output Plex no longer has fails without retrying, as for an update. `GET /api/v1/libraries/{id}/outputs/adoptable` lists what the user could adopt in a library, from the library's mirror of Plex only: its Plex collections (only for a user Plex currently reports as the server owner), then the user's own playlists that the last sync saw under this library and no other, each by title with its kind, `ratingKey`, film count and first four posters; anything Mithrandir manages or once managed is left out (a playlist in any library). `POST /api/v1/libraries/{id}/outputs` with `kind` and `ratingKey` adopts one of them and answers 201 with the new output's summary. It checks fresh access to the library's server (404 for a foreign or gone library, as for reading); a collection needs Plex to report the user as the server owner (409 `server_owner_required` otherwise), and a playlist is read with the user's own token. Anything not in that list is 404. It reads the target in Plex once and writes nothing: the films Plex holds in it now, in order and once each, become its recorded items, with no proposal and a null `lastSyncedAt`, so drift compares them with the next sync straight away. If Plex holds anything that is not a live film of the library (a film added since the last sync, or an episode in a playlist) it is 422 and nothing is recorded, since a later re-sync would remove it. From then on an adopted output is updated, re-synced and deleted like any other.
- Admin model providers: list, create, update, delete, test, models per role, usage.
- Browsing a library: `GET /api/v1/libraries/{id}/items` pages a library's live items by title and filters them by title text (`q`), decade (`decade`, such as 1920), genre (`genre`, ignoring case) and Plex collection (`collection=in` or `none`). Each item carries its directors and `inProposal` (in one of the user's proposals waiting for review), and the answer carries `filters`: the decades and genres of the whole library, most common genre first, for the filter chips. `GET /api/v1/libraries/{id}/items/{itemId}` includes the user's proposals the item is in, newest first, without rejected ones.
- Posters: `GET /api/v1/items/{id}/poster?w=` (160, 320 or 480; default 320) serves a live item's poster from its library's server, through Plex's photo transcoder at a 2:3 size, with a fresh entitlement. Each sync stores the item's Plex thumb path. Mithrandir fetches with the server token in a header and passes on only image answers, so no Plex URL or token reaches the browser. Recent posters are kept in a memory cache bounded by size (64 MiB), keyed by connection, width and thumb. An item with no poster gets a placeholder SVG; a Plex failure is 502. A foreign item is 404.
- Stage a chat draft as a proposal: `POST /api/v1/chat-drafts/{id}/stage` creates a `chat` proposal run in the conversation's library with one staged proposal made from the draft, links the draft to it, and answers 201 with the proposal; a draft already staged answers 200 with the same proposal. A collection draft needs Plex to report the user as the server owner (fresh entitlement) and is 404 for anyone else; a playlist draft stages a playlist proposal. An item no longer in the library is 422, and a foreign draft is 404.
- Chat messages: `POST /api/v1/conversations/{id}/messages` saves the user's message and queues a `chat.turn` job (202 with both). One AI request per user: while any chat turn of the user is queued or running it answers 409 and saves nothing; it also answers 409 when no chat model is picked, and 422 for an empty message or one over the chat model's budget.
- Chat conversations: `POST` and `GET /api/v1/libraries/{id}/conversations` (start one, optionally titled; list a page, most recently updated first), `GET /api/v1/conversations` (a page of the user's conversations in every library, most recently updated first, each with its library's title; conversations on servers Plex no longer lists for the user are left out, and a stale entitlement that cannot be checked answers 502), `GET /api/v1/conversations/{id}` with its messages (role, text, native tool calls and results, token usage) and drafts (each with the titles and years of its items still in the library, in draft order), and `DELETE /api/v1/conversations/{id}`, which removes its messages and drafts but not proposals staged from them. Each needs a fresh entitlement for the library; anything else is 404.

Access tiers stay as in the POC: public, signed in, signed in with a fresh entitlement for the library, owner only for collection writes, and admin.

An entitlement is fresh for 15 minutes after plex.tv last listed the server for the user. A request on an older one checks again, refreshing the user's role and server token, and fails closed: 502 if plex.tv cannot answer, 404 if it no longer lists the server. A `401` from plex.tv on the account token, on any call, deletes the stored credential, revokes all of that user's sessions and answers 401 with the session cookie cleared.

### Frontend

SvelteKit 2 with Svelte 5 runes, Tailwind v4 and source-owned shadcn-svelte, built as a static SPA embedded in the binary. The POC's frontend problems were usage, not framework, so the rebuild sets rules instead:

- Small components with narrow props (the POC had 14 to 21-prop components) and shared stores for API state.
- No `$effect` as `onMount`; live state comes from the SSE stream, not intervals.
- ESLint and Prettier (or Biome) in `web/`, with real unit tests.
- Unit and component tests use Vitest with Testing Library in jsdom (`pnpm run test`, part of `make web-check`); they stub `fetch` at the edge and never reach a network.
- Sign-in routes: `/signin?returnTo=…` (kind `login`), `/setup#<capability>` (kind `setup`) and `/invite#<capability>` (kind `member`); the capability stays in the fragment so it never reaches server logs. Pages under the app frame send signed-out people to `/signin` with a `returnTo` back to where they were.
- Review (`/review`, `/review/{id}`) is two panes: the queue on the left lists the proposals of every library (`GET /api/v1/proposals`; tabs Waiting for staged and approved, In Plex for applying and applied, Rejected; each row a poster stack, title, source and film count) and the open proposal on the right; on a phone only one shows, with a back link from the proposal. With two or more libraries a filter above the tabs offers All libraries (the default) and each library, the tab counts follow it, and while it shows all of them each row names its library; a `?library=` link opens it on that library (All for one the user does not have), and opening a proposal keeps it. The proposal shows its target, kind, source and age, the title and description edited in place (Enter or leaving the field saves, Escape reverts), a "Why Mithrandir suggested this" box built from `why`, the films as posters with a remove button each and an "Add a film" tile that searches the library, and a sticky bar: Reject, Approve for later (or Move back to Waiting) and Add to Plex, with "Nothing changes in Plex until you add it" visible. Add to Plex confirms once (for a playlist, saying it goes in the person's own Plex account), calls `add-to-plex`, then follows the `output.apply` job over SSE until it ends, reloads the proposal, and shows the result from its state: applied (with an Open in Plex link), `apply_uncertain`, or failed with nothing written (Add to Plex is offered again). After a reconnect it reloads the proposal, since the stream holds no history. Every change updates the queue row beside it.
- First-time setup (`/welcome`): the home page `/` sends a signed-in user there while they have no connected Plex server or, for an admin, while any model role has no model; otherwise `/` is Home. It is a checklist of steps, each open until done: connect a Plex server; for admins, pick the libraries to organise (an on/off switch per library, as in Settings › Libraries) and add a model provider and pick a model per role; then First look, which follows each enabled library's sync, search index and, for admins, first auto-categorize run (live over SSE, with a retry when a sync fails and an Auto-categorize now button when no run has finished). Once the movies are in, it points onward to Home, review and (admins) invitations. A step's state comes from the existing APIs; nothing about setup is stored.
- The library overview shows the semantic index's state and follows a running `index.library` job over SSE, reloading after a reconnect. With no embed model picked it says so, and links an admin to the model settings.
- Chat workspace (`/chat` starts a new chat in the library named by `?library=`, else the one this browser used last; `/chat/{id}` opens a conversation; linked from the library page): a list of the user's conversations from every library, grouped Today and Earlier with each one's library name under its title in small muted text (left off when the user has one library turned on and every chat is in it, and when the library is gone or no longer accessible; it truncates rather than wrapping), New chat on top, delete after confirming, beside the open one. The open chat's header shows its title and library ("Movies · 21 films"). A chat belongs to one library: the composer has a library picker, opening on the open chat's library or, for a new chat, the default above; picking another library there starts a new chat in it and becomes the library used last. An open chat keeps its own library. A new conversation is created when its first message is sent, and the address moves to `/chat/{id}`. Sending follows the turn's `chat` events: the reply streams in, each tool call shows as one compact line with its summary, a failed turn shows its error, and a 409 shows the server's reason and keeps the unsent text. Tool results are not shown. While the library has no usable semantic index the page says search by meaning is unavailable and links to the library page for its state. After a reconnect it drops what it streamed and reloads the conversation.
- Item posters come only from the poster route; while one loads, or if it fails, a tile with the title's initials stands in.
- Home (`/`) is about every library. A greeting and an ask box that reads "Ask about [library]": the library is a dropdown inside the box offering the enabled libraries (all of them when none is on), opening on the one this browser used last (local storage, shared with the chat composer; opening a library page also counts as using it) and remembering a new pick; with one library it is the library's name, without a dropdown. The chat composer uses the same picker. Suggestion chips fill the box; asking starts a new conversation in the picked library, sends the question and opens `/chat/{id}`. "Waiting for you" shows the six newest staged proposals across all libraries (`GET /api/v1/proposals?state=staged&limit=6`, two columns on a desktop and one on a phone; poster stack, library, kind and film count ("Collection · Director · 6 films"), title, explanation, Approve, Look closer to `/review/{id}`), a line with how many wait and where ("12 proposals waiting across 2 libraries", or "in Movies" when one library holds them all) and a link to Review; auto-categorize is started from a library's card. "Your libraries" has a card per library from the home summary: a badge (All good, Working, Problem, Not synced yet), synced time, films ready for chat, last auto-categorize, each queued or running job with its progress over SSE, and Auto-categorize (admins), Sync now, Ask about it and Browse; a library that is off is a dashed card with Turn on for admins. Home has no row of posters; films are browsed from a library.
- App frame: a top bar with the logo, Home (`/`), Chat (`/chat`), Review (`/review`, `/review/{id}`, with the count of staged proposals), Library (`/libraries`), Settings (`/settings/...`, a tab like the others) and the account menu (a System, Light or Dark theme switch, remembered per browser; Settings; Sign out). The top bar has no library picker: each page that needs a library offers its own (the ask box, the chat composer, the Review filter). On a phone Home, Chat, Review and Library move to a bottom tab bar of four tabs, the top bar keeps the logo and the account menu, and Settings is reached from the account menu. There is no footer; the server version is in Settings › About.
- Settings (`/settings/*`, a left menu): Plex servers (`/settings/servers`, everyone), Libraries (`/settings/libraries`), AI models (`/settings/models`: one full-width row per job, Chat, Auto-categorize and Search index, with its provider, model and whether it works, then the providers; Chat and Auto-categorize run the provider test only when the admin presses Check, the search index shows how many films are indexed), People (`/settings/people`: invitations and users, with no Disable or Remove on your own row), Debug (`/settings/debug`, prompt debug of one turn at `/settings/debug/turns/{id}`) and About (`/settings/about`, everyone). A member opening an admin page is sent to Plex servers.
- Routes from before M5 redirect: `/libraries/{id}/chat` to `/chat?library={id}`, `/proposals…` to `/review…` (keeping the query), `/servers` to `/settings/servers`, `/admin/users` to `/settings/people`, `/admin/models` to `/settings/models`, `/admin/chat-turns/{id}` to `/settings/debug/turns/{id}`, any other `/admin…` to `/settings`.
- Libraries (`/libraries`, the Library tab): a row per library (the enabled ones, all of them when none is on) with its title, film count, server and last sync, each linking to its page; with exactly one it opens that library straight away.
- Library (`/libraries/{id}`): its header names the library, with film count and server; a title search, filter chips (All films, Collections, the decades and genres present, Not in a collection), a poster grid with title, year and directors and an "In a proposal" badge, and one status line (last sync, films ready for chat, a settings link). A film (`/libraries/{id}/items/{itemId}`) shows a large poster beside its title, year, directors, genres, cast, Plex collections and the proposals it is in, each linking to review.
- Title search (the library page's title search and "Add a film"): a title matches when its search key contains the query's, a search key being the text Unicode case folded, with accents stripped, anything but letters and digits turned to a space, and spaces collapsed. So "AMÉLIE" and "amelie" find "Amélie", and "berserk the golden" finds "Berserk: The Golden Age Arc I". Titles that start with the query come first, then by title. Each item's key is stored at sync time. "Add a film" searches as you type (after a 200 ms pause, ignoring stale replies) as an ARIA combobox: Up and Down move, Enter adds the highlighted film, each result shows a small poster, title and year, and films already in the group show as Added and cannot be picked.
- Main screens: setup and sign-in, Home, library overview and items, chat workspace with draft cards and Stage, review queue, proposal detail, managed collections or playlists (`/libraries/{id}/outputs`, linked from the library page header, and `/libraries/{id}/outputs/{outputId}` with the films as posters, Open in Plex and how Plex compares; Edit films gives each poster a remove button and an "Add a film" tile that searches the library, as in Review, and Save to Plex calls the update and follows its job over SSE: success reloads the output, a failure keeps the edit and shows the job's error; Delete, at the foot of the page, asks first in a dialog naming the output and saying its films stay in the library, then follows the delete job and returns to the list when it succeeds, or shows its error), and Settings (servers, models, people and invitations, debug, about).

## Testing, delivery and deployment

### Testing strategy (Decided priority)

The POC was hard to test in CI: its Playwright tests mocked the API inside the browser, so Go, SQLite, Plex and the model never ran together. The rebuild owns a fake for each outside system and runs the real binary against them on every pull request.

- **fakeplex:** one Go package and small binary. Serves the plex.tv PIN, user and resources endpoints, and a PMS with `/identity`, sections, movies, collections and playlists, loaded from JSON fixtures. Records every write and can inject failures (timeout after a write, 401, 503) to test apply recovery. Built from the official API spec and recorded real responses.
- **fakellm:** a chat and embeddings server that speaks the OpenAI-compatible API (`/v1`) and Ollama's native API (`/api/chat`, `/api/embed`). Chat replies follow a per-test script ("call `search_library` with X, then `draft_proposal` with Y"); embeddings are deterministic so search results are stable.
- **Demo mode** runs the full app on the same fakes.
- **Recorded sessions:** when a real chat goes wrong, save its requests and responses as a fakellm script and add it as a regression test.

| Layer | Covers | Runs against | When |
| --- | --- | --- | --- |
| Unit | Candidate engine, budgets, state machines, schema builders | Plain Go | Every PR |
| Store | Every query, migrations from empty, tenancy isolation | Real temporary SQLite, in parallel | Every PR |
| API | Each endpoint through the generated client; auth, CSRF, owner vs shared user | In-process server + fakeplex + fakellm | Every PR |
| Workflow | First sync → index → auto-categorize → review → apply; chat → draft → stage; shared user → playlist; failures during apply | Same wiring, queue drained | Every PR |
| End to end | One browser happy path per feature, no API mocking | Built binary + fakes, Playwright | Every PR |
| Image smoke | Image starts, migrates `/config`, passes `/readyz`, completes one sync | Built image + fakes | Every PR |
| Plex contract | fakeplex still matches real Plex: a read-only suite of shape and invariant checks, plus collection and playlist writes on a disposable server | fakeplex on every PR; real plex.tv and the Plex test server on Railway (docs/specs/real-plex-test-env.md) | Every PR (fakeplex); nightly, on demand and on PRs touching Plex code (real, `plex-real.yml`, not required) |
| Provider contract | Each Genkit plugin against recorded responses; optional live calls when keys are set | Recordings, or live APIs | Every PR (recordings), nightly (live) |
| AI eval | Proposal precision and recall on 3 to 5 fixture libraries; valid tool calls | Real Ollama with pinned models | Nightly or on demand; never blocks a PR |

PR CI should stay under about 10 minutes. The nightly rows report drift in systems Mithrandir does not control; they do not block merges. Models do not run on GitHub-hosted runners (no GPU); the eval job runs on a self-hosted homelab runner. The real-Plex checks run on GitHub-hosted runners against a claimed `plexinc/pms-docker` server on Railway seeded with a fixed library (docs/specs/real-plex-test-env.md).

### Build and delivery

- Go `tool` directive pins sqlc, goose and linters; `pnpm install --frozen-lockfile` everywhere, including Docker.
- `golangci-lint` for Go; ESLint and Prettier (or Biome) for `web/`.
- GoReleaser builds amd64 and arm64 binaries and a multi-arch image. CI builds and smoke-tests the amd64 image on every PR and builds both platforms on every push to main.
- One real `AGENTS.md` with commands and non-negotiables, plus short ADRs for real decisions, instead of the POC's 10,000 lines of agent plans next to blank `AGENTS.md` templates.

### Deployment

**Product (Decided):** one multi-arch Docker image (or the bare binary) run by the Plex admin, with a `/config` volume holding the SQLite file. Single node: no replicas against one SQLite file. The admin backs up `/config` together with the deployment key. Ollama or another model server runs separately.

The image (linux/amd64 and linux/arm64) is distroless, runs as the non-root user 65532, listens on 8080 and keeps its database at `/config/mithrandir.db` (`MITHRANDIR_DATABASE_PATH`). A bind-mounted `/config` must be writable by that user. `MITHRANDIR_DEMO=true` starts it against the built-in fakes.

**Development platform (Decided):** GitHub for code, pull requests, CI and releases; Claude remote environments for implementation work; Railway in the delivery setup. How these fit together is planned after this document is approved.

## Lessons, open items and sources

### Lessons from the POC

| POC problem | How the rebuild avoids it |
| --- | --- |
| Two proposal pipelines that disagreed on types and validation | One candidate engine and staging path behind both features |
| Staging decided by parsing English ("Do not ever create a collection" passed) | The model drafts; the user presses Stage |
| Create-only writes; `apply_uncertain` left to the user | Full lifecycle for outputs and an automatic reconcile job |
| AI requests held open for up to 10 minutes | Jobs plus SSE |
| Tools and output described in prose | Native tool calling and generated JSON schemas |
| Tenancy predicate pasted about 65 times | One central scope |
| Schema epoch wipes | Versioned migrations |
| Hand-mirrored API types, N+1 lists, missing detail endpoints | Generated OpenAPI client and the endpoints listed above |
| Custom HTML tokenizer for CSP | SvelteKit hash-based CSP |
| No scheduled sync | Scheduled `plex.sync` |
| Docs drifted from code; agent plans outweighed product docs | This document as the source, one `AGENTS.md`, short ADRs |
| Unpinned tools, no image build in CI | Pinned tools, GoReleaser, image on every PR |
| No test touched real Plex or a real model; no quality measure | Fakes on every PR, nightly contract tests and AI eval |

### Open items

None of these block approval; each is a task or a check early in the build.

- **Railway's role.** Which part of the delivery setup runs on Railway (for example hosted demo-mode previews per pull request) is decided with the software factory plan. The product itself stays self-hosted.
- **Verify Plex permissions** for collections and playlists, and the collection update/delete and playlist calls, against the official PMS docs and a test shared account.
- **Confirm the Genkit plugins** handle tools, structured output and embeddings for the recommended models.
- **Pick the default models** with the eval set: embeddings on Ollama (`qwen3-embedding:0.6b` vs `embeddinggemma`, `make eval-embeddings`; the rule and result are in ADR 0012, and `embeddinggemma` stays the model suggested on Ollama until the run is recorded; the builtin model is the default either way) and a generation model per hardware tier.
- **Shared catalog per server.** Two users on the same Plex server each store and embed a full copy of the library, as in the POC. That keeps tenancy simple and is fine at homelab scale; sharing one catalog per server is a later optimization.
- **PMS change notifications** as a supplement to scheduled sync, if the official docs support it.

### Sources

- [Mithrandir POC — Technical Spec](https://claude.ai/artifact/813r7BgKe2Ub5u8cwAuahR), written from SilmarilSoftware/mithrandir at commit `512f243`.
- [Mithrandir rebuild — Technology Analysis](https://claude.ai/artifact/AEwV9SUde51phcqRWp9Vio), including its option comparisons and source list (pages opened 22 Nov 2026).
- [Plex Media Server API docs](https://developer.plex.tv/) and [Plex Pro Week '25: API Unlocked](https://www.plex.tv/blog/plex-pro-week-25-api-unlocked).
- [Genkit Go model providers](https://genkit.dev/docs/go/integrations/model-providers/).
- [goqite](https://pkg.go.dev/maragu.dev/goqite), [Ollama structured outputs](https://docs.ollama.com/capabilities/structured-outputs), [sqlite-vec releases](https://github.com/asg017/sqlite-vec/releases).
- Plex permission findings: [forum 2024](https://forums.plex.tv/t/collections-or-playlists-for-shared-plex-users/888478), [forum 2025](https://forums.plex.tv/t/playlists-sharing-with-other-users-questions/919988).

