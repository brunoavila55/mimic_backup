-- name: ListOverviewAttention :many
SELECT
  f.id,
  f.title,
  f.severity,
  f.category,
  f.confidence,
  f.status,
  f.access_risk,
  f.created_at,
  f.updated_at
FROM findings f
WHERE f.status IN ('aberto', 'confirmado')
ORDER BY
  CASE f.severity
    WHEN 'critica' THEN 1
    WHEN 'alta' THEN 2
    WHEN 'media' THEN 3
    WHEN 'baixa' THEN 4
    WHEN 'info' THEN 5
  END,
  f.created_at DESC,
  f.id DESC
LIMIT 6;

-- name: CountOpenFindingsBySeverity :many
SELECT severity, count(*)::int AS total
FROM findings
WHERE status IN ('aberto', 'confirmado')
GROUP BY severity;

-- name: ListOpenFindingsByPath :many
SELECT
  ph.path_id,
  count(DISTINCT f.id)::int AS open_findings,
  COALESCE(min(CASE f.severity
    WHEN 'critica' THEN 1
    WHEN 'alta' THEN 2
    WHEN 'media' THEN 3
    WHEN 'baixa' THEN 4
    WHEN 'info' THEN 5
  END), 0)::int AS worst_rank
FROM path_hops ph
JOIN finding_devices fd ON fd.device_id = ph.device_id
JOIN findings f ON f.id = fd.finding_id
WHERE f.status IN ('aberto', 'confirmado')
GROUP BY ph.path_id;

-- name: GetOnboardingState :one
SELECT
  EXISTS(SELECT 1 FROM backups)::boolean AS has_backups,
  EXISTS(SELECT 1 FROM paths WHERE kind = 'principal')::boolean AS has_primary_path,
  EXISTS(SELECT 1 FROM mcp_tokens WHERE last_used_at IS NOT NULL)::boolean AS mcp_connected,
  EXISTS(SELECT 1 FROM findings)::boolean AS has_findings;

-- name: SearchDevices :many
-- The address is the one Mimic uses to collect the device.
SELECT
  d.id, d.name, d.role, d.vendor, d.hostname, d.serial, d.model, COALESCE(n.ip, '')::text AS ip
FROM devices d LEFT JOIN public.nodes n ON n.id = d.node_id AND n.deleted_at IS NULL
WHERE d.name ILIKE sqlc.arg(pattern)::text ESCAPE '\'
   OR d.hostname ILIKE sqlc.arg(pattern)::text ESCAPE '\'
   OR d.serial ILIKE sqlc.arg(pattern)::text ESCAPE '\'
   OR d.model ILIKE sqlc.arg(pattern)::text ESCAPE '\'
   OR n.ip ILIKE sqlc.arg(pattern)::text ESCAPE '\'
ORDER BY
  CASE WHEN d.name ILIKE sqlc.arg(pattern)::text ESCAPE '\' THEN 0 ELSE 1 END,
  lower(d.name),
  d.id
LIMIT 8;

-- name: SearchInventory :many
WITH current_backups AS (
  SELECT DISTINCT ON (device_id) id, device_id
  FROM backups
  WHERE device_id IS NOT NULL
  ORDER BY device_id, version DESC
)
SELECT
  d.id AS device_id,
  d.name AS device_name,
  d.role AS device_role,
  d.vendor AS device_vendor,
  ii.kind,
  ii.name,
  ii.line_start
FROM current_backups cb
JOIN devices d ON d.id = cb.device_id
JOIN inventory_items ii ON ii.backup_id = cb.id
WHERE ii.name ILIKE sqlc.arg(pattern)::text ESCAPE '\'
   OR COALESCE(ii.attributes->>'endereco', '') ILIKE sqlc.arg(pattern)::text ESCAPE '\'
   OR COALESCE(ii.attributes->>'endereco_remoto', '') ILIKE sqlc.arg(pattern)::text ESCAPE '\'
   OR (
     sqlc.narg(ip_query)::text IS NOT NULL AND (
       (as_inet(ii.attributes->>'endereco') && sqlc.narg(ip_query)::inet)
       OR (as_inet(ii.attributes->>'endereco_remoto') && sqlc.narg(ip_query)::inet)
       OR (as_inet(ii.attributes->>'destino') && sqlc.narg(ip_query)::inet)
       OR (as_inet(ii.attributes->>'prefixo') && sqlc.narg(ip_query)::inet)
       OR (as_inet(ii.name) && sqlc.narg(ip_query)::inet)
     )
   )
ORDER BY lower(d.name), ii.line_start, ii.id
LIMIT 8;

-- name: SearchFindings :many
SELECT id, title, severity, status
FROM findings
WHERE title ILIKE sqlc.arg(pattern)::text ESCAPE '\'
ORDER BY
  CASE severity
    WHEN 'critica' THEN 1
    WHEN 'alta' THEN 2
    WHEN 'media' THEN 3
    WHEN 'baixa' THEN 4
    WHEN 'info' THEN 5
  END,
  created_at DESC,
  id DESC
LIMIT 8;

-- name: SearchPaths :many
SELECT id, name, kind
FROM paths
WHERE name ILIKE sqlc.arg(pattern)::text ESCAPE '\'
ORDER BY CASE kind WHEN 'principal' THEN 0 ELSE 1 END, position, id
LIMIT 8;
