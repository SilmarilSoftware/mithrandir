# 0018. Prometheus metrics: own registry, low-cardinality labels

Date: 2026-11-29. Status: accepted.

## Context

The spec promises a Prometheus `/metrics` endpoint (issue #363). Labels are
where metrics go wrong: every distinct label value is a new series kept in
memory by the app and by Prometheus, and a label is also text that leaves
the instance. Mithrandir's natural identifiers are user IDs, library and
film titles, prompts and tokens, none of which should ever become a label.

## Decision

- **Own registry.** `internal/metrics` builds a `prometheus.Registry` per
  app, never the global default one, so there is no global state and tests
  scrape a fresh registry. The Go and process collectors are registered on it.
- **A nil `*metrics.Metrics` records nothing.** The app wires the same hooks
  (`jobs.Options.Observe`, `ai.Settings.Observe`, `catalog.Service.Observe`
  and the HTTP middleware) whether metrics are on or off. Those packages take
  plain function hooks and do not import Prometheus.
- **Label policy.** A label value must come from a small set the code
  controls:
  - HTTP `route` is the chi route pattern (`/api/v1/libraries/{id}`), and
    `unmatched` for anything no route matched, including the web UI's pages,
    so a raw path never becomes a label. `method` is one of the standard
    methods or `OTHER`; `code` is the status code.
  - Jobs use the registered job type and a fixed outcome set.
  - AI calls use the role and the provider *type* (`anthropic`, `ollama`),
    never the provider's name or ID, which an admin types.
  - Sync, index and build labels are fixed words and the build version.
  - Never a user ID, server, library or item title, prompt, model reply,
    token or API key.
- **Scrape-time gauges** (`mithrandir_jobs_queued`, `mithrandir_index_items`)
  are read from the store on each scrape with a 5 second limit. They are the
  only store reads that cross tenants outside the job runner, and they return
  counts only. A failed read is logged and leaves that gauge out of the scrape
  instead of failing it.
- **Access.** Off by default. With a token, a bearer check in constant time;
  without one, loopback and the trusted proxies only, judged on the client
  address after the forwarded-for walk, so a public request forwarded by the
  proxy is refused. Refusals other than a bad token are 404, like an off
  endpoint.

## Consequences

- Per-user or per-library numbers are not available from `/metrics`; the
  admin UI's usage pages remain the place for them.
- A new metric or label must follow this policy; reviewers check it against
  this list.
- OpenTelemetry export (issue #364) can reuse the same hooks.
