-- Usage history for Settings › Usage. Each part records something the app
-- did not keep before, counted on the instance and never sent anywhere:
--
-- user_activity: the UTC hours in which each person used Mithrandir, set by
--   triggers when a session starts or is touched (at most once a minute).
-- usage_counts: hourly counts with no person in them: Plex webhook events,
--   films Mithrandir added to or removed from Plex, and proposals drafted,
--   approved and rejected, by the provider and model that drafted them.
-- chat_proposals.provider and .model: the provider name and model chat
--   used when it wrote the draft.
-- proposal_runs.provider and .model: the provider name and model that
--   drafted the run's proposals: a chat run's from its draft, others the
--   categorize model their job last called (the role's when it called none).
-- ai_usage.failure: why a failed model call failed ('' when it did not).
-- ai_usage.tool_calls: how many tools the reply asked to call.
-- instance_settings.usage_retention_days: how long ai_usage, user_activity
--   and usage_counts rows are kept, pruned hourly; 0 keeps them for good.
--   At least 90 days, so a provider's monthly token cap always reads its
--   whole month. One year until an admin picks otherwise.
--
-- Hours are UTC Unix milliseconds at the start of the hour.

-- +goose Up
ALTER TABLE instance_settings
    ADD COLUMN usage_retention_days INTEGER NOT NULL DEFAULT 365
    CHECK (usage_retention_days = 0 OR usage_retention_days >= 90);

ALTER TABLE ai_usage
    ADD COLUMN failure TEXT NOT NULL DEFAULT ''
    CHECK (failure IN ('', 'timeout', 'cancelled', 'auth', 'unreachable', 'model', 'cap', 'unsupported', 'other'));
ALTER TABLE ai_usage ADD COLUMN tool_calls INTEGER NOT NULL DEFAULT 0 CHECK (tool_calls >= 0);

ALTER TABLE chat_proposals ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_proposals ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE proposal_runs ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE proposal_runs ADD COLUMN model TEXT NOT NULL DEFAULT '';

CREATE TABLE user_activity (
    user_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    hour INTEGER NOT NULL CHECK (hour % 3600000 = 0),
    PRIMARY KEY (user_id, hour)
) STRICT, WITHOUT ROWID;

CREATE TABLE usage_counts (
    hour INTEGER NOT NULL CHECK (hour % 3600000 = 0),
    kind TEXT NOT NULL CHECK (kind IN (
        'plex_webhook', 'plex_added', 'plex_removed',
        'proposal_drafted', 'proposal_approved', 'proposal_rejected'
    )),
    provider TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    n INTEGER NOT NULL CHECK (n > 0),
    PRIMARY KEY (hour, kind, provider, model)
) STRICT, WITHOUT ROWID;

-- +goose StatementBegin
CREATE TRIGGER user_activity_session_started AFTER INSERT ON auth_sessions
BEGIN
    INSERT INTO user_activity (user_id, hour)
    VALUES (NEW.user_id, NEW.last_seen_at - NEW.last_seen_at % 3600000)
    ON CONFLICT DO NOTHING;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER user_activity_session_seen AFTER UPDATE OF last_seen_at ON auth_sessions
BEGIN
    INSERT INTO user_activity (user_id, hour)
    VALUES (NEW.user_id, NEW.last_seen_at - NEW.last_seen_at % 3600000)
    ON CONFLICT DO NOTHING;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER usage_counts_plex_webhook AFTER UPDATE OF last_event_at ON plex_webhook
WHEN NEW.last_event_at IS NOT NULL
BEGIN
    INSERT INTO usage_counts (hour, kind, n)
    VALUES (NEW.last_event_at - NEW.last_event_at % 3600000, 'plex_webhook', 1)
    ON CONFLICT (hour, kind, provider, model) DO UPDATE SET n = n + 1;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER usage_counts_proposal_drafted AFTER INSERT ON proposals
BEGIN
    INSERT INTO usage_counts (hour, kind, provider, model, n)
    SELECT NEW.created_at - NEW.created_at % 3600000, 'proposal_drafted', r.provider, r.model, 1
    FROM proposal_runs r WHERE r.id = NEW.run_id
    ON CONFLICT (hour, kind, provider, model) DO UPDATE SET n = n + 1;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER usage_counts_proposal_decided AFTER UPDATE OF state ON proposals
WHEN OLD.state IN ('staged', 'approved', 'rejected') AND NEW.state IN ('approved', 'rejected')
    AND NEW.state <> OLD.state
BEGIN
    INSERT INTO usage_counts (hour, kind, provider, model, n)
    SELECT NEW.updated_at - NEW.updated_at % 3600000, 'proposal_' || NEW.state, r.provider, r.model, 1
    FROM proposal_runs r WHERE r.id = NEW.run_id
    ON CONFLICT (hour, kind, provider, model) DO UPDATE SET n = n + 1;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER usage_counts_proposal_decided;
DROP TRIGGER usage_counts_proposal_drafted;
DROP TRIGGER usage_counts_plex_webhook;
DROP TRIGGER user_activity_session_seen;
DROP TRIGGER user_activity_session_started;
DROP TABLE usage_counts;
DROP TABLE user_activity;
ALTER TABLE proposal_runs DROP COLUMN model;
ALTER TABLE proposal_runs DROP COLUMN provider;
ALTER TABLE chat_proposals DROP COLUMN model;
ALTER TABLE chat_proposals DROP COLUMN provider;
ALTER TABLE ai_usage DROP COLUMN tool_calls;
ALTER TABLE ai_usage DROP COLUMN failure;
ALTER TABLE instance_settings DROP COLUMN usage_retention_days;
