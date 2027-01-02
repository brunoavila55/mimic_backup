-- name: ListZabbixServers :many
SELECT z.id, z.name, z.url, z.any_certificate, z.version,
  (SELECT count(*) FROM device_metrics m WHERE m.zabbix_id = z.id)::int AS devices
FROM zabbix_servers z ORDER BY lower(z.name);

-- name: GetZabbixServer :one
SELECT * FROM zabbix_servers WHERE id = $1;

-- name: InsertZabbixServer :one
INSERT INTO zabbix_servers (name, url, token_encrypted, any_certificate, version) VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- name: UpdateZabbixServer :execrows
UPDATE zabbix_servers SET name = $2, url = $3, token_encrypted = $4, any_certificate = $5, version = $6, updated_at = now() WHERE id = $1;

-- name: DeleteZabbixServer :one
DELETE FROM zabbix_servers WHERE id = $1 RETURNING name;

-- name: SetZabbixHosts :execrows
-- Reads each device through the host in the same position.
INSERT INTO device_metrics (device_id, zabbix_id, zabbix_host, zabbix_name)
SELECT d.id, sqlc.arg(server)::bigint, t.host, t.name
FROM (SELECT unnest(sqlc.arg(devices)::bigint[]) AS device, unnest(sqlc.arg(hosts)::text[]) AS host, unnest(sqlc.arg(names)::text[]) AS name) t
JOIN devices d ON d.id = t.device
ON CONFLICT (device_id) DO UPDATE SET access_id = NULL, zabbix_id = EXCLUDED.zabbix_id, zabbix_host = EXCLUDED.zabbix_host, zabbix_name = EXCLUDED.zabbix_name,
  only_v1 = false, brand = '', about = '', uptime_s = NULL, problem = '', updated_at = now();

-- name: SaveItems :exec
-- Only the last value is kept.
INSERT INTO metric_series (device_id, kind, instance, value, read_at, item, item_type, factor)
SELECT sqlc.arg(device), t.kind, t.instance, t.value, sqlc.arg(at), t.item, t.item_type, t.factor
FROM (SELECT unnest(sqlc.arg(kinds)::text[]) AS kind, unnest(sqlc.arg(instances)::text[]) AS instance, unnest(sqlc.arg(amounts)::real[]) AS value,
  unnest(sqlc.arg(items)::text[]) AS item, unnest(sqlc.arg(types)::smallint[]) AS item_type, unnest(sqlc.arg(factors)::double precision[]) AS factor) t
ON CONFLICT (device_id, kind, instance) DO UPDATE SET value = EXCLUDED.value, read_at = EXCLUDED.read_at,
  item = EXCLUDED.item, item_type = EXCLUDED.item_type, factor = EXCLUDED.factor;

-- name: SeriesSources :many
-- Where the history of each series is.
SELECT s.id, s.kind, s.item, s.item_type, s.factor, m.zabbix_id
FROM metric_series s LEFT JOIN device_metrics m ON m.device_id = s.device_id
WHERE s.id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY s.id;
