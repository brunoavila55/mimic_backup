-- name: AssistantSettings :one
SELECT s.*, u.name AS updated_by_name FROM assistant_settings s JOIN users u ON u.id = s.updated_by;

-- name: SaveAssistantSettings :exec
INSERT INTO assistant_settings (api_key_encrypted, model, updated_by) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET api_key_encrypted = excluded.api_key_encrypted, model = excluded.model,
  updated_by = excluded.updated_by, updated_at = now();

-- name: DeleteAssistantSettings :execrows
DELETE FROM assistant_settings;

-- name: AssistantUnreadable :one
-- Devices whose configuration the chat cannot read: no backup, or waiting for release.
SELECT count(*) FROM mcp_devices WHERE backup_id IS NULL;
