-- Mimic's nodes and SSH backups, read from the schema "public". They are never written here.

-- name: DetachDeletedNodes :exec
-- The device stays on the map, with its links, as one added by hand.
UPDATE devices d SET node_id = NULL FROM public.nodes n WHERE n.id = d.node_id AND n.deleted_at IS NOT NULL;

-- name: NodesWithoutDevice :many
SELECT n.id, n.name, n.vendor, COALESCE(n."group", '')::text AS site, n.ai_visible
FROM public.nodes n
WHERE n.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM devices d WHERE d.node_id = n.id)
ORDER BY n.id;

-- name: AdoptDevice :execrows
-- A device already on the map with the same name is the same equipment. The form of the node has the last word about the AI.
UPDATE devices SET node_id = sqlc.arg(node_id)::bigint, node_name = sqlc.arg(name)::text,
  ai_visible = sqlc.arg(ai_visible)::boolean, updated_at = now()
WHERE node_id IS NULL AND lower(devices.name) = lower(sqlc.arg(name)::text);

-- name: EnsureSite :one
INSERT INTO sites (name) VALUES ($1) ON CONFLICT (lower(name)) DO UPDATE SET name = sites.name RETURNING id;

-- name: CreateNodeDevice :execrows
INSERT INTO devices (name, vendor, role, site_id, node_id, node_name, ai_visible)
VALUES ($1, $2, $3, $4, sqlc.arg(node_id)::bigint, sqlc.arg(node_name), sqlc.arg(ai_visible)) ON CONFLICT (lower(name)) DO NOTHING;

-- name: FollowNodeNames :exec
-- Renaming the node renames the device, unless the name is taken. A name edited on the map is kept.
UPDATE devices d SET name = n.name, node_name = n.name, updated_at = now()
FROM public.nodes n
WHERE n.id = d.node_id AND n.name <> d.node_name
  AND NOT EXISTS (SELECT 1 FROM devices o WHERE o.id <> d.id AND lower(o.name) = lower(n.name));

-- name: FollowNodeFacts :exec
UPDATE devices d SET
  model = COALESCE(NULLIF(n.device_model, ''), d.model),
  os_version = COALESCE(NULLIF(n.os_version, ''), d.os_version),
  serial = COALESCE(NULLIF(n.serial, ''), d.serial), updated_at = now()
FROM public.nodes n
WHERE n.id = d.node_id AND (
  COALESCE(n.device_model, '') NOT IN ('', d.model) OR COALESCE(n.os_version, '') NOT IN ('', d.os_version)
  OR COALESCE(n.serial, '') NOT IN ('', d.serial));

-- name: PendingNodeBackups :many
-- Only the newest successful capture matters to the AI. Older ones stay in Mimic's own history.
SELECT d.id AS device_id, d.name, n.vendor, b.id AS node_backup_id
FROM devices d JOIN public.nodes n ON n.id = d.node_id
JOIN LATERAL (
  SELECT nb.id FROM public.node_backups nb
  WHERE nb.node_id = n.id AND nb.status = 'success' AND nb.deleted_at IS NULL ORDER BY nb.id DESC LIMIT 1
) b ON true
WHERE b.id > d.node_backup_id ORDER BY d.id;

-- name: NodeBackupConfig :one
SELECT config FROM public.node_backups WHERE id = $1;

-- name: MarkNodeBackup :exec
UPDATE devices SET node_backup_id = $2 WHERE id = $1;

-- name: ListCollections :many
-- How Mimic collects each device by SSH. Only for the screens: the AI does not need it.
SELECT d.id AS device_id, n.id AS node_id, COALESCE(n.ip, '')::text AS ip, COALESCE(n.port, 22)::int AS port,
  COALESCE(n.enabled, false)::boolean AS enabled, COALESCE(n.last_status, 'never')::text AS last_status, COALESCE(n.last_error, '')::text AS last_error,
  n.last_backup_at, n.next_backup_at, n.alert_snooze_until, COALESCE(n.tags, '')::text AS tags,
  c.created_at AS changed_at, COALESCE(c.diff_additions, 0)::int AS additions, COALESCE(c.diff_deletions, 0)::int AS deletions
FROM devices d JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
LEFT JOIN LATERAL (SELECT nb.created_at, nb.diff_additions, nb.diff_deletions FROM public.node_backups nb
  WHERE nb.node_id = n.id AND nb.status = 'success' AND nb.deleted_at IS NULL AND (nb.diff_additions > 0 OR nb.diff_deletions > 0)
  ORDER BY nb.id DESC LIMIT 1) c ON true
WHERE sqlc.narg(device_id)::bigint IS NULL OR d.id = sqlc.narg(device_id);
