# The software factory

How a change moves from an idea to merged code. The full plan with its
reasoning is the Mithrandir Software Factory Plan
(https://claude.ai/artifact/USh6PQv96q2YtLTicT7Cvk). This file is the working
copy agents follow.

## The loop

| Stage | Starts when | Who | Produces |
| --- | --- | --- | --- |
| 0. Ideas and backlog | Anyone has an idea, or work is left for later | Whoever has it; Claude files it | An issue labelled `idea` or `backlog`, with no milestone (see Ideas and backlog) |
| 1. Spec | Mike has an idea | Mike and a Claude session | An agreed plan (an issue or a doc), with any change to `docs/architecture.md`, `docs/testing.md` or `docs/ui.md` in a pull request |
| 2. Tickets | The spec pull request merges | Claude, with the `draft-issues` skill | Issues labelled `draft`, in a milestone, with `Blocked by #N` |
| 3. Queue | Mike reads the drafts | Mike | The `ready` label, plus `p1` or `p2` |
| 4. Watch | An issue is labelled `ready`; an hourly sweep picks up slots freed by merges (the scheduled task takes one GitHub trigger) | A Claude task, with the `pick-next-issue` skill | One claimed issue: `ready` swapped for `in-progress` |
| 5. Implement | An issue is claimed | The same session, with the `implement-issue` skill | A pull request with `Closes #N` |
| 6. Review | Every push to a pull request, or a `@claude review` comment | The `ai-review` workflow, a separate agent with a fresh context | Inline comments and a pass or fail check |
| 7. Fix | A check fails or the reviewer comments | The implementing session | New commits until everything is green |
| 8. Merge | All required checks are green | GitHub auto-merge, or Mike for protected paths | A squash merge |

## Labels

State labels drive the loop. An issue carries at most one of them.

| Label | Meaning |
| --- | --- |
| `idea` | A product idea not yet decided on. A sentence is enough. Never in a milestone, never claimed |
| `backlog` | Work we intend to do, not planned for any milestone yet. Never in a milestone, never claimed |
| `draft` | Planned for a milestone, written by an agent, not yet accepted by Mike |
| `ready` | Queued for an agent |
| `in-progress` | Claimed; a pull request is coming or open |
| `needs-human` | An agent stopped and needs Mike |

Other labels: `type/feature`, `type/bug`, `type/chore`; `area/<package>`;
`size/s`, `size/m`; `p1`, `p2`.

Queue order: earliest milestone, then `p1` before `p2`, then oldest. Issues
whose blockers are still open are skipped.

## Ideas and backlog

Two buckets hold everything not planned for a milestone. Both are GitHub
issues with no milestone, and agents never claim them. Nothing deferred lives
only in PR comments, chat or session notes.

| Label | Holds | Example |
| --- | --- | --- |
| `idea` | A "what if we..." that Mike has not decided to build. Rough is fine | Estimate the cost before a full categorization run |
| `backlog` | Work we intend to do, scoped well enough to plan | Show real posters through an image proxy |

**Intake.** File it in the same session that finds it:

- an idea from Mike in chat becomes an `idea`, unless he says it should be
  done, then `backlog`;
- something a pull request leaves out ("not in this PR", "follow-up", "later")
  becomes `backlog`, and the PR body links it;
- a non-blocking `ai-review` note that the pull request does not fix becomes
  `backlog`;
- a gap found while working on something else becomes `backlog`.

An `idea` can be one or two sentences plus where it came from. A `backlog`
issue says the goal, why it matters, where it came from (a link), and anything
already known. Both get one `type/*` and one `area/*` label, and no milestone or
size. Search both buckets first and add to an existing issue instead of filing
a duplicate.

**Not here.** A bug that blocks a milestone's sign-off goes into that milestone
as `draft`. Work Mike asks for now goes through the normal loop.

**Triage.** When a milestone closes, and before the next one is planned,
Claude lists every `idea` and `backlog` issue with a one-line recommendation
and Mike decides:

- an `idea` can become `backlog`, stay an idea, or be closed;
- a `backlog` issue can join the next milestone, stay, or be closed.

An issue that joins a milestone is rewritten to the full issue template by
`draft-issues`, swaps its label for `draft`, and gets the milestone. A closed
one gets a one-line reason.

## Limits

- At most four agent pull requests open at once.
- One session per issue, one issue per pull request.
- Three review rounds without a pass, or three failed attempts at the same CI
  job, and the agent stops, adds `needs-human` and explains.
- Protected paths (see `AGENTS.md`) always need Mike's review.
- Agents never push to `main`, approve, or merge by hand.

## Auto-merge

Mike decided on 2026-11-23 that agent pull requests merge themselves once
the required checks pass. After opening a pull request, the agent turns on
GitHub auto-merge (squash) when both of these hold:

- The diff touches no protected path. Those keep `needs-human` and Mike
  merges them.
- The `main` ruleset requires all nine checks: `lint`, `generated`,
  `go-test`, `migrations`, `image`, `e2e`, `provider-contract`, `security`
  and `ai-review`. If any is missing, auto-merge could merge a failing pull
  request, so the agent leaves it off and says so on the pull request.

## The AI review check

- It runs on every push to a pull request that is not a draft. Commenting
  `@claude review` runs it again on demand. A comment run posts findings but
  does not update the check; push or re-run the check for that.
- It passes only when the reviewer has no blocking finding.
- A pull request that changes `.github/workflows/ai-review.yml` gets no AI
  review. The check passes with a warning and Mike reviews it himself.
- If the check fails with "newer on main", merge `main` into the branch. The
  reviewer only runs from the workflow version that is on `main`.

## CI speed

- The `ci.yml` jobs run on Mike's homelab runners when the repository
  variable `CI_RUNNER` is `homelab`, and on GitHub's runners otherwise. If homelab jobs sit queued, the server is down: set `CI_RUNNER` to
  `github`, then cancel and re-run the stuck runs. `ci.yml` jobs must never get
  a secret, because the homelab runners run pull request code. Homelab jobs
  keep their own Go caches (keys start with `homelab-`) and skip the pnpm
  Actions cache, because cached paths are relative to the workspace, which
  differs between the two kinds of runner. Web jobs set up Node and pnpm with
  `.github/actions/setup-web`.
- Go jobs use `.github/actions/setup-go`: one module cache shared by every
  job and one build cache per job, both keyed on the Go version and `go.sum`.
  Main saves them; pull requests only read them. The `image` job exports
  Docker layers from main only, and its Go build layer holds just the binary.
- The `image` job runs on main pushes only: it builds amd64, runs the smoke
  test and the Grype scan, then builds both release platforms, reusing Docker
  layers from the Actions cache. On a pull request it is skipped, which the
  required check counts as passing, so a Dockerfile, image or new
  vulnerability break shows up on main's `ci` run after merge. Revert and fix.
- The `release-dry-run` job runs `goreleaser release --snapshot` and then
  `make release-smoke`, on main pushes only. It is not a required check, so a
  break shows up on main's `ci` run before the next tag.
- Runs on main are never cancelled by a newer merge.
- The `security` job runs `govulncheck` for Go and `make web-audit`
  (`pnpm audit --prod --audit-level high`) for `web/`. To accept an advisory
  that cannot apply to what ships, add its GHSA to `auditConfig.ignoreGhsas`
  in `web/pnpm-workspace.yaml` with a comment giving the reason and what
  removes it. Dependabot opens weekly update pull requests for Go modules,
  Actions, the Docker base image and `web/`.
- A pull request runs only the jobs its files need. The `changes` job feeds
  the diff to `scripts/ci-changes.sh`, and each job runs or is skipped on
  its answer:

  | Changed | Jobs that run |
  | --- | --- |
  | Go code, `internal/`, `cmd/`, `testdata/`, `api/` | `lint` (Go half), `generated`, `go-test`, `security`, `provider-contract`, `e2e` |
  | `web/` | `lint` (web half), `generated`, `security` (web half), `e2e` |
  | `internal/store/migrations/` | the Go jobs and `migrations` |
  | `ci.yml`, `.github/actions/`, `Makefile`, `go.mod`, `go.sum`, or any file the script does not know | everything but `image` and `release-dry-run` |
  | `docs/`, Markdown, `.claude/`, other workflows, `.railway/`, `deploy/`, `Dockerfile`, the image and release scripts and config | nothing but `ai-review` |

  GitHub counts a job skipped this way as a passing required check. If the
  `changes` job fails, every job but `image` and `release-dry-run` runs.
  Pushes to `main` always run everything. When a new kind of file appears, add it to the script.

## Branches and pull requests

- `main` is always releasable. Squash merge only.
- Branches: `mikecutalo/<issue>-<slug>` for agents, `mike/<slug>` for Mike.
  Older agent branches start with `claude/`; the open pull request limit
  counts both prefixes.
- Titles use Conventional Commits, for example `feat(chat): stage drafts from the card`.

## Environments

- Claude sessions run in the `mithrandir` environment, prepared by
  `scripts/setup-env.sh`. It holds no secrets.
- Railway runs the app in demo mode: one environment per open pull request and
  one that tracks `main`. It is for looking, not for pass or fail.
- The real-Plex workflow runs on GitHub-hosted runners against the Plex test
  server; the AI eval job runs on the homelab runner. Neither blocks a merge.

### Plex contract suite

`internal/plex/contract_test.go` is one read-only suite for the plex.tv and
Plex Media Server clients. It checks shapes and invariants (fields present,
paging consistent, the server's identity matching its plex.tv resource), not
library contents. Without a token it runs against fakeplex, as part of
`make test` on every pull request. With a token it runs against real plex.tv
and the server the token owns. It only reads, and it redacts every token it reports.
`TestContractPlexWrites` checks collection and playlist create, add, remove
and delete. It runs against fakeplex, even with a token set, unless
`MITHRANDIR_CONTRACT_PLEX_WRITES=disposable` is set as well. **That switch is
only for the disposable test server** (`docs/testing.md`, "Real Plex"):
never set it with a token for Mike's own server or any library people use.
With the switch, a token is required and no other value is accepted. Every
collection and playlist the writes create is named
`mithrandir-test-<run id>-...` (the GitHub Actions run and attempt, or a
random ID by hand) and deleted when the test ends, also when a check fails.

### Real-Plex workflow

`.github/workflows/plex-real.yml` runs the Plex checks against the Plex test
server (see "Plex test server") nightly, on demand (Actions, plex-real, Run
workflow), and on pull requests that change `internal/plex/`,
`internal/fakeplex/`, `internal/connections/`, `cmd/plexseed/`,
`deploy/plex-test/`, `testdata/plex-seed/` or the workflow itself. It is
never a required check, and runs queue (`concurrency: plex-test`) because
they share one server. It runs on GitHub-hosted runners, never the homelab
ones, since only it gets the test tokens.

1. `plex-health-and-seed`: `scripts/plex-test-health.sh` checks that the
   server answers `/identity`, that the owner token is valid, and that
   plex.tv lists the server for the owner at the test URL. Each failure says
   what broke. With `PLEX_TEST_SHARED_TOKEN` set it checks the shared account
   too; without it those checks are skipped, not failed (#273). Then
   `cmd/plexseed` makes the server match the manifest.
2. `plex-contract`: `make contract-plex` with the owner token and
   `MITHRANDIR_CONTRACT_PLEX_WRITES=disposable`, so the read suite and the
   write suites run against the test server.
3. `plex-journey`, on schedule and on demand only (about ten minutes):
   `make e2e-plex-real` starts the built binary, not in demo mode, with
   fakellm, and Playwright (`web/e2e/plex-real.spec.ts`) signs in as the test
   owner, who owns the test server and so becomes the admin, approving the
   plex.tv PIN with the owner's token, connects the server, waits for the first sync, runs auto-categorize,
   adds the Keaton collection to Plex, checks the server holds it, then
   deletes it. It runs with `--trace off` and uploads only failure
   screenshots.
4. On a failed scheduled run, `report` opens one issue titled "Real-Plex
   tests failed", labelled `plex-contract`, or comments on the one already
   open, with what the health step found.

Setup (Mike, done 2026-11-27): the GitHub environment is named
`mithrandir / plex-test` (Settings, Environments), and the workflow's jobs
name it exactly so. It holds the secret `PLEX_TEST_OWNER_TOKEN` (the test
owner's plex.tv token, #272) and `PLEX_TEST_SERVER` (`mithrandir-test`), which
the workflow reads as a variable or, as now, a secret. Its deployment
branches stay unrestricted, or pull request runs cannot read the secret. A job
that names an environment that does not exist makes an empty one, so a run
that sees no token usually means the name in the workflow is off.
Optional: `PLEX_TEST_URL` if the server's Railway domain changes (default
https://plex-test-production.up.railway.app), and later
`PLEX_TEST_SHARED_TOKEN` (#273). No other workflow names the environment.

When the failure issue opens: a token that is "not valid" means its account
signed out everywhere or changed its password, so replace the secret; "down"
or "lists no server" means the `plex-test` service on Railway needs a look
(see "If a deploy fails" and "If the volume is lost" below); otherwise a suite
failed, and Plex or our client changed.

To run the suite by hand against a server you own:

```sh
MITHRANDIR_CONTRACT_PLEX_TOKEN=... MITHRANDIR_CONTRACT_PLEX_SERVER="My Server" make contract-plex
```

Start the command with a space, or read the token from a file, so it stays out
of your shell history. Without the variable, `make contract-plex` runs the
suite against fakeplex.

### Provider contract suites

`make contract-providers` runs the model provider contract tests in
`internal/ai`. Without keys they replay the recorded API responses in
`testdata/providers/<provider>/`, with no network. With a key they call the
live API, and the same assertions hold for any reasonable reply:

```sh
 MITHRANDIR_CONTRACT_ANTHROPIC_KEY=... make contract-providers
```

`MITHRANDIR_CONTRACT_ANTHROPIC_MODEL` picks the model (default
`claude-haiku-4-5`). Add `MITHRANDIR_CONTRACT_RECORD=1` to rewrite the
recordings from the live run; they store paths and bodies only, never headers,
so no key reaches the repository. The leading space keeps the key out of shell
history.

The `provider-contract` job in `ci.yml` runs `make contract-providers` on every
pull request with no keys, so it only replays the recordings. The
`provider-contract` job in `nightly.yml` runs on a GitHub-hosted runner and
calls each provider live whose secret is set (Settings, Secrets and variables,
Actions):

| Name | Kind | Purpose |
| --- | --- | --- |
| `MITHRANDIR_CONTRACT_ANTHROPIC_KEY` | Secret | Anthropic API key; without it the job replays the recordings and warns |
| `MITHRANDIR_CONTRACT_ANTHROPIC_MODEL` | Variable, optional | Model to call instead of the default |

On failure it opens one issue titled "Nightly provider contract failed",
labelled `provider-contract`, or comments on the one already open. The
nightly schedule is off until the homelab runner is registered, so start it
from the Actions tab (Run workflow) in the meantime.

### Embedding eval

`make eval-embeddings` measures embedding models on the eval set in
`testdata/evals/embeddings/` and prints recall@10, documents per second and
timings per model. By default it
runs only the builtin model, which needs no Ollama; it takes about 40 seconds
on a 4-vCPU box, or under 10 with `GOEXPERIMENT=simd`. It is a manual step,
never part of CI. To compare Ollama models, pull them first and list them in
`EMBED_MODELS`:

```sh
ollama pull qwen3-embedding:0.6b && ollama pull embeddinggemma
EMBED_MODELS=builtin,qwen3-embedding:0.6b,embeddinggemma make eval-embeddings
```

### Railway

`.railway/railway.ts` declares the Railway project in Railway's Infrastructure
as Code format, so both environments run the same thing. (Railway's older
`railway.json` Config as Code stops working on 2026-12-01 and cannot be used
by new services.) Railway builds the repository's `Dockerfile`, starts
`mithrandir --demo` (the start command replaces the image's entrypoint), and
waits for `/readyz` to answer 200 before it sends traffic. The app listens on
`PORT`, which the service pins to 8080 so its domain always targets that
port. Demo mode uses the built-in fakes, so the service needs no secrets or
volume, and its database is thrown away on every deploy. Run one replica only.
`.railway/railway.ts` has not been through `railway config plan` yet; run it
once from a machine with the Railway CLI linked to the project.

The Railway project `mithrandir` has the demo service, `mithrandir`, linked to
this repository, and the real-Plex test server, `plex-test` (see "Plex test
server" below):

- The `production` environment deploys `main` on every push. This is the
  `main` demo, at https://mithrandir-production-3a8b5f63.up.railway.app.
- PR environments are turned on for the project. Railway creates an
  environment for each pull request from `production`, deploys the PR's head
  on every push, posts the preview link on the pull request, and deletes the
  environment when the pull request closes.

To change the service, edit `.railway/railway.ts`, then run
`railway config plan` and `railway config apply` from a machine linked to the
project. Mike approves creating the project and changing its settings. Agents
only edit the file.

### Plex test server

`plex-test` is a real Plex Media Server for the real-Plex checks
(`docs/testing.md`, "Real Plex"). Railway builds
`deploy/plex-test/Dockerfile`: a pinned `plexinc/pms-docker` with the seed
library from `testdata/plex-seed/` baked in at `/media`. Its 1 GB volume at
`/config` holds Plex's database, its identity and its claim, so the volume is
the only state that matters. `.railway/railway.ts` declares the service, the
volume, `ADVERTISE_IP` and one replica. Three settings live on the service
instead, because the file does not declare them:

- watch paths `deploy/plex-test/**` only, so Focused PR Environments (turned
  on for the project) deploy it only on a pull request that changes it;
- a generated `*.up.railway.app` domain targeting port 32400;
- `PLEX_CLAIM`, only for the first start.

**Seed media.** `scripts/plex-seed-media.sh` reads
`testdata/plex-seed/manifest.json` and writes one two-second black clip per
film and episode, named after a public-domain title so Plex matches it. Edit
the manifest, run the script, and commit both; `--check` fails if the clips and
the manifest disagree. The tests read titles from the manifest.

**Claim the server (Mike, once, about four minutes).**

1. Sign in to plex.tv as the test owner account (#272), not your own, and open
   `https://plex.tv/claim`. The token lasts four minutes.
2. Set it as `PLEX_CLAIM` on the `plex-test` service in the Railway dashboard
   (or paste it to Claude to set) and let the service redeploy.
3. Once the deploy is healthy (the log says "Token obtained successfully"),
   Claude empties `PLEX_CLAIM` (the Railway connector cannot delete a
   variable; delete it in the dashboard if you like) and redeploys.
4. Set the server's friendly name to match `PLEX_TEST_SERVER`
   (`mithrandir-test`): in Plex Web as the owner, Settings, General, Friendly
   name. With the owner token it is also
   `curl -X PUT -H "X-Plex-Token: <owner token>" "https://<domain>/:/prefs?FriendlyName=mithrandir-test"`.

The service was claimed on 2026-11-27 and serves
https://plex-test-production.up.railway.app.

**Seed the library.** `cmd/plexseed` makes the server match the manifest:
it creates missing sections, scans any section that lacks a manifest title,
and waits (10 minutes by default) until each holds its titles. It changes
nothing on a server that already matches and never deletes a section or an
item. It also deletes collections and playlists named `mithrandir-test-*`
that are more than a day old, which crashed write tests leave behind. It
finds the server on plex.tv by the manifest's name, checks that the URL
answers as that server, and logs whether plex.tv advertises the URL. Every
token is redacted from its log.

```sh
PLEX_TEST_OWNER_TOKEN=<owner token> go run ./cmd/plexseed \
  -server https://plex-test-production.up.railway.app
```

To check the server by hand the way the workflow's first step does:

```sh
PLEX_TEST_OWNER_TOKEN=<owner token> scripts/plex-test-health.sh
```

**If the volume is lost** (deleted, or the service recreated), the server
starts unclaimed with a new identity. Signed in to plex.tv as the test owner,
remove the old `mithrandir-test` from its devices at
`https://app.plex.tv/desktop/#!/settings/devices/all`, then claim again as
above. The seeder recreates the library sections on its next run. Nothing
else is lost: the shares and tokens live on plex.tv.

**If a deploy fails:**

- Railway refuses the base image's `VOLUME /config /transcode`: flatten the
  image in the Dockerfile (`FROM scratch`, `COPY --from=<pinned image> / /`,
  then repeat its `ENV` lines and `ENTRYPOINT ["/init"]`), which drops the
  `VOLUME` lines.
- Plex cannot write `/config`: set `RAILWAY_RUN_UID=0` on the service.
- Health check times out on the first start: Plex creates its database then;
  redeploy once before digging further.
