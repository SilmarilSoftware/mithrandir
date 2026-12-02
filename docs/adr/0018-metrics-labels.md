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
- OpenTelemetry export (issue #364) reuses the same registry; see below.

## Addendum: OTLP export (issue #364)

- **One source of metrics.** The OTLP exporter reads the same registry
  through the OpenTelemetry Prometheus bridge
  (`go.opentelemetry.io/contrib/bridges/prometheus`), so both outputs carry
  the same series and labels and this policy covers both. When only OTLP is
  on, the registry still records and `/metrics` answers 404.
- **No OpenTelemetry globals.** `internal/telemetry` builds its own tracer,
  meter and logger providers and passes the tracer to the HTTP middleware,
  the job runner, the Plex server client's transport and the AI meter. It
  never calls `otel.SetTracerProvider`, so Genkit's own spans, which hold
  prompts and replies, go to the no-op global provider and are never sent.
- **Span attributes follow the label policy.** Request spans carry the
  method, route pattern and status code; job spans the type, attempt and
  outcome; Plex spans the method and status code, not the URL (a Plex URL
  can carry a token); model spans the role, provider type, model name and
  token counts. A failure sets the span's status, never the error text,
  which can quote a prompt or a provider's reply.
- **Off means nothing runs.** With no endpoint, `telemetry.New` returns nil;
  a nil `*Telemetry` hands out a no-op tracer and the stdout logger.
- **Bounded shutdown.** The exporters flush after the server, the job
  runner and the database have stopped, for at most 5 seconds.
- **Not done:** incoming `traceparent` headers are ignored, since requests
  come from browsers, and Plex.tv sign-in calls are not traced.
