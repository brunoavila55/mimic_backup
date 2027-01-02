-- name: PingTargets :many
SELECT d.id, d.name, coalesce(nullif(d.ping_address, ''), n.ip, '')::text AS address, d.node_id,
  coalesce(n.alert_snooze_until > now(), false)::boolean AS snoozed,
  coalesce(p.state, '')::text AS state, p.since, coalesce(p.alerted, false)::boolean AS alerted
FROM devices d
LEFT JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
LEFT JOIN device_ping p ON p.device_id = d.id
WHERE d.ping AND coalesce(nullif(d.ping_address, ''), n.ip, '') <> ''
ORDER BY d.id;

-- name: SavePings :exec
-- Joined with devices, because one may have been deleted or turned off during the ping.
INSERT INTO device_ping (device_id, state, latency_ms, since, checked_at)
SELECT t.id, t.state, nullif(t.latency, -1), t.since, now()
FROM (SELECT unnest(sqlc.arg(ids)::bigint[]) AS id, unnest(sqlc.arg(states)::text[]) AS state,
  unnest(sqlc.arg(latencies)::real[]) AS latency, unnest(sqlc.arg(sinces)::timestamptz[]) AS since) t
JOIN devices d ON d.id = t.id AND d.ping
ON CONFLICT (device_id) DO UPDATE SET state = EXCLUDED.state, latency_ms = EXCLUDED.latency_ms,
  since = EXCLUDED.since, checked_at = EXCLUDED.checked_at;

-- name: SetAlerted :exec
UPDATE device_ping SET alerted = $2 WHERE device_id = $1;

-- name: GetPing :one
SELECT d.name, d.ping, d.ping_address, coalesce(n.ip, '')::text AS node_address,
  coalesce(p.state, '')::text AS state, p.latency_ms, p.since, p.checked_at
FROM devices d
LEFT JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
LEFT JOIN device_ping p ON p.device_id = d.id
WHERE d.id = $1;

-- name: SetPing :exec
UPDATE devices SET ping = $2, ping_address = $3, updated_at = now() WHERE id = $1;

-- name: ForgetPing :exec
DELETE FROM device_ping WHERE device_id = $1;

-- name: AllMapNodes :many
SELECT map_id, device_id, y, root FROM map_nodes ORDER BY map_id, device_id;

-- name: AllMapLines :many
SELECT m.map_id, l.device_a_id, l.device_b_id
FROM map_lines m
JOIN links l ON l.id = m.link_id AND l.status = 'confirmada'
JOIN map_nodes a ON a.map_id = m.map_id AND a.device_id = l.device_a_id
JOIN map_nodes b ON b.map_id = m.map_id AND b.device_id = l.device_b_id
ORDER BY m.map_id, l.id;
