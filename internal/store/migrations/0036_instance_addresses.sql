-- instance_addresses are the origins Mithrandir is reached at, such as
-- https://mithrandir.example.com (ADR 0022). Claiming the instance stores
-- the first. Unsafe requests must come from one of them, and the scheme of
-- the one a request's Host matches picks the cookie names and HSTS.
-- Timestamps are UTC Unix milliseconds.

-- +goose Up
CREATE TABLE instance_addresses (
    origin TEXT PRIMARY KEY CHECK (length(origin) > 0),
    created_at INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE instance_addresses;
