-- name: AssistantUnreadable :one
-- Devices whose configuration the chat cannot read: no backup, or waiting for release.
SELECT count(*) FROM mcp_devices WHERE backup_id IS NULL;
