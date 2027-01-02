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
-- A name typed by a person is never replaced.
INSERT INTO ipam_labels (prefix, name, origin) VALUES ($1, $2, 'ia') ON CONFLICT (prefix) DO UPDATE SET name = excluded.name, updated_at = now() WHERE ipam_labels.origin = 'ia';

-- name: IpamUnreadable :one
-- Devices whose configuration the AI cannot read: no backup, waiting for release
-- or hidden from it. An address may be in use there.
SELECT count(*) FROM devices d LEFT JOIN mcp_devices m ON m.id = d.id WHERE m.backup_id IS NULL;

-- name: AskDevices :many
-- original_id is the file as collected, which the person downloads through Mimic itself.
SELECT d.id, d.name, d.hostname, coalesce(o.id, 0)::bigint AS original_id, coalesce(o.created_at, 'epoch')::timestamptz AS collected_at
FROM devices d
LEFT JOIN LATERAL (SELECT id, created_at FROM public.node_backups
  WHERE node_id = d.node_id AND status = 'success' AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 1) o ON true
ORDER BY d.name;
