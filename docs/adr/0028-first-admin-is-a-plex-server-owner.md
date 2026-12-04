# 0028. The first admin is a Plex server owner, not a setup link

Date: 2026-12-04. Status: accepted. Amends ADR 0022 and F1 in
`docs/spec.md`: the one-time setup link is gone.

## Context

On a fresh database Mithrandir logged a one-time `/setup#<capability>` link,
valid for 30 minutes and replaced on every restart, and only the person who
opened it could become the admin. Installing on Unraid, Mike had to dig the
link out of the container log, paste it onto the right address, and restart
when it ran out. Mike (2026-12-04): "this type of magic link based onboarding
experience is pretty bad".

Seerr shows a setup page on first start, and whoever signs in with Plex
first becomes the admin. That is simple, but anyone who reaches the page
first can take the instance.

## Decision

**Whoever signs in first with a Plex account that owns a Plex Media Server
becomes the admin.** While the instance has no users, a plain login whose
account plex.tv lists as owning at least one server is created as an admin,
and its origin is stored as the first address, in one transaction, so two
sign-ins at once cannot both win. Any other account is refused with 403
`server_owner_required`, and once anyone holds the instance everyone else
needs an invitation, as before. No server is chosen yet at that point, so
the check is "owns a server", not "owns this server": the admin connects
their server next, in setup.

**That first sign-in must come from an IP address or a home network name.**
Before the claim, an unsafe request passes the origin check when its
`Origin` matches its `Host` (ADR 0022), and so would a DNS-rebinding page: a
site the owner visits points its own name at the owner's server and signs
in through the owner's browser. The setup link was what stopped that. A
rebinding page always has a public name, so the first admin may only claim
from a page at an IP literal (any IP, so Tailscale and VPS addresses work)
or a name `config.PlainHTTPHost` accepts (loopback, a single-label name, or
`.local`, `.lan`, `.home.arpa`, `.internal`). Elsewhere it is 403
`setup_address_required`, and the sign-in page says to open Mithrandir at
its IP address and add the public name afterwards in Settings > Network.
Demo mode, which never pins an address, and a configured
`MITHRANDIR_SERVER_PUBLIC_URL`, which already pins the origin, lift this
rule.

**The sign-in page is the setup page.** The public `GET /api/v1/setup`
answers `claimed` and `claimableHere`, and `/signin` reads "Set up
Mithrandir" until someone has. `/setup`, the `setup` sign-in kind,
`POST /api/v1/setup/check` and the startup link are removed; startup logs
how to become the admin instead. Demo mode needs no special case: its demo
owner owns the fake server and its friend does not.

## Consequences

- Install is: start the container, open its IP address, sign in with Plex.
  Nothing to copy from a log and nothing that expires.
- Someone on the home network who owns a Plex server of their own (a
  housemate) could set up a fresh instance before its owner. They gain an
  empty Mithrandir and nothing on the owner's Plex, since every Plex call
  uses the signed-in person's own token; the owner sees "no Mithrandir user"
  and starts again with a fresh `/config`. The window closes at the first
  sign-in.
- A reverse-proxy-first install cannot be set up at its public name: it is
  set up once at the IP address, or with `MITHRANDIR_SERVER_PUBLIC_URL` set.
- The first sign-in makes one more plex.tv call (resources), and is 502 if
  plex.tv cannot answer it.
- Old databases may still hold `setup` invitation rows; they are never
  claimed and are pruned like any other expired invitation. No migration.
