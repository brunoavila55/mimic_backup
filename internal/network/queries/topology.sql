-- name: CountDevicesByIDs :one
SELECT count(*)::int FROM devices WHERE id = ANY($1::bigint[]);

-- name: GetLink :one
SELECT id, device_a_id, interface_a, device_b_id, interface_b, kind, role, capacity_mbps, note, origin, status, reason, created_at, updated_at
FROM links
WHERE id = $1;

-- name: GetLinkByPairAndInterfaces :one
SELECT id, device_a_id, interface_a, device_b_id, interface_b, kind, role, capacity_mbps, note, origin, status, reason, created_at, updated_at
FROM links
WHERE device_a_id = $1 AND device_b_id = $2 AND interface_a = $3 AND interface_b = $4;

-- name: InsertLink :one
INSERT INTO links (
  device_a_id, interface_a, device_b_id, interface_b,
  kind, role, capacity_mbps, note, origin, status, reason
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, device_a_id, interface_a, device_b_id, interface_b, kind, role, capacity_mbps, note, origin, status, reason, created_at, updated_at;

-- name: InsertSuggestedLink :execrows
INSERT INTO links (
  device_a_id, interface_a, device_b_id, interface_b,
  kind, role, capacity_mbps, note, origin, status, reason
) VALUES ($1, $2, $3, $4, 'outro', 'principal', NULL, '', 'deduzida', 'sugerida', $5)
ON CONFLICT (device_a_id, device_b_id, interface_a, interface_b) DO NOTHING;

-- name: UpdateLink :one
UPDATE links
SET
  device_a_id = $2,
  interface_a = $3,
  device_b_id = $4,
  interface_b = $5,
  kind = $6,
  role = $7,
  capacity_mbps = $8,
  note = $9,
  origin = $10,
  status = $11,
  reason = $12,
  updated_at = now()
WHERE id = $1
RETURNING id, device_a_id, interface_a, device_b_id, interface_b, kind, role, capacity_mbps, note, origin, status, reason, created_at, updated_at;

-- name: SetLinkStatus :one
UPDATE links
SET status = $2, updated_at = now()
WHERE id = $1
RETURNING id, device_a_id, interface_a, device_b_id, interface_b, kind, role, capacity_mbps, note, origin, status, reason, created_at, updated_at;

-- name: DeleteLink :execrows
DELETE FROM links WHERE id = $1;

-- name: FindBestLinkForPair :one
SELECT id
FROM links
WHERE device_a_id = $1 AND device_b_id = $2 AND status <> 'rejeitada'
ORDER BY
  CASE status WHEN 'confirmada' THEN 0 ELSE 1 END,
  CASE role WHEN 'principal' THEN 0 WHEN 'agregado' THEN 1 ELSE 2 END,
  id
LIMIT 1;

-- name: ListAllLinksRaw :many
SELECT id, device_a_id, interface_a, device_b_id, interface_b, status
FROM links;

-- name: ListLinksDetailed :many
SELECT
  l.id,
  l.device_a_id,
  da.name AS device_a_name,
  da.role AS device_a_role,
  da.vendor AS device_a_vendor,
  l.interface_a,
  l.device_b_id,
  db.name AS device_b_name,
  db.role AS device_b_role,
  db.vendor AS device_b_vendor,
  l.interface_b,
  l.kind,
  l.role,
  l.capacity_mbps,
  l.note,
  l.origin,
  l.status,
  l.reason,
  l.updated_at
FROM links l
JOIN devices da ON da.id = l.device_a_id
JOIN devices db ON db.id = l.device_b_id
WHERE (
    CASE
      WHEN COALESCE(cardinality(sqlc.arg(statuses)::text[]), 0) > 0 THEN l.status = ANY(sqlc.arg(statuses)::text[])
      ELSE l.status <> 'rejeitada'
    END
  )
  AND (sqlc.narg(device_id)::bigint IS NULL OR l.device_a_id = sqlc.narg(device_id) OR l.device_b_id = sqlc.narg(device_id))
ORDER BY
  CASE l.status WHEN 'confirmada' THEN 0 WHEN 'sugerida' THEN 1 ELSE 2 END,
  lower(da.name),
  lower(db.name),
  l.id;

-- name: GetLinkDetailed :one
SELECT
  l.id,
  l.device_a_id,
  da.name AS device_a_name,
  da.role AS device_a_role,
  da.vendor AS device_a_vendor,
  l.interface_a,
  l.device_b_id,
  db.name AS device_b_name,
  db.role AS device_b_role,
  db.vendor AS device_b_vendor,
  l.interface_b,
  l.kind,
  l.role,
  l.capacity_mbps,
  l.note,
  l.origin,
  l.status,
  l.reason,
  l.updated_at
FROM links l
JOIN devices da ON da.id = l.device_a_id
JOIN devices db ON db.id = l.device_b_id
WHERE l.id = $1;

-- name: NextPathPosition :one
SELECT COALESCE(max(position), -1)::int + 1 FROM paths WHERE kind = $1;

-- name: InsertPath :one
INSERT INTO paths (name, kind, position, note)
VALUES ($1, $2, $3, $4)
RETURNING id, name, kind, position, note, created_at;

-- name: GetPath :one
SELECT id, name, kind, position, note, created_at
FROM paths
WHERE id = $1;

-- name: UpdatePath :one
UPDATE paths
SET name = $2, kind = $3, position = $4, note = $5
WHERE id = $1
RETURNING id, name, kind, position, note, created_at;

-- name: UpdatePathPosition :exec
UPDATE paths SET position = $2 WHERE id = $1;

-- name: DeletePath :execrows
DELETE FROM paths WHERE id = $1;

-- name: DeletePathHops :exec
DELETE FROM path_hops WHERE path_id = $1;

-- name: InsertPathHop :exec
INSERT INTO path_hops (path_id, position, device_id, link_id)
VALUES ($1, $2, $3, $4);

-- name: ListPaths :many
SELECT id, name, kind, position, note, created_at
FROM paths
ORDER BY CASE kind WHEN 'principal' THEN 0 ELSE 1 END, position, id;

-- name: ListAllPathHops :many
SELECT
  ph.path_id,
  ph.position,
  ph.device_id,
  d.name AS device_name,
  d.role AS device_role,
  d.vendor AS device_vendor,
  ph.link_id
FROM path_hops ph
JOIN devices d ON d.id = ph.device_id
ORDER BY ph.path_id, ph.position;

-- name: ListPathHops :many
SELECT
  ph.path_id,
  ph.position,
  ph.device_id,
  d.name AS device_name,
  d.role AS device_role,
  d.vendor AS device_vendor,
  ph.link_id
FROM path_hops ph
JOIN devices d ON d.id = ph.device_id
WHERE ph.path_id = $1
ORDER BY ph.position;

-- name: SyncPathHopsForPair :exec
UPDATE path_hops cur
SET link_id = $3
FROM path_hops nxt
WHERE nxt.path_id = cur.path_id
  AND nxt.position = cur.position + 1
  AND LEAST(cur.device_id, nxt.device_id) = $1
  AND GREATEST(cur.device_id, nxt.device_id) = $2;

-- name: ListDevicesForSuggest :many
SELECT id, name, hostname FROM devices WHERE ai_visible ORDER BY id;

-- name: ListCurrentReleasedInventoryForSuggest :many
WITH current_backups AS (
  SELECT DISTINCT ON (device_id) id, device_id, mcp_liberado
  FROM backups
  WHERE device_id IS NOT NULL
  ORDER BY device_id, version DESC
)
SELECT cb.device_id, ii.kind, ii.name, ii.attributes
FROM current_backups cb
JOIN inventory_items ii ON ii.backup_id = cb.id
WHERE cb.mcp_liberado = true
  AND ii.kind IN ('ip', 'peer_bgp', 'interface')
ORDER BY cb.device_id, ii.id;

-- name: ListSitesBrief :many
SELECT id, name FROM sites ORDER BY lower(name), id;

-- name: ListDevicePositions :many
SELECT device_id, x, y FROM device_positions ORDER BY device_id;

-- name: SetDevicePosition :exec
INSERT INTO device_positions (device_id, x, y) VALUES ($1, $2, $3)
ON CONFLICT (device_id) DO UPDATE SET x = EXCLUDED.x, y = EXCLUDED.y, updated_at = now();

-- name: DeleteDevicePosition :execrows
DELETE FROM device_positions WHERE device_id = $1;

-- name: DeleteAllDevicePositions :execrows
DELETE FROM device_positions;
