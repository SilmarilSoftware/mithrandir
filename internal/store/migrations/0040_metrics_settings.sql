-- The Prometheus /metrics endpoint, turned on and given its token in
-- Settings > Monitoring (ADR 0022). metrics_enabled serves /metrics (off by
-- default). metrics_token_hash is the SHA-256 of the bearer token /metrics
-- then requires; the token itself is shown once and never stored. NULL
-- means no token: only loopback and the trusted proxies may scrape.

-- +goose Up
ALTER TABLE instance_settings ADD COLUMN metrics_enabled INTEGER NOT NULL DEFAULT 0
    CHECK (metrics_enabled IN (0, 1));
ALTER TABLE instance_settings ADD COLUMN metrics_token_hash BLOB
    CHECK (metrics_token_hash IS NULL OR length(metrics_token_hash) = 32);

-- +goose Down
ALTER TABLE instance_settings DROP COLUMN metrics_token_hash;
ALTER TABLE instance_settings DROP COLUMN metrics_enabled;
