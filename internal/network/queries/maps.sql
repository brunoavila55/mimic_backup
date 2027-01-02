-- name: ListDrawnMaps :many
SELECT m.id, m.name, (SELECT count(*) FROM map_nodes n WHERE n.map_id = m.id)::int AS devices
FROM drawn_maps m ORDER BY m.id;

-- name: GetDrawnMap :one
SELECT * FROM drawn_maps WHERE id = $1;

-- name: InsertDrawnMap :one
INSERT INTO drawn_maps (name) VALUES ($1) RETURNING *;

-- name: RenameDrawnMap :execrows
UPDATE drawn_maps SET name = $2 WHERE id = $1;

-- name: DeleteDrawnMap :execrows
DELETE FROM drawn_maps WHERE id = $1;

-- name: MapNodes :many
SELECT m.device_id, m.x, m.y, m.shape, m.root, d.name, d.role, d.ping, d.node_id,
  coalesce(nullif(d.ping_address, ''), n.ip, '')::text AS address,
  lower(coalesce(n.vendor, ''))::text AS node_vendor,
  coalesce(p.state, '')::text AS state, p.latency_ms, p.since, p.checked_at
FROM map_nodes m
JOIN devices d ON d.id = m.device_id
LEFT JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
LEFT JOIN device_ping p ON p.device_id = d.id
WHERE m.map_id = $1
ORDER BY m.device_id;

-- name: MapLinks :many
-- Every confirmed link between devices of the map, drawn or not.
SELECT l.id, l.device_a_id, l.interface_a, l.device_b_id, l.interface_b, l.kind, l.role, l.capacity_mbps, l.note,
  (m.link_id IS NOT NULL)::boolean AS drawn, sa.seen_at AS seen_by_a, sb.seen_at AS seen_by_b,
  coalesce(m.traffic, true)::boolean AS traffic, coalesce(m.numbers, false)::boolean AS numbers,
  pa.in_bps AS a_in, pa.out_bps AS a_out, coalesce(pa.speed_mbps, 0)::bigint AS a_speed,
  pb.in_bps AS b_in, pb.out_bps AS b_out, coalesce(pb.speed_mbps, 0)::bigint AS b_speed
FROM links l
JOIN map_nodes a ON a.map_id = sqlc.arg(map_id) AND a.device_id = l.device_a_id
JOIN map_nodes b ON b.map_id = sqlc.arg(map_id) AND b.device_id = l.device_b_id
LEFT JOIN map_lines m ON m.map_id = sqlc.arg(map_id) AND m.link_id = l.id
LEFT JOIN link_sightings sa ON sa.link_id = l.id AND sa.device_id = l.device_a_id
LEFT JOIN link_sightings sb ON sb.link_id = l.id AND sb.device_id = l.device_b_id
LEFT JOIN LATERAL (SELECT * FROM device_ports p WHERE p.device_id = l.device_a_id AND lower(p.name) = lower(trim(l.interface_a))
  AND p.read_at > now() - interval '5 minutes' ORDER BY p.name LIMIT 1) pa ON true
LEFT JOIN LATERAL (SELECT * FROM device_ports p WHERE p.device_id = l.device_b_id AND lower(p.name) = lower(trim(l.interface_b))
  AND p.read_at > now() - interval '5 minutes' ORDER BY p.name LIMIT 1) pb ON true
WHERE l.status = 'confirmada'
ORDER BY l.id;

-- name: UpsertMapNode :one
-- The result tells whether the device is new on the map. Without a shape or root, the old ones stay.
INSERT INTO map_nodes (map_id, device_id, x, y, shape, root)
VALUES (sqlc.arg(map_id), sqlc.arg(device_id), sqlc.arg(x), sqlc.arg(y), coalesce(sqlc.narg(shape)::text, 'retangulo'), coalesce(sqlc.narg(root)::boolean, false))
ON CONFLICT (map_id, device_id) DO UPDATE SET x = EXCLUDED.x, y = EXCLUDED.y,
  shape = coalesce(sqlc.narg(shape)::text, map_nodes.shape), root = coalesce(sqlc.narg(root)::boolean, map_nodes.root)
RETURNING (xmax = 0)::boolean AS created;

-- name: DrawKnownLinks :exec
-- Draws the confirmed links between the new devices and the ones already on the map.
INSERT INTO map_lines (map_id, link_id)
SELECT sqlc.arg(map_id), l.id FROM links l
WHERE l.status = 'confirmada'
  AND (l.device_a_id = ANY(sqlc.arg(added)::bigint[]) OR l.device_b_id = ANY(sqlc.arg(added)::bigint[]))
  AND EXISTS (SELECT 1 FROM map_nodes n WHERE n.map_id = sqlc.arg(map_id) AND n.device_id = l.device_a_id)
  AND EXISTS (SELECT 1 FROM map_nodes n WHERE n.map_id = sqlc.arg(map_id) AND n.device_id = l.device_b_id)
ON CONFLICT DO NOTHING;

-- name: DeleteMapNode :execrows
DELETE FROM map_nodes WHERE map_id = $1 AND device_id = $2;

-- name: EraseLinesOf :exec
DELETE FROM map_lines m USING links l
WHERE m.map_id = sqlc.arg(map_id) AND l.id = m.link_id AND (l.device_a_id = sqlc.arg(device) OR l.device_b_id = sqlc.arg(device));

-- name: DrawLink :execrows
-- Nothing happens when one of the ends is not on the map.
INSERT INTO map_lines (map_id, link_id)
SELECT a.map_id, l.id FROM links l
JOIN map_nodes a ON a.map_id = sqlc.arg(map_id) AND a.device_id = l.device_a_id
JOIN map_nodes b ON b.map_id = sqlc.arg(map_id) AND b.device_id = l.device_b_id
WHERE l.id = sqlc.arg(link_id) AND l.status = 'confirmada'
ON CONFLICT (map_id, link_id) DO UPDATE SET link_id = EXCLUDED.link_id;

-- name: SetLineOptions :execrows
UPDATE map_lines SET traffic = coalesce(sqlc.narg(traffic)::boolean, traffic), numbers = coalesce(sqlc.narg(numbers)::boolean, numbers)
WHERE map_id = sqlc.arg(map_id) AND link_id = sqlc.arg(link_id);

-- name: EraseLink :execrows
DELETE FROM map_lines WHERE map_id = $1 AND link_id = $2;

-- name: ListTVLinks :many
SELECT id, name, created_at, last_seen_at FROM tv_links WHERE map_id = $1 ORDER BY id;

-- name: InsertTVLink :one
INSERT INTO tv_links (map_id, name, token_hash) VALUES ($1, $2, $3) RETURNING id;

-- name: DeleteTVLink :one
DELETE FROM tv_links WHERE id = $1 AND map_id = $2 RETURNING name;

-- name: OpenTVLink :one
-- last_seen_at moves once a minute, not at every refresh of the TV.
WITH seen AS (
  UPDATE tv_links u SET last_seen_at = now()
  WHERE u.token_hash = $1 AND (u.last_seen_at IS NULL OR u.last_seen_at < now() - interval '1 minute')
)
SELECT t.map_id FROM tv_links t WHERE t.token_hash = $1;

-- name: ListDevicesForNeighbors :many
SELECT d.id, d.name, d.hostname, coalesce(n.name, '')::text AS node_name, coalesce(n.ip, '')::text AS address
FROM devices d LEFT JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
ORDER BY d.id;

-- name: LinksOfDevice :many
SELECT * FROM links WHERE device_a_id = sqlc.arg(device) OR device_b_id = sqlc.arg(device) ORDER BY id FOR UPDATE;

-- name: SeeLink :one
-- Returns how many ends have seen the link.
WITH seen AS (
  INSERT INTO link_sightings (link_id, device_id) VALUES (sqlc.arg(link_id), sqlc.arg(device_id))
  ON CONFLICT (link_id, device_id) DO UPDATE SET seen_at = now()
  RETURNING device_id
)
SELECT (1 + (SELECT count(*) FROM link_sightings s WHERE s.link_id = sqlc.arg(link_id) AND s.device_id <> sqlc.arg(device_id)))::int AS ends FROM seen;

-- name: FillLinkPorts :exec
UPDATE links SET interface_a = coalesce(nullif(interface_a, ''), sqlc.arg(interface_a)), interface_b = coalesce(nullif(interface_b, ''), sqlc.arg(interface_b)), updated_at = now()
WHERE id = sqlc.arg(id);
