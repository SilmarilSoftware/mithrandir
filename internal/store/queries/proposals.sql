-- Proposal queries. Every query joins tenant_users and filters by @user_id;
-- child rows reach their parent through the composite (id, user_id) keys.

-- name: CreateProposalRun :execrows
-- The run keeps the provider name and model that drafted its proposals, so
-- Settings > Usage can count them by model after the role's model changes:
-- the categorize model the job run @job_run_id last called, or the
-- categorize role's model now when it called none (an earlier run judged
-- its results, or there is no job).
INSERT INTO proposal_runs (id, user_id, library_id, source, provider, model, created_at, updated_at)
SELECT @id, l.user_id, l.id, @source,
    COALESCE(called.provider, p.name, ''), COALESCE(called.model, m.model, ''), @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
LEFT JOIN ai_role_models m ON m.role = 'categorize'
LEFT JOIN ai_providers p ON p.id = m.provider_id
LEFT JOIN (
    SELECT cp.name AS provider, u.model
    FROM ai_usage u
    JOIN ai_providers cp ON cp.id = u.provider_id
    WHERE u.job_run_id = @job_run_id AND u.role = 'categorize'
    ORDER BY u.id DESC LIMIT 1
) called ON TRUE
WHERE l.id = @library_id AND l.user_id = @user_id;

-- name: CreateChatProposalRun :execrows
-- The run of a staged chat draft keeps the provider name and model that
-- wrote the draft.
INSERT INTO proposal_runs (id, user_id, library_id, source, provider, model, created_at, updated_at)
SELECT @id, l.user_id, l.id, 'chat', @provider, @model, @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id;

-- name: CreateAgentProposalRun :execrows
-- The run of a proposal an agent token's MCP client staged keeps the
-- token's name, as its agent and its model.
INSERT INTO proposal_runs (id, user_id, library_id, source, provider, model, agent, created_at, updated_at)
SELECT @id, l.user_id, l.id, 'chat', 'MCP', @agent, @agent, @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id;

-- name: FindStagedProposal :one
-- A staged proposal of the library that a new one would repeat: one adding
-- to the same managed collection, or a new one of the same target titled
-- the same, ignoring case.
SELECT p.id
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
WHERE p.user_id = @user_id AND r.library_id = @library_id AND p.state = 'staged'
    AND (
        (CAST(@output_id AS TEXT) <> '' AND p.output_id = @output_id)
        OR (CAST(@output_id AS TEXT) = '' AND p.output_id IS NULL AND p.target = @target AND p.title = @title COLLATE NOCASE)
    )
ORDER BY p.created_at, p.id
LIMIT 1;

-- name: GetProposalRun :one
SELECT r.*
FROM proposal_runs r
JOIN tenant_users t ON t.id = r.user_id
WHERE r.id = @id AND r.user_id = @user_id;

-- name: ListProposalRuns :many
SELECT r.*
FROM proposal_runs r
JOIN tenant_users t ON t.id = r.user_id
WHERE r.library_id = @library_id AND r.user_id = @user_id
ORDER BY r.created_at DESC, r.id;

-- name: CreateProposal :execrows
INSERT INTO proposals (id, user_id, run_id, type, title, explanation, target, state, created_at, updated_at)
SELECT @id, r.user_id, r.id, @type, @title, @explanation, @target, 'staged', @now, @now
FROM proposal_runs r
JOIN tenant_users t ON t.id = r.user_id
WHERE r.id = @run_id AND r.user_id = @user_id;

-- name: GetProposal :one
SELECT p.*
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
WHERE p.id = @id AND p.user_id = @user_id;

-- name: ListProposals :many
SELECT p.*
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
WHERE p.run_id = @run_id AND p.user_id = @user_id
ORDER BY p.created_at, p.id;

-- name: SetProposalState :execrows
-- A compare-and-swap: it changes the state only if it is still @from_state.
UPDATE proposals SET state = @to_state, updated_at = @now
WHERE proposals.id = @id AND proposals.user_id = @user_id AND proposals.state = @from_state
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = proposals.user_id);

-- name: TouchEditableProposal :execrows
-- Items can change only while a proposal is staged or approved.
UPDATE proposals SET updated_at = @now
WHERE proposals.id = @id AND proposals.user_id = @user_id AND proposals.state IN ('staged', 'approved')
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = proposals.user_id);

-- name: DeleteProposalItems :exec
DELETE FROM proposal_items WHERE proposal_id = @proposal_id AND user_id = @user_id;

-- name: InsertProposalItem :execrows
-- The item must be one of the user's items in the run's library.
INSERT INTO proposal_items (proposal_id, item_id, user_id, position)
SELECT p.id, i.id, p.user_id, @position
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
JOIN library_items i ON i.library_id = r.library_id AND i.user_id = p.user_id
WHERE p.id = @proposal_id AND p.user_id = @user_id AND i.id = @item_id;

-- name: ListProposalItemIDs :many
SELECT pi.proposal_id, pi.item_id
FROM proposal_items pi
JOIN tenant_users t ON t.id = pi.user_id
JOIN proposals p ON p.id = pi.proposal_id AND p.user_id = pi.user_id
WHERE p.run_id = @run_id AND pi.user_id = @user_id
ORDER BY pi.proposal_id, pi.position;

-- name: ListItemIDsOfProposal :many
SELECT pi.item_id
FROM proposal_items pi
JOIN tenant_users t ON t.id = pi.user_id
WHERE pi.proposal_id = @proposal_id AND pi.user_id = @user_id
ORDER BY pi.position;

-- name: SetEditableProposalText :execrows
-- Like TouchEditableProposal, and changes the title or explanation; a NULL
-- one stays as it is.
UPDATE proposals SET title = coalesce(sqlc.narg(title), title),
    explanation = coalesce(sqlc.narg(explanation), explanation), updated_at = @now
WHERE proposals.id = @id AND proposals.user_id = @user_id AND proposals.state IN ('staged', 'approved')
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = proposals.user_id);

-- name: ListLibraryProposals :many
-- A library's proposals, newest first, with their item counts and the
-- title of the managed collection an addition adds to. An empty
-- @state, @target or @run_id matches every value.
SELECT p.*, r.source, r.agent, (SELECT count(*) FROM proposal_items pi WHERE pi.proposal_id = p.id AND pi.user_id = p.user_id) AS item_count,
    CAST(COALESCE(o.title, '') AS TEXT) AS output_title
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
LEFT JOIN managed_outputs o ON o.id = p.output_id AND o.user_id = p.user_id AND o.deleted_at IS NULL
WHERE r.library_id = @library_id AND p.user_id = @user_id
    AND (CAST(@state AS TEXT) = '' OR p.state = @state)
    AND (CAST(@target AS TEXT) = '' OR p.target = @target)
    AND (CAST(@run_id AS TEXT) = '' OR p.run_id = @run_id)
ORDER BY p.created_at DESC, p.id
LIMIT @lim OFFSET @off;

-- name: ListTenantProposals :many
-- Proposals of every live library, newest first, with their library's title and media type,
-- item counts and the title of the managed collection an addition adds to. A collection proposal is listed only on a server Plex
-- last reported the user owns, as CountStagedProposalsByLibrary counts them.
-- An empty @library_id, @state, @target or @run_id matches every value.
SELECT p.*, r.source, r.agent, r.library_id, l.title AS library_title, l.media_type AS library_media_type,
    (SELECT count(*) FROM proposal_items pi WHERE pi.proposal_id = p.id AND pi.user_id = p.user_id) AS item_count,
    CAST(COALESCE(o.title, '') AS TEXT) AS output_title
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
LEFT JOIN managed_outputs o ON o.id = p.output_id AND o.user_id = p.user_id AND o.deleted_at IS NULL
JOIN libraries l ON l.id = r.library_id AND l.user_id = r.user_id
JOIN plex_connections c ON c.id = l.connection_id AND c.user_id = l.user_id
WHERE p.user_id = @user_id AND l.gone_at IS NULL
    AND (p.target = 'playlist' OR c.role = 'owner')
    AND (CAST(@library_id AS TEXT) = '' OR r.library_id = @library_id)
    AND (CAST(@state AS TEXT) = '' OR p.state = @state)
    AND (CAST(@target AS TEXT) = '' OR p.target = @target)
    AND (CAST(@run_id AS TEXT) = '' OR p.run_id = @run_id)
ORDER BY p.created_at DESC, p.id
LIMIT @lim OFFSET @off;

-- name: ListProposalPosters :many
-- The first @per items of each of @ids, for poster stacks. The slice comes
-- last so that sqlc numbers the parameters before it.
SELECT pi.proposal_id, i.id, i.title
FROM proposal_items pi
JOIN tenant_users t ON t.id = pi.user_id
JOIN library_items i ON i.id = pi.item_id AND i.user_id = pi.user_id
WHERE pi.user_id = @user_id AND pi.position < @per AND pi.proposal_id IN (sqlc.slice('ids'))
ORDER BY pi.proposal_id, pi.position;

-- name: ListProposalItemSummaries :many
SELECT i.id, i.title, i.year
FROM proposal_items pi
JOIN tenant_users t ON t.id = pi.user_id
JOIN library_items i ON i.id = pi.item_id AND i.user_id = pi.user_id
WHERE pi.proposal_id = @proposal_id AND pi.user_id = @user_id
ORDER BY pi.position;

-- name: ListLibraryProposalPosters :many
-- The first @per items of each of a library's proposals, for poster stacks.
SELECT pi.proposal_id, i.id, i.title
FROM proposal_items pi
JOIN tenant_users t ON t.id = pi.user_id
JOIN proposals p ON p.id = pi.proposal_id AND p.user_id = pi.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
JOIN library_items i ON i.id = pi.item_id AND i.user_id = pi.user_id
WHERE r.library_id = @library_id AND pi.user_id = @user_id AND pi.position < @per
ORDER BY pi.proposal_id, pi.position;

-- name: ListLibraryProposalItems :many
-- Every proposal of a library with its items, whatever its state, except
-- those that add films to a managed output.
SELECT p.id, p.type, p.title, p.state, p.target, pi.item_id
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
JOIN proposal_items pi ON pi.proposal_id = p.id AND pi.user_id = p.user_id
WHERE r.library_id = @library_id AND p.user_id = @user_id AND p.output_id IS NULL
ORDER BY p.id, pi.position;

-- name: TouchStagedCollectionProposal :execrows
-- Marks a collection proposal of the library changed, only while it is in
-- review. Auto-categorization adds items to such a proposal.
UPDATE proposals SET updated_at = @now
WHERE proposals.id = @id AND proposals.user_id = @user_id AND proposals.state = 'staged' AND proposals.target = 'collection'
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = proposals.user_id)
    AND EXISTS (
        SELECT 1 FROM proposal_runs r
        WHERE r.id = proposals.run_id AND r.user_id = proposals.user_id AND r.library_id = @library_id
    );

-- name: ListProposalItemPlexCollections :many
-- The Plex collections that hold each of a proposal's items, leaving out the
-- collection the proposal's own apply created.
SELECT pi.item_id, c.id AS collection_id, c.title
FROM proposal_items pi
JOIN tenant_users t ON t.id = pi.user_id
JOIN plex_collection_items m ON m.item_id = pi.item_id AND m.user_id = pi.user_id
JOIN plex_collections c ON c.id = m.collection_id AND c.user_id = m.user_id
WHERE pi.proposal_id = @proposal_id AND pi.user_id = @user_id
    AND NOT EXISTS (
        SELECT 1 FROM proposal_apply_results a
        WHERE a.proposal_id = pi.proposal_id AND a.user_id = pi.user_id AND a.rating_key = c.rating_key
    )
ORDER BY pi.position, c.title, c.id;

-- name: ListItemProposals :many
-- The proposals an item is in, newest first, leaving out rejected ones.
SELECT p.id, p.title, p.state
FROM proposal_items pi
JOIN proposals p ON p.id = pi.proposal_id AND p.user_id = pi.user_id
JOIN tenant_users t ON t.id = pi.user_id
WHERE pi.item_id = @item_id AND pi.user_id = @user_id AND p.state <> 'rejected'
ORDER BY p.created_at DESC, p.id;

-- name: UnlinkDeletedProposalDrafts :exec
-- Before a proposal is deleted, the chat drafts staged as it keep a mark
-- instead of the link.
UPDATE chat_proposals SET proposal_id = NULL, proposal_deleted_at = @now, updated_at = @now
WHERE chat_proposals.proposal_id = @proposal_id AND chat_proposals.user_id = @user_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = chat_proposals.user_id);

-- name: DeleteRejectedProposal :execrows
-- Deletes a proposal, only while it is rejected and no managed output
-- points at it; its items go with it.
DELETE FROM proposals
WHERE proposals.id = @id AND proposals.user_id = @user_id AND proposals.state = 'rejected'
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = proposals.user_id)
    AND NOT EXISTS (SELECT 1 FROM managed_outputs m WHERE m.last_proposal_id = proposals.id AND m.user_id = proposals.user_id);

-- name: ListRejectedProposalIDs :many
-- The rejected proposals the Rejected tab lists, as ListTenantProposals
-- does: live libraries, collections only on a server Plex last reported
-- the user owns. One a managed output points at stays, as
-- DeleteRejectedProposal would refuse it. An empty @library_id or @target
-- matches every value.
SELECT p.id
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
JOIN libraries l ON l.id = r.library_id AND l.user_id = r.user_id
JOIN plex_connections c ON c.id = l.connection_id AND c.user_id = l.user_id
WHERE p.user_id = @user_id AND p.state = 'rejected' AND l.gone_at IS NULL
    AND (p.target = 'playlist' OR c.role = 'owner')
    AND (CAST(@library_id AS TEXT) = '' OR r.library_id = @library_id)
    AND (CAST(@target AS TEXT) = '' OR p.target = @target)
    AND NOT EXISTS (SELECT 1 FROM managed_outputs m WHERE m.last_proposal_id = p.id AND m.user_id = p.user_id)
ORDER BY p.id;
