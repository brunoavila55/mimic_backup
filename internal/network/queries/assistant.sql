-- name: AssistantUnreadable :one
-- Devices whose configuration the chat cannot read: no backup, waiting for release
-- or hidden from the AI. An address may be in use there.
SELECT count(*) FROM devices d LEFT JOIN mcp_devices m ON m.id = d.id WHERE m.backup_id IS NULL;
