-- Chat queries. Every query joins tenant_users and filters by @user_id;
-- child rows reach their parent through the composite (id, user_id) keys.

-- name: CreateChatConversation :execrows
-- A seed item, when given, must be one of the user's live items in the
-- library, and a seed output one of the user's live managed outputs in it.
INSERT INTO chat_conversations (id, user_id, library_id, title, seed_item_id, seed_output_id, created_at, updated_at)
SELECT @id, l.user_id, l.id, @title, sqlc.narg(seed_item_id), sqlc.narg(seed_output_id), @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id
    AND (sqlc.narg(seed_item_id) IS NULL OR EXISTS (
        SELECT 1 FROM library_items i
        WHERE i.id = sqlc.narg(seed_item_id) AND i.library_id = l.id AND i.user_id = l.user_id AND i.deleted_at IS NULL
    ))
    AND (sqlc.narg(seed_output_id) IS NULL OR EXISTS (
        SELECT 1 FROM managed_outputs m
        WHERE m.id = sqlc.narg(seed_output_id) AND m.library_id = l.id AND m.user_id = l.user_id AND m.deleted_at IS NULL
    ));

-- name: GetChatConversation :one
SELECT c.*
FROM chat_conversations c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.id = @id AND c.user_id = @user_id;

-- name: ListChatConversations :many
SELECT c.*
FROM chat_conversations c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.library_id = @library_id AND c.user_id = @user_id
ORDER BY c.updated_at DESC, c.created_at DESC, c.id
LIMIT @lim OFFSET @off;

-- name: ListChatConversationsOnConnections :many
-- The user's conversations in any library on @connection_ids, with each
-- library's title, most recently updated first. @connection_ids is a JSON
-- array: sqlc.slice breaks the numbered LIMIT and OFFSET parameters after it.
SELECT c.*, l.title AS library_title
FROM chat_conversations c
JOIN libraries l ON l.id = c.library_id AND l.user_id = c.user_id
JOIN tenant_users t ON t.id = c.user_id
WHERE c.user_id = @user_id AND l.connection_id IN (SELECT value FROM json_each(@connection_ids))
ORDER BY c.updated_at DESC, c.created_at DESC, c.id
LIMIT @lim OFFSET @off;

-- name: DeleteChatConversation :execrows
DELETE FROM chat_conversations
WHERE chat_conversations.id = @id AND chat_conversations.user_id = @user_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = chat_conversations.user_id);

-- name: AppendChatMessage :one
-- The message goes after the conversation's last one, and the conversation
-- counts as updated.
INSERT INTO chat_messages (
    id, user_id, conversation_id, position, role, text, tool_calls, tool_results,
    input_tokens, output_tokens, chat_provider_id, chat_model, chat_model_name, created_at
)
SELECT @id, c.user_id, c.id,
    COALESCE((SELECT MAX(m.position) + 1 FROM chat_messages m WHERE m.conversation_id = c.id), 0),
    @role, @text, @tool_calls, @tool_results, @input_tokens, @output_tokens,
    @chat_provider_id, @chat_model, @chat_model_name, @now
FROM chat_conversations c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.id = @conversation_id AND c.user_id = @user_id
RETURNING position;

-- name: TouchChatConversation :exec
UPDATE chat_conversations SET updated_at = @now
WHERE chat_conversations.id = @id AND chat_conversations.user_id = @user_id;

-- name: ListChatMessages :many
SELECT m.*
FROM chat_messages m
JOIN tenant_users t ON t.id = m.user_id
WHERE m.conversation_id = @conversation_id AND m.user_id = @user_id
ORDER BY m.position;

-- name: DeleteChatMessagesAfter :execrows
-- Deletes the conversation's messages after @position, with their drafts.
DELETE FROM chat_messages
WHERE chat_messages.conversation_id = @conversation_id AND chat_messages.user_id = @user_id
    AND chat_messages.position > @position
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = chat_messages.user_id);

-- name: CreateChatProposal :execrows
-- The message must be in the same conversation. The draft keeps the
-- provider name and model that wrote it, so the proposal staged from it
-- counts for that model in Settings > Usage: the chat model the job run
-- @job_run_id last called, or the chat role's model now when it called
-- none.
INSERT INTO chat_proposals (id, user_id, conversation_id, message_id, draft, provider, model, created_at, updated_at)
SELECT @id, m.user_id, m.conversation_id, m.id, @draft,
    COALESCE(called.provider, p.name, ''), COALESCE(called.model, r.model, ''), @now, @now
FROM chat_messages m
JOIN tenant_users t ON t.id = m.user_id
LEFT JOIN ai_role_models r ON r.role = 'chat'
LEFT JOIN ai_providers p ON p.id = r.provider_id
LEFT JOIN (
    SELECT cp.name AS provider, u.model
    FROM ai_usage u
    JOIN ai_providers cp ON cp.id = u.provider_id
    WHERE u.job_run_id = @job_run_id AND u.role = 'chat'
    ORDER BY u.id DESC LIMIT 1
) called ON TRUE
WHERE m.id = @message_id AND m.conversation_id = @conversation_id AND m.user_id = @user_id;

-- name: ListChatProposals :many
SELECT p.*
FROM chat_proposals p
JOIN tenant_users t ON t.id = p.user_id
WHERE p.conversation_id = @conversation_id AND p.user_id = @user_id
ORDER BY p.created_at, p.id;

-- name: SaveChatAliases :execrows
UPDATE chat_conversations SET item_aliases = @item_aliases
WHERE chat_conversations.id = @id AND chat_conversations.user_id = @user_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = chat_conversations.user_id);

-- name: SaveChatTurnDebug :execrows
-- The message must be one of the user's, in the given conversation. Saving
-- a turn again replaces it.
INSERT INTO chat_turn_debug (message_id, user_id, conversation_id, debug, created_at)
SELECT m.id, m.user_id, m.conversation_id, @debug, @now
FROM chat_messages m
JOIN tenant_users t ON t.id = m.user_id
WHERE m.id = @message_id AND m.conversation_id = @conversation_id AND m.user_id = @user_id
ON CONFLICT (message_id) DO UPDATE SET debug = excluded.debug, created_at = excluded.created_at;

-- name: PruneChatTurnDebug :exec
-- Keeps the user's @keep most recent turns.
DELETE FROM chat_turn_debug
WHERE chat_turn_debug.user_id = @user_id AND chat_turn_debug.message_id NOT IN (
    SELECT d.message_id FROM chat_turn_debug d
    WHERE d.user_id = @user_id
    ORDER BY d.created_at DESC, d.message_id DESC
    LIMIT @keep
);

-- name: TitleChatConversation :execrows
-- Only an untitled conversation takes a title.
UPDATE chat_conversations SET title = @title
WHERE chat_conversations.id = @id AND chat_conversations.user_id = @user_id AND chat_conversations.title = ''
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = chat_conversations.user_id);

-- name: GetChatProposal :one
-- A draft with its conversation's library.
SELECT p.*, c.library_id
FROM chat_proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN chat_conversations c ON c.id = p.conversation_id AND c.user_id = p.user_id
WHERE p.id = @id AND p.user_id = @user_id;

-- name: LinkChatProposal :execrows
-- Links a draft to the proposal staged from it, only if it has none yet.
UPDATE chat_proposals SET proposal_id = @proposal_id, proposal_deleted_at = NULL, updated_at = @now
WHERE chat_proposals.id = @id AND chat_proposals.user_id = @user_id AND chat_proposals.proposal_id IS NULL
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = chat_proposals.user_id);
