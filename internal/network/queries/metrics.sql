-- name: ListSNMPAccesses :many
SELECT a.id, a.name, a.v3, a.username, a.auth, a.privacy,
  (SELECT count(*) FROM device_metrics m WHERE m.access_id = a.id)::int AS devices
FROM snmp_accesses a ORDER BY lower(a.name);

-- name: GetSNMPAccess :one
SELECT * FROM snmp_accesses WHERE id = $1;

-- name: InsertSNMPAccess :one
INSERT INTO snmp_accesses (name, v3, username, auth, privacy, secrets_encrypted) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id;

-- name: UpdateSNMPAccess :execrows
UPDATE snmp_accesses SET name = $2, v3 = $3, username = $4, auth = $5, privacy = $6, secrets_encrypted = $7, updated_at = now() WHERE id = $1;

-- name: DeleteSNMPAccess :one
DELETE FROM snmp_accesses WHERE id = $1 RETURNING name;

-- name: ListMetricDevices :many
-- Every device, so a person can choose which ones Mimic reads.
SELECT d.id, d.name, coalesce(s.name, '')::text AS site,
  coalesce(nullif(m.address, ''), nullif(n.ip, ''), d.ping_address)::text AS address,
  m.access_id, m.zabbix_id, coalesce(m.zabbix_name, '')::text AS zabbix_name, coalesce(m.brand, '')::text AS brand, coalesce(m.problem, '')::text AS problem, m.read_at
FROM devices d
LEFT JOIN sites s ON s.id = d.site_id
LEFT JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
LEFT JOIN device_metrics m ON m.device_id = d.id
ORDER BY lower(d.name), d.id;

-- name: MetricTargets :many
-- With a device, only that one.
SELECT m.device_id, d.name, coalesce(nullif(m.address, ''), nullif(n.ip, ''), d.ping_address)::text AS address,
  m.port, m.only_v1, coalesce(a.v3, false)::boolean AS v3, coalesce(a.username, '')::text AS username, coalesce(a.auth, '')::text AS auth,
  coalesce(a.privacy, '')::text AS privacy, coalesce(a.secrets_encrypted, '')::text AS secrets_encrypted,
  m.zabbix_id, m.zabbix_host, greatest(m.updated_at, a.updated_at, z.updated_at)::timestamptz AS changed_at
FROM device_metrics m
JOIN devices d ON d.id = m.device_id
LEFT JOIN snmp_accesses a ON a.id = m.access_id
LEFT JOIN zabbix_servers z ON z.id = m.zabbix_id
LEFT JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
WHERE sqlc.arg(device)::bigint = 0 OR m.device_id = sqlc.arg(device)
ORDER BY m.device_id;

-- name: GetMetrics :one
SELECT d.name, coalesce(nullif(n.ip, ''), d.ping_address)::text AS own_address,
  m.access_id, coalesce(m.address, '')::text AS address, coalesce(m.port, 161)::int AS port,
  coalesce(m.brand, '')::text AS brand, coalesce(m.about, '')::text AS about, m.uptime_s,
  coalesce(m.problem, '')::text AS problem, m.read_at, coalesce(a.name, '')::text AS access_name,
  m.zabbix_id, coalesce(m.zabbix_host, '')::text AS zabbix_host, coalesce(m.zabbix_name, '')::text AS zabbix_name, coalesce(z.name, '')::text AS zabbix_server
FROM devices d
LEFT JOIN device_metrics m ON m.device_id = d.id
LEFT JOIN snmp_accesses a ON a.id = m.access_id
LEFT JOIN zabbix_servers z ON z.id = m.zabbix_id
LEFT JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
WHERE d.id = $1;

-- name: SetMetrics :exec
INSERT INTO device_metrics (device_id, access_id, address, port) VALUES ($1, $2, $3, $4)
ON CONFLICT (device_id) DO UPDATE SET access_id = EXCLUDED.access_id, address = EXCLUDED.address, port = EXCLUDED.port,
  zabbix_id = NULL, zabbix_host = '', zabbix_name = '', only_v1 = false, problem = '', updated_at = now();

-- name: SetMetricsAccess :execrows
-- Turns on several devices. The address of the ones that were already on stays.
INSERT INTO device_metrics (device_id, access_id)
SELECT d.id, sqlc.arg(access_id) FROM devices d WHERE d.id = ANY(sqlc.arg(devices)::bigint[])
ON CONFLICT (device_id) DO UPDATE SET access_id = EXCLUDED.access_id, zabbix_id = NULL, zabbix_host = '', zabbix_name = '', only_v1 = false, problem = '', updated_at = now();

-- name: DeleteMetrics :execrows
DELETE FROM device_metrics WHERE device_id = $1;

-- name: ForgetPorts :exec
DELETE FROM device_ports WHERE device_id = $1;

-- name: ForgetSeries :exec
DELETE FROM metric_series WHERE device_id = $1;

-- name: SaveIdentity :exec
UPDATE device_metrics SET brand = $2, about = $3, only_v1 = $4 WHERE device_id = $1;

-- name: SaveProblem :exec
UPDATE device_metrics SET problem = $2 WHERE device_id = $1;

-- name: SaveReading :execrows
-- Nothing is saved when someone turned the device off during the reading.
UPDATE device_metrics SET problem = '', read_at = sqlc.arg(at), uptime_s = sqlc.arg(uptime_s) WHERE device_id = sqlc.arg(device);

-- name: SavePorts :exec
INSERT INTO device_ports (device_id, name, position, alias, speed_mbps, up, in_bps, out_bps, read_at)
SELECT sqlc.arg(device), t.name, t.position, t.alias, t.speed, t.up, nullif(t.input, -1), nullif(t.output, -1), sqlc.arg(at)
FROM (SELECT unnest(sqlc.arg(names)::text[]) AS name, unnest(sqlc.arg(positions)::int[]) AS position, unnest(sqlc.arg(aliases)::text[]) AS alias,
  unnest(sqlc.arg(speeds)::bigint[]) AS speed, unnest(sqlc.arg(ups)::boolean[]) AS up, unnest(sqlc.arg(inputs)::real[]) AS input, unnest(sqlc.arg(outputs)::real[]) AS output) t
ON CONFLICT (device_id, name) DO UPDATE SET position = EXCLUDED.position, alias = EXCLUDED.alias, speed_mbps = EXCLUDED.speed_mbps,
  up = EXCLUDED.up, in_bps = EXCLUDED.in_bps, out_bps = EXCLUDED.out_bps, read_at = EXCLUDED.read_at;

-- name: DropOldPorts :exec
DELETE FROM device_ports WHERE device_id = $1 AND read_at < $2;

-- name: SaveValues :exec
-- Errors are kept only when there were some.
WITH s AS (
  INSERT INTO metric_series (device_id, kind, instance, value, read_at)
  SELECT sqlc.arg(device), t.kind, t.instance, t.value, sqlc.arg(at)
  FROM (SELECT unnest(sqlc.arg(kinds)::text[]) AS kind, unnest(sqlc.arg(instances)::text[]) AS instance, unnest(sqlc.arg(amounts)::real[]) AS value) t
  ON CONFLICT (device_id, kind, instance) DO UPDATE SET value = EXCLUDED.value, read_at = EXCLUDED.read_at, item = '', item_type = 0, factor = 1
  RETURNING id, kind, value
)
INSERT INTO samples_minute (series_id, at, value)
SELECT id, sqlc.arg(at), value FROM s WHERE kind <> 'erros' OR value > 0
ON CONFLICT DO NOTHING;

-- name: PrepareSamples :exec
SELECT prepare_samples(sqlc.arg(moment)::timestamptz);

-- name: SamplesProgress :one
-- The first time there is nothing behind to sum up.
INSERT INTO samples_progress (five_minutes, hour)
VALUES (date_bin('5 minutes', sqlc.arg(moment)::timestamptz, 'epoch'), date_trunc('hour', sqlc.arg(moment)::timestamptz, 'UTC'))
ON CONFLICT (only_row) DO UPDATE SET only_row = true
RETURNING five_minutes, hour;

-- name: SumFiveMinutes :exec
INSERT INTO samples_5min (series_id, at, low, mean, high)
SELECT series_id, date_bin('5 minutes', at, 'epoch') AS bin, min(value), avg(value), max(value)
FROM samples_minute WHERE at >= sqlc.arg(since)::timestamptz AND at < sqlc.arg(until)::timestamptz GROUP BY series_id, bin
ON CONFLICT (series_id, at) DO UPDATE SET low = EXCLUDED.low, mean = EXCLUDED.mean, high = EXCLUDED.high;

-- name: SumHours :exec
INSERT INTO samples_hour (series_id, at, low, mean, high)
SELECT series_id, date_trunc('hour', at, 'UTC') AS bin, min(low), avg(mean), max(high)
FROM samples_5min WHERE at >= sqlc.arg(since)::timestamptz AND at < sqlc.arg(until)::timestamptz GROUP BY series_id, bin
ON CONFLICT (series_id, at) DO UPDATE SET low = EXCLUDED.low, mean = EXCLUDED.mean, high = EXCLUDED.high;

-- name: SaveSamplesProgress :exec
UPDATE samples_progress SET five_minutes = $1, hour = $2;

-- name: DevicePorts :many
SELECT p.name, p.alias, p.speed_mbps, p.up, p.in_bps, p.out_bps, i.id AS in_id, o.id AS out_id,
  -- -1 is unknown: through Zabbix, which counts them in another way.
  (CASE WHEN m.zabbix_id IS NULL THEN coalesce((SELECT sum(x.value) FROM samples_minute x WHERE x.series_id = e.id AND x.at > now() - interval '24 hours'), 0) ELSE -1 END)::bigint AS errors
FROM device_ports p
LEFT JOIN device_metrics m ON m.device_id = p.device_id
LEFT JOIN metric_series i ON i.device_id = p.device_id AND i.kind = 'entrada' AND i.instance = p.name
LEFT JOIN metric_series o ON o.device_id = p.device_id AND o.kind = 'saida' AND o.instance = p.name
LEFT JOIN metric_series e ON e.device_id = p.device_id AND e.kind = 'erros' AND e.instance = p.name
WHERE p.device_id = $1
ORDER BY p.position, p.name;

-- name: DeviceSensors :many
-- What is not about the traffic of a port.
SELECT s.id, s.kind, s.instance, s.value, s.read_at FROM metric_series s JOIN device_metrics m ON m.device_id = s.device_id
WHERE s.device_id = $1 AND s.kind NOT IN ('entrada','saida','erros') AND s.read_at > now() - interval '1 day' AND (s.item = '') = (m.zabbix_id IS NULL)
ORDER BY s.kind, s.instance;

-- name: OwnSeries :one
SELECT count(*) = cardinality(sqlc.arg(ids)::bigint[]) FROM metric_series WHERE device_id = sqlc.arg(device) AND id = ANY(sqlc.arg(ids)::bigint[]);

-- name: MinuteHistory :many
SELECT series_id, date_bin(make_interval(secs => sqlc.arg(step)::int), at, 'epoch')::timestamptz AS bin, min(value)::real AS low, avg(value)::real AS mean, max(value)::real AS high
FROM samples_minute WHERE series_id = ANY(sqlc.arg(ids)::bigint[]) AND at >= sqlc.arg(since)::timestamptz
GROUP BY series_id, bin ORDER BY series_id, bin;

-- name: FiveMinuteHistory :many
SELECT series_id, date_bin(make_interval(secs => sqlc.arg(step)::int), at, 'epoch')::timestamptz AS bin, min(low)::real AS low, avg(mean)::real AS mean, max(high)::real AS high
FROM samples_5min WHERE series_id = ANY(sqlc.arg(ids)::bigint[]) AND at >= sqlc.arg(since)::timestamptz
GROUP BY series_id, bin ORDER BY series_id, bin;

-- name: HourHistory :many
SELECT series_id, date_bin(make_interval(secs => sqlc.arg(step)::int), at, 'epoch')::timestamptz AS bin, min(low)::real AS low, avg(mean)::real AS mean, max(high)::real AS high
FROM samples_hour WHERE series_id = ANY(sqlc.arg(ids)::bigint[]) AND at >= sqlc.arg(since)::timestamptz
GROUP BY series_id, bin ORDER BY series_id, bin;

-- name: ConfigChanges :many
-- The first version is not a change.
SELECT id, version, uploaded_at FROM backups WHERE device_id = $1 AND uploaded_at >= $2 AND version > 1 ORDER BY uploaded_at;
