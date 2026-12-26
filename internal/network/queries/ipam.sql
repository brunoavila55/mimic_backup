-- name: IpamBackups :many
SELECT d.id AS device_id, d.name, d.role, b.id AS backup_id, b.mcp_liberado, md5(b.masked_text)::text AS hash
FROM devices d
JOIN LATERAL (SELECT id, mcp_liberado, masked_text FROM backups WHERE device_id = d.id ORDER BY version DESC LIMIT 1) b ON true
ORDER BY d.id;

-- name: IpamText :one
SELECT masked_text FROM backups WHERE id = $1;

-- name: IpamNetworks :many
SELECT id, prefix, name FROM ipam_networks ORDER BY prefix;

-- name: IpamAddNetwork :one
INSERT INTO ipam_networks (prefix, name, created_by) VALUES ($1, $2, $3) RETURNING id;

-- name: IpamDeleteNetwork :one
DELETE FROM ipam_networks WHERE id = $1 RETURNING prefix;

-- name: IpamReservations :many
SELECT r.id, r.prefix, r.name, r.created_at, u.name AS created_by_name
FROM ipam_reservations r JOIN users u ON u.id = r.created_by ORDER BY r.prefix;

-- name: IpamAddReservation :one
INSERT INTO ipam_reservations (prefix, name, created_by) VALUES ($1, $2, $3) RETURNING id;

-- name: IpamDeleteReservation :one
DELETE FROM ipam_reservations WHERE id = $1 RETURNING prefix;

-- name: IpamLabels :many
SELECT prefix, name, origin FROM ipam_labels;

-- name: IpamSetLabel :exec
INSERT INTO ipam_labels (prefix, name, origin) VALUES ($1, $2, 'usuario')
ON CONFLICT (prefix) DO UPDATE SET name = excluded.name, origin = 'usuario', updated_at = now();

-- name: IpamDeleteLabel :exec
DELETE FROM ipam_labels WHERE prefix = $1;

-- name: IpamSuggestLabel :execrows
INSERT INTO ipam_labels (prefix, name, origin) VALUES ($1, $2, 'llm') ON CONFLICT DO NOTHING;

-- name: LLMSettings :one
SELECT provider, base_url, account_id, model, key_encrypted FROM llm_settings;

-- name: SaveLLMSettings :exec
INSERT INTO llm_settings (provider, base_url, account_id, model, key_encrypted) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (only_row) DO UPDATE SET provider = excluded.provider, base_url = excluded.base_url,
  account_id = excluded.account_id, model = excluded.model, key_encrypted = excluded.key_encrypted, updated_at = now();

-- name: DeleteLLMSettings :exec
DELETE FROM llm_settings;

-- name: AskDevices :many
-- original_id is the file as collected, which the person downloads through Mimic itself.
SELECT d.id, d.name, d.hostname, coalesce(b.mcp_liberado, false)::boolean AS released, coalesce(o.id, 0)::bigint AS original_id, coalesce(o.created_at, 'epoch')::timestamptz AS collected_at
FROM devices d
LEFT JOIN LATERAL (SELECT mcp_liberado FROM backups WHERE device_id = d.id ORDER BY version DESC LIMIT 1) b ON true
LEFT JOIN LATERAL (SELECT id, created_at FROM public.node_backups
  WHERE node_id = d.node_id AND status = 'success' AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 1) o ON true
ORDER BY d.name;
