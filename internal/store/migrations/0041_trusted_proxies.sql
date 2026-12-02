-- The reverse proxies whose X-Forwarded-For names the client, set in
-- Settings > Network (ADR 0022). trusted_proxies is a JSON array of IP
-- addresses and CIDRs, in the form the app stored them. An empty array
-- trusts no proxy. MITHRANDIR_SERVER_TRUSTED_PROXIES, when set, overrides
-- it.

-- +goose Up
ALTER TABLE instance_settings ADD COLUMN trusted_proxies TEXT NOT NULL DEFAULT '[]'
    CHECK (json_valid(trusted_proxies) AND json_type(trusted_proxies) = 'array');

-- +goose Down
ALTER TABLE instance_settings DROP COLUMN trusted_proxies;
