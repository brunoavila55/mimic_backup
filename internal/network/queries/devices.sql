-- name: ListDevices :many
WITH current_backups AS (
  SELECT DISTINCT ON (device_id)
    id, device_id, uploaded_at, line_count, mcp_liberado
  FROM backups
  WHERE device_id IS NOT NULL
  ORDER BY device_id, version DESC
),
queue_cov AS (
  SELECT
    rq.backup_id,
    rq.status,
    COALESCE((SELECT sum(upper(r) - lower(r))::int FROM unnest(rq.delivered) AS r), 0) AS delivered_lines
  FROM reading_queue rq
  JOIN current_backups cb ON cb.id = rq.backup_id
),
finding_agg AS (
  SELECT
    fd.device_id,
    count(*)::int AS open_findings,
    min(CASE f.severity
      WHEN 'critica' THEN 1
      WHEN 'alta' THEN 2
      WHEN 'media' THEN 3
      WHEN 'baixa' THEN 4
      WHEN 'info' THEN 5
    END) AS worst_rank
  FROM finding_devices fd
  JOIN findings f ON f.id = fd.finding_id
  WHERE f.status IN ('aberto', 'confirmado')
  GROUP BY fd.device_id
),
path_agg AS (
  SELECT
    ph.device_id,
    CASE
      WHEN bool_or(p.kind = 'principal') THEN 'principal'
      WHEN bool_or(p.kind = 'reserva') THEN 'reserva'
    END AS path_kind
  FROM path_hops ph
  JOIN paths p ON p.id = ph.path_id
  GROUP BY ph.device_id
),
link_agg AS (
  SELECT device_id, count(*)::int AS link_count
  FROM (
    SELECT device_a_id AS device_id FROM links WHERE status = 'confirmada'
    UNION ALL
    SELECT device_b_id AS device_id FROM links WHERE status = 'confirmada'
  ) t
  GROUP BY device_id
),
enriched AS (
  SELECT
    d.id,
    d.name,
    d.vendor,
    d.model,
    d.os_version,
    d.serial,
    d.hostname,
    d.role,
    d.site_id,
    s.name AS site_name,
    CASE
      WHEN NOT d.ai_visible THEN 'oculto'
      WHEN cb.id IS NULL THEN 'sem_backup'
      WHEN NOT cb.mcp_liberado THEN 'aguardando_liberacao'
      ELSE COALESCE(qc.status, 'pendente')
    END::text AS reading,
    CASE
      WHEN cb.id IS NULL OR NOT cb.mcp_liberado OR cb.line_count <= 0 THEN 0
      ELSE LEAST(100, GREATEST(0, (COALESCE(qc.delivered_lines, 0) * 100) / cb.line_count))::int
    END AS coverage,
    COALESCE(fa.open_findings, 0)::int AS open_findings,
    COALESCE(CASE fa.worst_rank
      WHEN 1 THEN 'critica'
      WHEN 2 THEN 'alta'
      WHEN 3 THEN 'media'
      WHEN 4 THEN 'baixa'
      WHEN 5 THEN 'info'
    END, '')::text AS worst_severity,
    cb.uploaded_at AS last_backup_at,
    cb.id AS current_backup_id,
    COALESCE(pa.path_kind, '')::text AS path_kind,
    COALESCE(la.link_count, 0)::int AS link_count
  FROM devices d
  LEFT JOIN sites s ON s.id = d.site_id
  LEFT JOIN current_backups cb ON cb.device_id = d.id
  LEFT JOIN queue_cov qc ON qc.backup_id = cb.id
  LEFT JOIN finding_agg fa ON fa.device_id = d.id
  LEFT JOIN path_agg pa ON pa.device_id = d.id
  LEFT JOIN link_agg la ON la.device_id = d.id
)
SELECT
  id, name, vendor, model, os_version, serial, hostname, role,
  site_id, site_name, reading, coverage, open_findings, worst_severity,
  last_backup_at, current_backup_id, path_kind, link_count
FROM enriched
WHERE (sqlc.narg(q)::text IS NULL OR
       name ILIKE sqlc.narg(q) ESCAPE '\' OR
       hostname ILIKE sqlc.narg(q) ESCAPE '\' OR
       serial ILIKE sqlc.narg(q) ESCAPE '\' OR
       model ILIKE sqlc.narg(q) ESCAPE '\' OR
       vendor ILIKE sqlc.narg(q) ESCAPE '\')
  AND (sqlc.narg(site_id)::bigint IS NULL OR site_id = sqlc.narg(site_id))
  AND (sqlc.narg(role)::text IS NULL OR role = sqlc.narg(role))
  AND (sqlc.narg(vendor)::text IS NULL OR lower(vendor) = lower(sqlc.narg(vendor)))
  AND (sqlc.narg(reading)::text IS NULL OR reading = sqlc.narg(reading))
ORDER BY lower(name), id;

-- name: GetDeviceEnriched :one
WITH current_backup AS (
  SELECT id, device_id, uploaded_at, line_count, mcp_liberado
  FROM backups
  WHERE device_id = $1
  ORDER BY version DESC
  LIMIT 1
),
queue_cov AS (
  SELECT
    rq.backup_id,
    rq.status,
    COALESCE((SELECT sum(upper(r) - lower(r))::int FROM unnest(rq.delivered) AS r), 0) AS delivered_lines
  FROM reading_queue rq
  JOIN current_backup cb ON cb.id = rq.backup_id
),
finding_agg AS (
  SELECT
    count(*)::int AS open_findings,
    min(CASE f.severity
      WHEN 'critica' THEN 1
      WHEN 'alta' THEN 2
      WHEN 'media' THEN 3
      WHEN 'baixa' THEN 4
      WHEN 'info' THEN 5
    END) AS worst_rank
  FROM finding_devices fd
  JOIN findings f ON f.id = fd.finding_id
  WHERE fd.device_id = $1 AND f.status IN ('aberto', 'confirmado')
),
path_agg AS (
  SELECT
    CASE
      WHEN bool_or(p.kind = 'principal') THEN 'principal'
      WHEN bool_or(p.kind = 'reserva') THEN 'reserva'
    END AS path_kind
  FROM path_hops ph
  JOIN paths p ON p.id = ph.path_id
  WHERE ph.device_id = $1
),
link_agg AS (
  SELECT count(*)::int AS link_count
  FROM links
  WHERE status = 'confirmada' AND (device_a_id = $1 OR device_b_id = $1)
)
SELECT
  d.id,
  d.name,
  d.vendor,
  d.model,
  d.os_version,
  d.serial,
  d.hostname,
  d.role,
  d.site_id,
  s.name AS site_name,
  CASE
    WHEN NOT d.ai_visible THEN 'oculto'
    WHEN cb.id IS NULL THEN 'sem_backup'
    WHEN NOT cb.mcp_liberado THEN 'aguardando_liberacao'
    ELSE COALESCE(qc.status, 'pendente')
  END::text AS reading,
  CASE
    WHEN cb.id IS NULL OR NOT cb.mcp_liberado OR cb.line_count <= 0 THEN 0
    ELSE LEAST(100, GREATEST(0, (COALESCE(qc.delivered_lines, 0) * 100) / cb.line_count))::int
  END AS coverage,
  COALESCE(fa.open_findings, 0)::int AS open_findings,
  COALESCE(CASE fa.worst_rank
    WHEN 1 THEN 'critica'
    WHEN 2 THEN 'alta'
    WHEN 3 THEN 'media'
    WHEN 4 THEN 'baixa'
    WHEN 5 THEN 'info'
  END, '')::text AS worst_severity,
  cb.uploaded_at AS last_backup_at,
  cb.id AS current_backup_id,
  COALESCE(pa.path_kind, '')::text AS path_kind,
  COALESCE(la.link_count, 0)::int AS link_count,
  d.node_id,
  d.live_query
FROM devices d
LEFT JOIN sites s ON s.id = d.site_id
LEFT JOIN current_backup cb ON cb.device_id = d.id
LEFT JOIN queue_cov qc ON qc.backup_id = cb.id
CROSS JOIN finding_agg fa
CROSS JOIN path_agg pa
CROSS JOIN link_agg la
WHERE d.id = $1;

-- name: GetDevice :one
SELECT *
FROM devices
WHERE id = $1;

-- name: CreateDevice :one
INSERT INTO devices (name, role, vendor, model, os_version, serial, hostname, site_id, ai_visible)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: UpdateDevice :one
UPDATE devices
SET
  name = $2,
  role = $3,
  vendor = $4,
  model = $5,
  os_version = $6,
  serial = $7,
  hostname = $8,
  site_id = $9,
  ai_visible = $10,
  updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetLiveQuery :exec
UPDATE devices SET live_query = $2, updated_at = now() WHERE id = $1;

-- name: DeleteDevice :execrows
DELETE FROM devices WHERE id = $1;

-- name: ListDeviceAddresses :many
SELECT address
FROM device_addresses
WHERE device_id = $1
ORDER BY address;

-- name: ListDevicePaths :many
SELECT p.id, p.name, p.kind, p.position
FROM paths p
WHERE EXISTS (
  SELECT 1 FROM path_hops ph WHERE ph.path_id = p.id AND ph.device_id = $1
)
ORDER BY CASE p.kind WHEN 'principal' THEN 0 ELSE 1 END, p.position, p.id;

-- name: ListDeviceBackups :many
SELECT
  b.id,
  b.device_id,
  d.name AS device_name,
  d.role AS device_role,
  d.vendor AS device_vendor,
  b.version,
  b.filename,
  b.vendor,
  b.hostname,
  COALESCE(u.name, '')::text AS uploaded_by_name,
  b.uploaded_at,
  b.line_count,
  b.mcp_liberado,
  b.released_at,
  jsonb_array_length(b.masks)::int AS mask_count,
  jsonb_array_length(b.suspicions)::int AS suspicion_count,
  b.device_candidates,
  d.ai_visible
FROM backups b
JOIN devices d ON d.id = b.device_id
LEFT JOIN users u ON u.id = b.uploaded_by
WHERE b.device_id = $1
ORDER BY b.version DESC;

-- name: GetCurrentBackupID :one
SELECT id
FROM backups
WHERE device_id = $1
ORDER BY version DESC
LIMIT 1;

-- name: ListBackupInventory :many
SELECT id, kind, name, attributes, presumed, line_start, line_end
FROM inventory_items
WHERE backup_id = $1
  AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind))
ORDER BY kind, line_start, id;

-- name: ListBackupInterfaces :many
SELECT DISTINCT iface::text AS name
FROM (
  SELECT trim(ii1.name) AS iface
  FROM inventory_items ii1
  WHERE ii1.backup_id = sqlc.arg(backup_id)::bigint AND ii1.kind = 'interface' AND trim(ii1.name) <> ''
  UNION
  SELECT trim(ii2.attributes->>'interface') AS iface
  FROM inventory_items ii2
  WHERE ii2.backup_id = sqlc.arg(backup_id)::bigint AND ii2.kind = 'ip' AND trim(COALESCE(ii2.attributes->>'interface', '')) <> ''
) t
ORDER BY name;

-- name: ListSites :many
SELECT s.id, s.name, count(d.id)::int AS device_count
FROM sites s
LEFT JOIN devices d ON d.site_id = s.id
GROUP BY s.id, s.name
ORDER BY lower(s.name), s.id;

-- name: GetSite :one
SELECT s.id, s.name, count(d.id)::int AS device_count
FROM sites s
LEFT JOIN devices d ON d.site_id = s.id
WHERE s.id = $1
GROUP BY s.id, s.name;

-- name: CreateSite :one
INSERT INTO sites (name) VALUES ($1) RETURNING id, name;

-- name: UpdateSite :one
UPDATE sites SET name = $2 WHERE id = $1 RETURNING id, name;

-- name: DeleteSite :execrows
DELETE FROM sites WHERE id = $1;

-- name: SiteExists :one
SELECT EXISTS(SELECT 1 FROM sites WHERE id = $1);

-- name: SetDevicesSite :execrows
UPDATE devices SET site_id = sqlc.narg(site_id), updated_at = now()
WHERE id = ANY(sqlc.arg(device_ids)::bigint[]);

-- name: SearchConfigurations :many
-- The latest text of each device, always masked. Only for the screens, where every person may already open it.
SELECT d.id, d.name, d.role, d.vendor, b.id AS backup_id, b.masked_text
FROM devices d JOIN LATERAL (SELECT id, masked_text FROM backups WHERE device_id = d.id ORDER BY version DESC LIMIT 1) b ON true
WHERE b.masked_text ILIKE sqlc.arg(pattern)::text
ORDER BY d.name;
