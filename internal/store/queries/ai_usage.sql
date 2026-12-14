-- AI usage queries. Model calls run in jobs with no signed-in user, so
-- recording and the cap check are instance-level; reading usage back is for
-- admins only.

-- name: RecordAIUsage :exec
INSERT INTO ai_usage (provider_id, role, model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, latency_ms, ok, failure, tool_calls, created_at, job_run_id)
VALUES (@provider_id, @role, @model, @input_tokens, @output_tokens, @cache_read_tokens, @cache_write_tokens, @latency_ms, @ok, @failure, @tool_calls, @created_at, @job_run_id);

-- name: AIProviderTokenBudget :one
-- The provider's cap and the tokens it used since @since.
SELECT p.monthly_token_cap,
       CAST(COALESCE((SELECT SUM(u.input_tokens + u.output_tokens) FROM ai_usage u
                      WHERE u.provider_id = p.id AND u.created_at >= @since), 0) AS INTEGER) AS used_tokens
FROM ai_providers p
WHERE p.id = @provider_id;

-- name: AIRoleProvider :one
-- The provider and model picked for a role, for the jobs that call it.
SELECT sqlc.embed(p), r.model
FROM ai_role_models r
JOIN ai_providers p ON p.id = r.provider_id
WHERE r.role = @role;

-- name: AdminAIUsageByProvider :many
SELECT p.id AS provider_id, p.name AS provider_name, p.monthly_token_cap,
       CAST(COUNT(u.id) AS INTEGER) AS calls,
       CAST(COALESCE(SUM(1 - u.ok), 0) AS INTEGER) AS failed_calls,
       CAST(COALESCE(SUM(u.input_tokens), 0) AS INTEGER) AS input_tokens,
       CAST(COALESCE(SUM(u.output_tokens), 0) AS INTEGER) AS output_tokens,
       CAST(COALESCE(SUM(u.cache_read_tokens), 0) AS INTEGER) AS cache_read_tokens,
       CAST(COALESCE(SUM(u.cache_write_tokens), 0) AS INTEGER) AS cache_write_tokens,
       CAST(COALESCE(SUM(u.latency_ms), 0) AS INTEGER) AS latency_ms
FROM ai_providers p
LEFT JOIN ai_usage u ON u.provider_id = p.id AND u.created_at >= @since AND u.created_at < @until
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY p.id
ORDER BY p.name, p.id;

-- name: TenantLastJobRunAIUsage :one
-- The user's latest finished job of a type and payload, with the calls of
-- @role its last attempt made. An earlier attempt's calls carry the run too,
-- so they are left out by the time the last one started.
SELECT j.id, j.status, j.finished_at,
       CAST(COUNT(u.id) AS INTEGER) AS calls,
       CAST(COALESCE(SUM(u.input_tokens), 0) AS INTEGER) AS input_tokens,
       CAST(COALESCE(SUM(u.output_tokens), 0) AS INTEGER) AS output_tokens,
       CAST(COALESCE(SUM(u.cache_read_tokens), 0) AS INTEGER) AS cache_read_tokens,
       CAST(COALESCE(SUM(u.cache_write_tokens), 0) AS INTEGER) AS cache_write_tokens
FROM job_runs j
JOIN tenant_users t ON t.id = j.user_id
LEFT JOIN ai_usage u ON u.job_run_id = j.id AND u.role = @role AND u.created_at >= j.started_at
WHERE j.user_id = @user_id AND j.type = @type AND j.payload = @payload AND j.finished_at IS NOT NULL
GROUP BY j.id
ORDER BY j.finished_at DESC, j.id DESC
LIMIT 1;
