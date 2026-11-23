-- Background jobs: goqite's queue table, copied from goqite v0.4.0's
-- schema_sqlite.sql, plus job_runs, which keeps each job's history, progress
-- and error for the UI. goqite owns its table and writes its own timestamps
-- (RFC 3339 text, wall clock); job_runs follows Mithrandir's conventions.
--
-- A job run's goqite message carries only the run's ID. The run row is the
-- record people see; the message is the delivery mechanism and is deleted
-- when the run finishes.

-- +goose Up
CREATE TABLE goqite (
    id TEXT PRIMARY KEY DEFAULT ('m_' || lower(hex(randomblob(16)))),
    created TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ')),
    updated TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ')),
    queue TEXT NOT NULL,
    body BLOB NOT NULL,
    timeout TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ')),
    received INTEGER NOT NULL DEFAULT 0,
    priority INTEGER NOT NULL DEFAULT 0
) STRICT;

-- +goose StatementBegin
CREATE TRIGGER goqite_updated_timestamp AFTER UPDATE ON goqite BEGIN
    UPDATE goqite SET updated = strftime('%Y-%m-%dT%H:%M:%fZ') WHERE id = old.id;
END;
-- +goose StatementEnd

CREATE INDEX goqite_queue_priority_created_idx ON goqite (queue, priority DESC, created);

-- user_id is the owner; NULL means an instance job that no user owns.
CREATE TABLE job_runs (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT REFERENCES users (id) ON DELETE CASCADE,
    type TEXT NOT NULL CHECK (type <> ''),
    status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    message_id TEXT NOT NULL UNIQUE CHECK (message_id <> ''),
    payload BLOB NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    progress_done INTEGER NOT NULL DEFAULT 0 CHECK (progress_done >= 0),
    progress_total INTEGER NOT NULL DEFAULT 0 CHECK (progress_total >= 0),
    error TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    started_at INTEGER,
    finished_at INTEGER,
    UNIQUE (id, user_id),
    CHECK ((status IN ('succeeded', 'failed')) = (finished_at IS NOT NULL))
) STRICT;
CREATE INDEX idx_job_runs_user ON job_runs (user_id, created_at);
CREATE INDEX idx_job_runs_status ON job_runs (status);

-- +goose Down
DROP TABLE job_runs;
DROP TABLE goqite;
