# 0022. Configure in the app, not in a file

Date: 2026-11-30. Status: accepted; amended by ADR 0028, which removes the
setup link. Replaces the YAML file with environment
overrides described under Configuration in `docs/spec.md`. Amends ADR 0017:
HSTS and the `__Host-` cookie names follow the request's stored address, not
`server.public_url`.

## Context

Before this decision, Mithrandir needed a YAML file or `MITHRANDIR_*`
variables before it would start, and two of them were required: a public URL
and a deployment key the person had to generate with `openssl`. Nothing
about either needs the person: the app can generate the key and learn the
address itself (below). Most homelab installs (Unraid, Docker
Compose, TrueNAS) never write a config file. Mike (2026-11-30): configure
through the app; use environment variables only when there is no other way.
A mounted `/config` directory is fine and expected: Sonarr and Radarr keep
their database and generated files in one, and homelab users already
persist it.

A setting can live in the database only if the app can start, open the
database and serve its first page without it.

## Decision

**A `/config` volume is the standard install, and it needs no variables.**
`docker run -p 8080:8080 -v <dir>:/config ghcr.io/silmarilsoftware/mithrandir`
starts, prints a setup link, and everything else is set in the app. The
database and the generated `deployment.key` live in `/config`, so backing
it up backs up the instance.

**None of these variables is required.** Each has a default in code, so an
install sets none of them. They exist for the rare install that needs to
change something before the database opens, or for platform plumbing:

| Variable | Default | Why it is not a Settings page |
| --- | --- | --- |
| `MITHRANDIR_DATABASE_PATH` | `data/mithrandir.db` for the bare binary; the image's own `ENV` makes it `/config/mithrandir.db`, so a Docker user never sets it | It says where the database is |
| `PORT`, `MITHRANDIR_SERVER_ADDRESS` | `:8080`. Docker users change the host side of the port mapping instead | The listener exists before the database. `PORT` is what hosting platforms such as Railway set |
| `MITHRANDIR_DEMO`, `--demo` | off | Picks the process mode |
| `MITHRANDIR_DEPLOYMENT_KEY` | generated into `deployment.key` (below) | Override for people who keep the key out of the backup |
| `MITHRANDIR_SERVER_PUBLIC_URL`, `MITHRANDIR_SERVER_TRUSTED_PROXIES` | none: set in Settings > Network (below) | Override for hosted installs, and the way back after a lockout |
| `OTEL_EXPORTER_OTLP_*` | export off | The OpenTelemetry convention; its headers and TLS settings are environment-only in the SDK anyway |
| `MITHRANDIR_MODELS_BUILTIN_DIR`, `MITHRANDIR_DATABASE_MIGRATE_ON_START` | the `make model` folder (the image sets its own); migrate on | Packaging and operations. Not in the README |
| `MITHRANDIR_TEST_MODE`, `MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX` | off | Tests only |

**The deployment key is generated on first start.** With no
`MITHRANDIR_DEPLOYMENT_KEY`, the app reads `deployment.key` beside the
database. If that file is missing and the database holds no sealed values,
it writes 32 random bytes there (mode 0600) and logs that the key must be
backed up with the database. If the file is missing and sealed values exist,
startup fails and says so, rather than making a key that opens nothing. The
database keeps one sealed check value, so a wrong key fails startup with a
clear message instead of failing every decrypt later. A data directory that
is not writable fails startup naming the directory and the user ID. The
variable still wins when set, for people who keep the key apart from the
backup.

**Mithrandir learns its address instead of requiring a public URL.** The
public URL did three things: it pinned the exact `Origin` on unsafe requests,
chose `__Host-` cookie names and set HSTS. These move to a list of
addresses stored in the database (Settings > Network):

- Before anyone has claimed the instance, an unsafe request is allowed when
  its `Origin` matches its `Host`, as demo mode does today. The setup link is
  printed as a path to open at whatever address the person uses.
- Claiming the instance saves the origin the admin used as the first address.
- After that, `Origin` must be one of the addresses. The request's `Host`
  picks the address, and its scheme picks the cookie names and HSTS. A page
  opened at an unlisted host loads but cannot sign in, and says that an admin
  can add the address. This keeps the DNS-rebinding protection the pin gave.
- The scheme comes from the stored address, never from the connection or
  `X-Forwarded-Proto`, so a TLS-terminating proxy or Cloudflare Tunnel that
  talks plain HTTP to Mithrandir still gets `__Host-` Secure cookies with no
  proxy setting. Seerr instead sets `Secure` only when Express, with "trust
  proxy" on, sees `X-Forwarded-Proto: https`.
- An admin can add and remove addresses, but not the one they are using.
- `MITHRANDIR_SERVER_PUBLIC_URL` stays as an override for hosted and
  infrastructure-as-code installs, and as the way back after a mistake. When
  set it is the only address and the page is read-only.

**Plain HTTP is allowed on LAN addresses** (Mike, 2026-11-30, #390). An
address may be `http://` when its host is loopback, a private or link-local
IP, a single-label name, or a name ending in `.local`, `.lan`, `.home.arpa`
or `.internal`; anything else must be HTTPS. On such an address the cookies
drop `Secure` and the `__Host-` prefix and no HSTS is sent, so sessions
there travel unencrypted on the home network, as with Sonarr or Plex Web.
Settings marks the address "Not encrypted". The README leads with
`http://<server IP>:<port>` for home use and keeps the reverse proxy section
for access from outside.

**Everything else moves to Settings and is stored in the database**, read
live so a change needs no restart:

| Setting | Where |
| --- | --- |
| Sync schedule (default every 6 hours, or off) | Settings > Libraries |
| Metrics endpoint on/off and its bearer token (shown once, stored as a hash) | Settings > Monitoring |
| Trusted proxies | Settings > Network, which suggests the peer address of the current request when it came through a proxy. `MITHRANDIR_SERVER_TRUSTED_PROXIES` stays as an override, like the address |

**The YAML file and `--config` are removed.** A removed variable that is
still set logs a warning naming the Settings page that replaced it.

## Consequences

- Setup asks no new questions: the two required settings disappear, and the
  rest are defaults an admin changes in Settings.
- On a plain-HTTP LAN address anyone on the network who can watch traffic
  can take a session. HTTPS through a reverse proxy stays the advice for
  access from outside the home.
- A stolen `/config` backup now holds the key and the sealed values together
  unless the person sets the variable. The README says so.
- The address list, cookie names and origin check change `internal/auth`, a
  protected path, so those pull requests need Mike's review.
- Each new setting gets a migration and an admin API, and the scheduler,
  metrics handler and client-address walk read their setting at run time.
