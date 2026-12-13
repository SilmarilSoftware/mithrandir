-- Chat debug: an admin's own Debug switch and the snapshots they saved. Each
-- query names the acting user as @admin_id and does nothing unless that user
-- is an active admin.

-- name: AdminGetChatDebugEnabled :many
SELECT s.enabled
FROM chat_debug_settings s
JOIN tenant_users t ON t.id = s.user_id AND t.role = 'admin'
WHERE s.user_id = @admin_id;

-- name: AdminSetChatDebugEnabled :execrows
INSERT INTO chat_debug_settings (user_id, enabled, updated_at)
SELECT t.id, @enabled, @now
FROM tenant_users t
WHERE t.id = @admin_id AND t.role = 'admin'
ON CONFLICT (user_id) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at;

-- name: AdminChatDebugTurns :many
-- The user messages of the admin's conversation up to and including
-- @message_id, oldest first, each with the debug of the turn that answered
-- it when one is still kept, and the conversation's title.
SELECT m.id, m.conversation_id, m.text, d.debug, c.title
FROM chat_messages last
JOIN tenant_users t ON t.id = last.user_id AND t.role = 'admin'
JOIN chat_conversations c ON c.id = last.conversation_id AND c.user_id = last.user_id
JOIN chat_messages m ON m.conversation_id = last.conversation_id AND m.user_id = last.user_id
    AND m.role = 'user' AND m.position <= last.position
LEFT JOIN chat_turn_debug d ON d.message_id = m.id AND d.user_id = m.user_id
WHERE last.id = @message_id AND last.user_id = @admin_id AND last.role = 'user'
ORDER BY m.position;

-- name: AdminInsertChatDebugSnapshot :execrows
INSERT INTO chat_debug_snapshots (id, user_id, conversation_id, message_id, title, turns, snapshot, created_at)
SELECT @id, t.id, @conversation_id, @message_id, @title, @turns, @snapshot, @now
FROM tenant_users t
WHERE t.id = @admin_id AND t.role = 'admin';

-- name: AdminListChatDebugSnapshots :many
-- Newest first, without the snapshots themselves.
SELECT s.id, s.conversation_id, s.message_id, s.title, s.turns, s.created_at
FROM chat_debug_snapshots s
JOIN tenant_users t ON t.id = s.user_id AND t.role = 'admin'
WHERE s.user_id = @admin_id
ORDER BY s.created_at DESC, s.id DESC;

-- name: AdminGetChatDebugSnapshot :one
SELECT s.*
FROM chat_debug_snapshots s
JOIN tenant_users t ON t.id = s.user_id AND t.role = 'admin'
WHERE s.id = @id AND s.user_id = @admin_id;

-- name: AdminDeleteChatDebugSnapshot :execrows
DELETE FROM chat_debug_snapshots
WHERE chat_debug_snapshots.id = @id AND chat_debug_snapshots.user_id = @admin_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = @admin_id AND t.role = 'admin');

-- name: AdminDeleteChatDebugSnapshots :execrows
DELETE FROM chat_debug_snapshots
WHERE chat_debug_snapshots.user_id = @admin_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = @admin_id AND t.role = 'admin');
