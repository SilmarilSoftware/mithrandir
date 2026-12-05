# Real-Plex test environment on Railway

Status: **Reviewed** by Mike on 2026-11-27 (PR #267). He accepted every
decision, changed decision 1 to keep the server in the existing Railway
project, and asked for a lower cost estimate. He then chose to start with
the owner account only; the shared account and its checks come later (#273,
see "Later: the shared account"). Built so far: the
`MITHRANDIR_CONTRACT_PLEX_WRITES=disposable` switch for the write suites
(#276), and the server's files (#274: `deploy/plex-test/`,
`testdata/plex-seed/`, `.railway/railway.ts`, runbook in docs/factory.md), and
the seeder `cmd/plexseed` (#275), and the workflow
`.github/workflows/plex-real.yml` with its health check
`scripts/plex-test-health.sh` (#277), and the browser journey
`web/e2e/plex-real.spec.ts` (#278, see "Signing in from the browser
journey").

Today every automated Plex check runs against fakeplex. The real-Plex contract
suite exists (`internal/plex/contract_test.go`) but only runs by hand against
Mike's own server, because the nightly job waits for a homelab runner (#145).
The spec also asks, under Plex "Verify", for the collection writes, the
playlist calls and the shared-user permission rules to be checked on "a
disposable test server and a test shared account" before M6 builds on them.

This document designs that server: a small, real Plex Media Server on Railway,
seeded with a fixed library, with an owner and a shared account, and a GitHub
workflow that runs the Plex checks against it with no person involved after
the one-time setup.

## Decisions

1. **A `plex-test` service in the existing `mithrandir` Railway project.**
   *Mike's choice*: Railway is only for testing, and nothing customer-facing
   is planned there. Railway's PR environments copy the base environment's
   services, so a PR deploy must not get its own unclaimed Plex. Railway's
   Focused PR Environments deploy only the services whose files a PR changes:
   turn it on, and give the Plex service watch paths of `deploy/plex-test/**`
   only. A PR that does change those files gets a throwaway, unclaimed Plex
   for its life, which costs little and is never tested against. The first
   follow-up checks this behaves as documented.
2. **Throwaway plex.tv accounts, never Mike's own.** An owner account that
   owns only the test server, and later a shared account that has only the
   share from it (#273). A leaked token can then reach a server full of blank
   clips and nothing else. *Accepted*; Mike creates the owner account now (#272).
3. **Mithrandir runs inside the GitHub job for the browser journey, not as a
   Railway PR deploy.** PR deploys run `--demo` with no volume, no deployment
   key and no setup link anyone can read. Starting the built binary in the job
   (as `make e2e` does today) gives the test the setup link from the log, a
   private database, and no public Mithrandir signed in to real Plex.
   *Accepted, to start with and revisit.* The alternative, a non-demo PR deploy pointed at the test
   server, means reading the setup link from Railway's logs and leaving a real
   sign-in reachable on the internet while the PR is open. (Since ADR 0028
   there is no setup link: the test owner's first sign-in sets the job's
   binary up, because that account owns the test server.)
4. **The real-Plex workflow also runs on pull requests that touch the Plex
   code, but is not a required check.** Same-repository pull requests get the
   workflow's secrets, so code in such a PR could read the test tokens. With
   decision 2 that is acceptable; fork PRs never get secrets. An outside
   server going down must never block a merge, so the check reports but does
   not gate. *Accepted.* Nightly runs catch Plex changing its API; runs on
   Plex client changes catch us breaking our own client.
5. **Always on.** Plex keeps its presence on plex.tv only while it runs, and
   the suite reads the server through plex.tv's resource list. *Accepted*,
   at an estimated $1 to $3 a month (see Cost), measured once it runs.
   Railway's serverless sleep is not worth its cold starts at that price.
6. **The nightly Plex contract job moves to this server.** The existing
   `nightly.yml` job then needs no homelab runner and no token for Mike's real
   server. A second run against Mike's real library can come back later if
   real-library drift (odd metadata, large libraries) proves worth catching.
   *Accepted.*

## The server

### Image and service

- Image: `plexinc/pms-docker`, pinned to one release tag, bumped on purpose
  (a follow-up can let Renovate open the bump). The pin means a red run is our
  change or a Plex change we chose to take, never a surprise update.
- A small `deploy/plex-test/Dockerfile` builds `FROM` that tag and copies the
  seed media to `/media` (read-only, in the image). Railway builds it from the
  repository; the service is added to `.railway/railway.ts` next to the demo
  service, with its own Dockerfile path (`RAILWAY_DOCKERFILE_PATH`). Its watch
  paths and generated domain are set on the service, because the file does not
  declare them (docs/factory.md, "Plex test server"). The Dockerfile
  sits outside the protected root `Dockerfile`, but the first PR still asks
  for Mike's review.
- One Railway volume of 1 GB at `/config`, which holds Plex's database,
  `Preferences.xml` (the claim and server identity) and metadata. Losing it
  means claiming again, so it is the only state that matters.
- `RAILWAY_RUN_UID=0` if the volume's permissions block Plex's own user
  (Railway documents this for images that do not run as root).
- One replica. Plex's database is SQLite.

### Reaching it from GitHub's runners

Mithrandir only ever dials the connections plex.tv advertises. On Railway,
Plex's own LAN address is a private Railway address, which plex.tv lists as a
local `plex.direct` connection that nothing outside Railway can reach.

- Give the service a Railway domain (`*.up.railway.app`) targeting port 32400.
  Railway's edge terminates TLS and forwards plain HTTP to Plex.
- Set `ADVERTISE_IP=https://<that domain>:443`. The image writes it to Plex's
  custom server access URLs, so plex.tv advertises it as a remote connection.
- Mithrandir's connection order (`internal/connections`: local, then remote,
  then relay) tries the unreachable local address first, times out, then
  verifies the Railway address. That is the same path a real remote server
  takes, which is worth testing. The domain resolves to a public address, so
  the SSRF guard (ADR 0013) allows it with no change.
- Only `/identity` answers without a token. Everything else needs the owner's
  or the shared account's token, as on any Plex server.

### Claim and sign-in

A new Plex server is unclaimed: it belongs to no plex.tv account and plex.tv
lists it nowhere. The claim is done once:

1. Signed in to plex.tv as the test owner, get a claim token from
   `https://plex.tv/claim`. It lasts four minutes.
2. Set it as the service variable `PLEX_CLAIM` and redeploy. On first start
   the image claims the server for the owner and stores the result in
   `/config`.
3. Remove `PLEX_CLAIM`. Later restarts and redeploys keep the claim, because
   it lives on the volume.

Name the server `mithrandir-test` (Plex's friendly name setting) so the suite
picks it by name.

### Seed library

The library is fixed and small, so the tests can assert exact titles and
counts on this server (the existing suite only asserts shapes, so it still
passes on any library).

- **Placeholder clips, real titles.** Each "film" is a two-second blank clip
  of a few kilobytes, named after a public-domain film, for example
  `The General (1926)/The General (1926).mp4`. Plex matches metadata by file
  name, not content, so the agents fill in real directors, cast and genres
  from Plex's metadata servers while the image stays tiny and holds no real
  footage. The clips are generated once by a committed script
  (`scripts/plex-seed-media.sh`, ffmpeg) into `testdata/plex-seed/media/`.
- **Films** (movie section, shared with the shared account): about a dozen
  silent-era titles chosen to form the same groups the demo fixtures do, for
  example several Buster Keaton and Charlie Chaplin films, one Murnau, and a
  couple of loners. That lets the categorize journey propose a known
  director collection.
- **Shows** (TV section, not shared): one public-domain series with two or
  three episodes, so the "a shared user cannot see an unshared library" check
  has something to miss.
- **A manifest**, `testdata/plex-seed/manifest.json`, lists each section, its
  path under `/media`, its titles, and which sections are shared.

A seeder (`cmd/plexseed`, a small binary like the fakes) reads the manifest
and, with the owner's token, makes the server match it: create any missing
section (`POST /library/sections` with the movie or TV agent and the
`/media` path), start a scan, and wait until each section holds the
manifest's titles. It is idempotent, so every workflow run starts with it and
it does nothing when the server already matches. It never deletes a section
or an item.

If Plex fails to match a placeholder clip to its title (a risk to check in the
first follow-up), the clip is renamed or replaced in the manifest; the tests
read titles from the manifest, not from code.

### Accounts

- **Test owner**: a new plex.tv account with its own email address (an alias
  of Mike's is fine), a password in Mike's password manager, and two-factor
  sign-in on. It owns the test server and nothing else.
- **Test shared account** (later, #273): a second new plex.tv account. The
  owner shares the Films section only with it, from Plex Web, and the shared
  account accepts.
  The share lives on plex.tv, so it survives every redeploy.
- Free accounts should be enough: the tests never stream, and remote
  playback is what Plex began charging for in 2025. The first follow-up checks
  this before building on it.
- A Plex token lasts until its account signs out everywhere or changes its
  password. If either happens, the next run's health step fails and the
  failure issue says which token to replace.

### First-run checks

Checked once the service is created and claimed (#274), and filled in here.
The service was created and claimed on 2026-11-27.

| Check | Result |
| --- | --- |
| The claim survives a redeploy | **Yes** (2026-11-27). Redeployed with `PLEX_CLAIM` empty; the server stayed claimed and the image made no new claim. |
| plex.tv lists the Railway domain as a remote connection | Pending: needs the owner token, so the seeder's health step (#275) checks it. Mike loaded Plex Web on the Railway domain, so the domain itself serves Plex. |
| Plex matches the placeholder clips to their titles | Pending: needs the library sections, which the seeder (#275) creates. |
| A free owner account is enough | **Yes** for claiming and serving (the owner account is free). The API calls are confirmed by the first real-Plex run. |
| Railway accepts the base image's `VOLUME /config /transcode` | **Yes** (2026-11-27). The first deploy built and passed its `/identity` health check; no flattening needed. |
| Focused PR Environments skip `plex-test` on a PR that does not touch `deploy/plex-test/` | **Yes** (2026-11-27). Railway's comment on PR #294 lists `plex-test` as not affected, and only the demo service deployed. |
| Real monthly cost after a week (replaces the estimate under Cost) | Pending until 2026-12-04. |

## Secrets

- A GitHub environment (built as `mithrandir / plex-test`, see
  docs/factory.md) holds the secrets
  `PLEX_TEST_OWNER_TOKEN` (and later `PLEX_TEST_SHARED_TOKEN`), and
  `PLEX_TEST_SERVER` (`mithrandir-test`, a variable or a secret). Only the real-Plex workflow names
  that environment.
- `ci.yml` never gets them. Its jobs run on the homelab runners, which run
  pull request code and keep state between jobs (docs/factory.md, CI speed).
  The real-Plex workflow runs on GitHub-hosted runners, which start clean.
- GitHub masks the secrets in logs, and the contract suite already redacts
  every token it reports (`redactor` in `contract_test.go`). The new suites
  reuse it. Server access tokens that plex.tv returns are added to the
  redactor as soon as they are read.
- No token is written to the repository, to a test fixture, to an artifact
  upload, or to a Playwright trace (the journey runs with `--trace off` and
  saves screenshots only).
- The Railway claim token is set by hand, used once, and removed.

## What runs against it

| Check | What it proves | When |
| --- | --- | --- |
| Health | `/identity` answers on the Railway domain; the owner token (and the shared token, once set) is valid; plex.tv lists the server for each account | First step of every run |
| Seed | The server matches the manifest (creates what is missing) | Every run, after health |
| Plex contract, read | The existing read-only suite, against this server instead of Mike's | Nightly, on demand, PRs touching Plex code |
| Plex contract, writes | `TestContractPlexWrites` and #248's playlist writes, against real Plex. Allowed only when `MITHRANDIR_CONTRACT_PLEX_WRITES=disposable` is set, which only this workflow sets, so it can never write to Mike's server | Nightly, on demand, PRs touching Plex code |
| Shared-account permissions (later, #273; skipped while `PLEX_TEST_SHARED_TOKEN` is unset) | With the shared token: the server shows as not owned; only Films is visible; the account can create, edit and delete its own playlist; a collection write is refused (the 403 that becomes `server_owner_required`); the owner's playlists are not listed | Nightly, on demand, PRs touching Plex code |
| Browser journey | The built binary, signed in as the owner: sync, categorize with fakellm, apply a collection, see it in Plex. With #273, the shared account also makes a playlist and is refused a collection | Nightly and on demand only (about 10 minutes) |

Write tests name everything they create `mithrandir-test-<run id>-…` and
delete it at the end. The seed step also deletes any collection or playlist
with that prefix older than a day, so a crashed run cannot leave the server
drifting. The model is always fakellm: the real-model checks stay with the AI
eval job.

"PRs touching Plex code" means changes under `internal/plex/`,
`internal/fakeplex/`, `internal/connections/`, `cmd/plexseed/`,
`deploy/plex-test/` or `testdata/plex-seed/`.

### The workflow

A new `.github/workflows/plex-real.yml`, separate from `ci.yml`:

- Triggers: `schedule` (nightly), `workflow_dispatch`, and `pull_request`
  with the paths above. Never `pull_request_target`.
- `runs-on: ubuntu-latest`, and the `plex-test` environment (named
  `mithrandir / plex-test` in GitHub, as Mike created it).
- `concurrency: plex-test` with `cancel-in-progress: false`, because the
  runs share one server and must not interleave writes.
- Jobs: `plex-health-and-seed`, then `plex-contract` (read, writes, shared)
  and, on schedule or dispatch, `plex-journey`.
- On a failed scheduled run it opens one issue titled "Real-Plex tests
  failed", labelled `plex-contract`, or comments on the open one, as
  `nightly.yml` did for the old Plex job. A failed health step says which part failed
  (server down, owner token, shared token, not listed on plex.tv) so the
  issue tells Mike what to fix.
- The `plex-contract` job in `nightly.yml` is removed in the same change.

### Signing in from the browser journey

Mithrandir signs in with a strong plex.tv PIN that a person approves on
`app.plex.tv/auth` (ADR 0007). CI must never type a password into Plex's
sign-in page: it meets captchas, two-factor prompts and lockouts. Two ways to
approve the PIN without a password, to be tried in the journey's follow-up
before the journey is written:

1. **Approve through plex.tv's API with the account's token**, the call Plex's
   own page makes when a signed-in user accepts. The journey reads the PIN
   from the auth URL Mithrandir returns and approves it with the owner's (or
   shared account's) token. *Preferred*: no third-party UI in the test.
2. **Open `app.plex.tv/auth` in Playwright with the account already signed
   in**, by loading the plex.tv web session from the token first, then
   pressing Accept. It depends on Plex's web app, so it breaks when Plex
   changes its page.

If neither works, the journey is dropped and the API-level checks above still
cover the server.

**Tried on 2026-11-28 (#278).** plex.tv's call is `PUT
https://plex.tv/api/v2/pins/link` with the form field `code` (the PIN code
from the auth URL) and the account's token.

- Way 1 as Mithrandir's own client (`X-Plex-Product` naming the journey):
  **403** "This action is not available for this device". plex.tv links PINs
  only for Plex Web.
- Way 2: with the owner token in app.plex.tv's `localStorage`
  (`myPlexAccessToken`, also with `clientID`), the auth page calls
  `clients.plex.tv/api/v2/users/signin`, gets **400**, and stays an empty
  shell with nothing to press.
- Way 1 with the request presenting as Plex Web (`X-Plex-Product: Plex Web`,
  a Chrome platform, a fixed client identifier): **204**, and the whole
  journey passes.

*Mike's choice*: the journey presents as Plex Web, for the throwaway test
owner only. If plex.tv tightens the check, the nightly run fails and opens
the usual failure issue. Mithrandir's sign-in code does not change for tests: no
test-only login path, since that would live in `internal/auth` and ship in
every build.

## Cost

Railway bills by the minute for memory, CPU, volume and egress (about $10
per GB of memory a month, $20 per vCPU a month and $0.15 per GB of volume a
month when this was written). An idle Plex with a dozen tiny clips uses very
little, so memory is nearly the whole bill. The first follow-up measures the
real numbers from Railway's metrics after a week and updates this table.

| Item | Estimate |
| --- | --- |
| Plex idle, about 100 to 200 MB of memory | about $1 to $2 a month |
| CPU, idle apart from a scan per run | under $0.50 a month |
| 1 GB volume | under $0.25 a month |
| Egress (API answers only, no streaming) | negligible |
| **Railway total** | **about $1 to $3 a month**, likely inside the Hobby plan's included $5 of usage alongside the demo service |
| GitHub-hosted minutes: about 5 minutes per contract run, 10 per journey | about 600 minutes a month at one PR run a day plus nightly |

The project's Railway usage limit (Railway cost control) caps a runaway
service.

## What Mike does by hand

Once, in this order:

1. Create the test owner plex.tv account with its own email address,
   password and two-factor sign-in, and store its token (#272).
2. Merge the first follow-up. Claude then creates the `plex-test` service,
   its volume and its domain in the `mithrandir` project with the Railway
   connector, and turns on Focused PR Environments.
3. Claim the server: get the claim token at `https://plex.tv/claim` as the
   owner and set `PLEX_CLAIM` on the service (or paste it to Claude to set),
   within four minutes. Claude removes it after the first start.
4. Create the GitHub environment (done as `mithrandir / plex-test`) with the secret
   `PLEX_TEST_OWNER_TOKEN` and the variable `PLEX_TEST_SERVER` (#272).
5. Review and merge the workflow pull request (`.github/` is protected).

Afterwards only when the failure issue asks: replace a token, or reclaim the
server if the volume is lost.

## What is automated

Creating the Railway service once the first follow-up merges; seeding and
re-seeding the library; cleaning up after write tests; health checks; the
contract, write and permission suites on every run; the browser journey
nightly; the failure issue; and, later, Plex image bumps.

## Follow-up issues (proposed, not filed)

Each is sized for one pull request. They are filed when this document
merges; #272 (Mike's accounts) is already filed.

1. **Railway Plex test service.** `deploy/plex-test/Dockerfile`, the
   `plex-test` service in `.railway/railway.ts` with its watch paths, the seed
   media script and clips, the manifest, and a runbook
   in `docs/factory.md` with Mike's hand steps. Includes the checks this
   design assumes: the claim survives a redeploy, plex.tv advertises the
   Railway domain, Plex matches the placeholder clips, free accounts suffice,
   Railway accepts the base image's `VOLUME`, Focused PR Environments skip
   the service, and the real monthly cost. Needs Mike for the claim; blocked
   by #272. *size/m*
2. **Seeder.** `cmd/plexseed`: make the server match the manifest, idempotent,
   with stale-test cleanup; tested against fakeplex. Blocked by 1. *size/s*
3. **Contract writes on a disposable server.** The
   `MITHRANDIR_CONTRACT_PLEX_WRITES=disposable` switch, so the write suites
   (collections now, #248's playlists) run against real Plex with prefixed
   names and cleanup. Blocked by #248. *size/s*
4. **Shared-account contract suite.** Moved to the backlog as #273 (Mike,
   2026-11-27: owner testing first).
5. **Real-Plex workflow.** `.github/workflows/plex-real.yml` as above,
   removes the Plex job from `nightly.yml`, updates the Testing strategy
   table in `docs/spec.md`, and replaces the Plex half of #145. Protected
   path: needs Mike's review. Blocked by 1 to 3. *size/s*
6. **Real-Plex browser journey.** Try the two PIN approaches, then the
   journey in the table above as a Playwright project that only runs in this
   workflow. Blocked by 5, #250 and #256. *size/m*

## Later: the shared account

Mike chose to start with the owner account only. Everything above runs with
`PLEX_TEST_OWNER_TOKEN` alone: the workflow and the suites skip the
shared-account checks, without failing, while `PLEX_TEST_SHARED_TOKEN` is
unset, and the health step reports that they were skipped. Backlog #273 adds
the second account, the Films share, `TestContractPlexShared` and the
journey's shared-user leg. Until then the shared-user permission rule is
checked only against fakeplex.

## Open question for Mike

- Should a run against your real library stay as an occasional, by-hand
  check after the nightly job moves to this server?
