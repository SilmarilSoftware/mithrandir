-- proposal_runs.agent: the name of the agent token whose MCP client staged
-- the run's proposal, or '' for auto-categorize and chat. Such a run's
-- source is 'chat' (drafted on request, never merged into by categorize),
-- its provider 'MCP' and its model the token's name, so Settings > Usage
-- counts its proposals apart. The name is copied, not referenced, so a
-- proposal still says who drafted it after the token is revoked.

-- +goose Up
ALTER TABLE proposal_runs ADD COLUMN agent TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE proposal_runs DROP COLUMN agent;
