# 0013. How far the SSRF guard trusts `*.plex.direct`

Date: 2026-11-26. Status: accepted.

## Context

Mithrandir dials the server URIs that plex.tv advertises for each Plex Media
Server. Those URIs come from outside, so the dialer in `internal/plex`
(`Guard`) is an SSRF guard: it resolves the host, checks every address, and
dials the address it checked, so a second DNS answer cannot swap in another.
For ordinary names it allows only public addresses.

Most Plex servers are on the same LAN as Mithrandir, and plex.tv advertises
them as `https://<ip-with-dashes>.<server-hash>.plex.direct:32400`. Plex runs
the `plex.direct` DNS zone and issues the TLS certificates for it, and the
name resolves to the private (or loopback) address written in it. If the guard
blocked private addresses for these names, Mithrandir could not reach the
servers it exists to manage.

The trust has a cost. Anyone who can put a URI into a plex.tv resource list
for an account Mithrandir uses (the account owner, or a server shared with
them) can make Mithrandir dial any private address on its network through a
`plex.direct` name, because the address is chosen by the name. The response
must still be a TLS handshake for a `plex.direct` certificate and then a Plex
API answer before Mithrandir reads anything, which limits what such a dial
can do, but the connection is still made.

## Decision

- A host whose name ends in `.plex.direct` (any case, an optional trailing
  dot) skips the private, loopback and unique-local checks. Other names keep
  the public-only rule.
- Every name, `plex.direct` included, is refused link-local addresses
  (`169.254.0.0/16`, `fe80::/10`, link-local multicast) and the cloud
  metadata addresses outside them (`fd00:ec2::254` for AWS over IPv6,
  `100.100.100.200` for Alibaba Cloud). A Plex server never needs these, and
  they are where a cloud instance's credentials live. IPv4-mapped IPv6 forms
  are unmapped before the check.
- If any resolved address is refused, the dial fails with
  `ErrBlockedAddress`; the guard does not fall back to another answer.

## Consequences

- LAN and same-host Plex servers keep working with no setting to turn on.
- A hosted Mithrandir on a cloud VM cannot be steered to its metadata
  service through a crafted `plex.direct` name or a DNS answer.
- Other private services on the LAN stay reachable through `plex.direct`
  names, as above. Narrowing that further (for example only addresses
  plex.tv lists for that server) would be a separate change.
- New metadata addresses are added to `metadataAddrs` in
  `internal/plex/guard.go`, with a test.
