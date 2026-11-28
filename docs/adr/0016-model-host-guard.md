# 0016. Model host requests: a dial-time address guard, no proxy, no cross-host redirects

Date: 2026-11-28. Status: accepted.

## Context

The security review before open-sourcing (issue #338) found that model
provider requests went out through `http.DefaultClient`: any base URL an admin
typed was dialled, cloud metadata addresses included, redirects were followed
(Go drops `Authorization` on a cross-host redirect but not Anthropic's
`X-Api-Key`), and a stored key followed a changed base URL to the new host.
Private addresses cannot simply be blocked: Ollama and other local servers
usually run on the LAN or on the same machine.

## Decision

- **One guarded client for every model host call.** `ai.Settings` sends the
  model list and hands the same client to the OpenAI-compatible, Ollama and
  Anthropic plugins, so tests, chat, categorize and embeddings all use it.
  `Settings.HTTPClient` still overrides it, for tests that replay recordings.
- **Checked at dial time.** The dialer resolves the host, refuses it if any
  address is link-local or a cloud metadata address, and dials the address it
  checked, so a second DNS answer cannot swap one in. The list is
  `internal/netguard`, shared with the Plex guard (ADR 0013). Private and
  loopback addresses stay allowed.
- **Proxy settings are ignored**, as for Plex: through a proxy the dialer
  would only see the proxy's address. An operator who needs a proxy for cloud
  model APIs is not supported yet; that would be a separate change.
- **Redirects only on the same scheme and host.** Anything else is
  `ai.ErrRedirect`.
- **A key stays with its host.** Updating a provider so that its base URL
  names another scheme, host or port, without a key in the body, clears the
  stored key. A cloud provider's empty base URL counts as its default
  endpoint.
- **Members see a short reason for a failed chat turn.** `chat.ModelError`
  gives a reason without the host's error text, which carries the request
  URL; the admin's turn debug view keeps the full text.

## Consequences

- A hosted Mithrandir cannot be pointed at its cloud metadata service through
  a model provider, and a key cannot be moved to another host without being
  typed again.
- The OpenAI and Anthropic clients retry a refused dial like any connection
  error, so a blocked host takes a second or two to report.
