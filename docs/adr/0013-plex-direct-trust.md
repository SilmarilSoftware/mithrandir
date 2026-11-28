# 0013. How far the SSRF guard trusts `*.plex.direct`

Date: 2026-11-26. Status: accepted. Amended 2026-11-28 (issue #336): the
`plex.direct` exception needs HTTPS, redirects are refused, and more
non-public ranges are blocked.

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

The first version of the guard did not make that handshake hold. Plain
`http://` URLs were accepted, so a `plex.direct` name led to its private
address with no TLS at all, and the HTTP client followed redirects, so a
server that passed the `/identity` check could answer a later request with a
redirect to `http://10-0-0-5.<anything>.plex.direct/...`, and Go forwarded the
`X-Plex-Token` header there.

## Decision

- A host whose name ends in `.plex.direct` (any case, an optional trailing
  dot) skips the private, loopback and unique-local checks only for `https`.
  The guard does the TLS handshake itself (`Guard.DialTLSContext`) on the
  address it checked and returns the connection only after the certificate
  verifies for that name. Plain `http` to a `plex.direct` name gets the
  public-only rule, so a private address there fails with
  `ErrBlockedAddress`. Other names keep the public-only rule for both schemes.
- The guarded HTTP client never follows a redirect. A 3xx answer from a Plex
  server is an error wrapping `ErrRedirect`, so a server cannot send a
  request, its method or its token to another host.
- The public-only rule also refuses ranges the standard library does not call
  private: `0.0.0.0/8`, `100.64.0.0/10` (carrier-grade NAT and Tailscale),
  `192.0.0.0/24`, `198.18.0.0/15`, and the NAT64 (`64:ff9b::/96`) and 6to4
  (`2002::/16`) prefixes, which can embed a private IPv4 address. They are in
  `internalPrefixes` in `internal/plex/guard.go`.
- Every name, `plex.direct` included, is refused link-local addresses
  (`169.254.0.0/16`, `fe80::/10`, link-local multicast) and the cloud
  metadata addresses outside them (`fd00:ec2::254` for AWS over IPv6,
  `100.100.100.200` for Alibaba Cloud). A Plex server never needs these, and
  they are where a cloud instance's credentials live. IPv4-mapped IPv6 forms
  are unmapped before the check.
- If any resolved address is refused, the dial fails with
  `ErrBlockedAddress`; the guard does not fall back to another answer.

## Consequences

- LAN and same-host Plex servers keep working with no setting to turn on, as
  long as they are reached over HTTPS, which is how plex.tv advertises
  `plex.direct` URIs. A LAN server reached by plain `http` and a private
  address is refused. The demo and test loopback switch (`AllowLoopback`)
  still lets plain `http` reach fakeplex on loopback.
- The claim above now holds: before Mithrandir sends a request to an internal
  address through a `plex.direct` name, the server there has shown a valid
  certificate for that name.
- A hosted Mithrandir on a cloud VM cannot be steered to its metadata
  service through a crafted `plex.direct` name or a DNS answer.
- Other private services on the LAN stay reachable through `plex.direct`
  names, as above. Narrowing that further (for example only addresses
  plex.tv lists for that server) would be a separate change.
- New metadata addresses are added to `metadataAddrs` in
  `internal/netguard`, with a test; model provider requests use the same
  list (ADR 0016).
