-- name: ListFindings :many
WITH filtered AS (
  SELECT
    f.id,
    f.title,
    f.severity,
    CASE f.severity
      WHEN 'critica' THEN 1
      WHEN 'alta' THEN 2
      WHEN 'media' THEN 3
      WHEN 'baixa' THEN 4
      WHEN 'info' THEN 5
    END::int AS sev_rank,
    f.category,
    f.confidence,
    f.status,
    f.access_risk,
    f.created_at,
    f.updated_at
  FROM findings f
  WHERE (COALESCE(cardinality(sqlc.arg(severities)::text[]), 0) = 0 OR f.severity = ANY(sqlc.arg(severities)::text[]))
    AND (COALESCE(cardinality(sqlc.arg(statuses)::text[]), 0) = 0 OR f.status = ANY(sqlc.arg(statuses)::text[]))
    AND (sqlc.narg(site_id)::bigint IS NULL OR EXISTS (
      SELECT 1 FROM finding_devices fd
      JOIN devices d ON d.id = fd.device_id
      WHERE fd.finding_id = f.id AND d.site_id = sqlc.narg(site_id)
    ))
    AND (sqlc.narg(device_id)::bigint IS NULL OR EXISTS (
      SELECT 1 FROM finding_devices fd
      WHERE fd.finding_id = f.id AND fd.device_id = sqlc.narg(device_id)
    ))
    AND (sqlc.narg(category)::text IS NULL OR lower(f.category) = lower(sqlc.narg(category)))
    AND (sqlc.narg(q)::text IS NULL OR
         f.title ILIKE sqlc.narg(q) ESCAPE '\' OR
         f.description ILIKE sqlc.narg(q) ESCAPE '\' OR
         f.category ILIKE sqlc.narg(q) ESCAPE '\' OR
         f.check_id ILIKE sqlc.narg(q) ESCAPE '\')
)
SELECT fl.id, fl.title, fl.severity, fl.sev_rank, fl.category, fl.confidence, fl.status, fl.access_risk, fl.created_at, fl.updated_at
FROM filtered fl
WHERE (
  sqlc.narg(cursor_rank)::int IS NULL
  OR fl.sev_rank > sqlc.narg(cursor_rank)::int
  OR (fl.sev_rank = sqlc.narg(cursor_rank)::int AND fl.created_at < sqlc.narg(cursor_created_at)::timestamptz)
  OR (fl.sev_rank = sqlc.narg(cursor_rank)::int AND fl.created_at = sqlc.narg(cursor_created_at)::timestamptz AND fl.id < sqlc.narg(cursor_id)::bigint)
)
ORDER BY fl.sev_rank ASC, fl.created_at DESC, fl.id DESC
LIMIT $1;

-- name: CountFindingsBySeverity :many
SELECT f.severity, count(*)::int AS total
FROM findings f
WHERE (COALESCE(cardinality(sqlc.arg(statuses)::text[]), 0) = 0 OR f.status = ANY(sqlc.arg(statuses)::text[]))
  AND (sqlc.narg(site_id)::bigint IS NULL OR EXISTS (
    SELECT 1 FROM finding_devices fd
    JOIN devices d ON d.id = fd.device_id
    WHERE fd.finding_id = f.id AND d.site_id = sqlc.narg(site_id)
  ))
  AND (sqlc.narg(device_id)::bigint IS NULL OR EXISTS (
    SELECT 1 FROM finding_devices fd
    WHERE fd.finding_id = f.id AND fd.device_id = sqlc.narg(device_id)
  ))
  AND (sqlc.narg(category)::text IS NULL OR lower(f.category) = lower(sqlc.narg(category)))
  AND (sqlc.narg(q)::text IS NULL OR
       f.title ILIKE sqlc.narg(q) ESCAPE '\' OR
       f.description ILIKE sqlc.narg(q) ESCAPE '\' OR
       f.category ILIKE sqlc.narg(q) ESCAPE '\' OR
       f.check_id ILIKE sqlc.narg(q) ESCAPE '\')
GROUP BY f.severity;

-- name: ListFindingDevices :many
SELECT
  fd.finding_id,
  d.id,
  d.name,
  d.role,
  d.vendor,
  s.name AS site_name
FROM finding_devices fd
JOIN devices d ON d.id = fd.device_id
LEFT JOIN sites s ON s.id = d.site_id
WHERE fd.finding_id = ANY($1::bigint[])
ORDER BY lower(d.name), d.id;

-- name: GetFindingDetail :one
SELECT
  f.id,
  f.check_id,
  f.title,
  f.description,
  f.severity,
  f.category,
  f.confidence,
  f.impact,
  f.fix_commands,
  f.undo_commands,
  f.fix_notes,
  f.access_risk,
  f.access_risk_note,
  f.status,
  f.status_reason,
  u.name AS status_by_name,
  f.status_at,
  f.previous_status,
  f.created_at,
  f.updated_at
FROM findings f
LEFT JOIN users u ON u.id = f.status_by
WHERE f.id = $1;

-- name: ListFindingEvidences :many
SELECT
  fe.id,
  fe.kind,
  fe.backup_id,
  fe.line_start,
  fe.line_end,
  fe.device_id,
  fe.log_copy,
  fe.note,
  b.device_id AS backup_device_id,
  b.version AS backup_version,
  b.masked_text AS backup_masked_text,
  b.line_count AS backup_line_count,
  COALESCE(b.version = (
    SELECT max(b2.version) FROM backups b2 WHERE b2.device_id = b.device_id
  ), false)::boolean AS backup_is_current,
  COALESCE(bd.id, ld.id, 0)::bigint AS ref_device_id,
  COALESCE(bd.name, ld.name, '')::text AS ref_device_name,
  COALESCE(bd.role, ld.role, '')::text AS ref_device_role,
  COALESCE(bd.vendor, ld.vendor, '')::text AS ref_device_vendor
FROM finding_evidences fe
LEFT JOIN backups b ON b.id = fe.backup_id
LEFT JOIN devices bd ON bd.id = b.device_id
LEFT JOIN devices ld ON ld.id = fe.device_id
WHERE fe.finding_id = $1
ORDER BY fe.id;

-- name: GetFindingStatusForUpdate :one
SELECT id, status, previous_status
FROM findings
WHERE id = $1
FOR UPDATE;

-- name: SetFindingStatus :exec
UPDATE findings
SET
  previous_status = status,
  status = $2,
  status_reason = $3,
  status_by = $4,
  status_at = now(),
  updated_at = now()
WHERE id = $1;

-- name: UndoFindingStatus :exec
UPDATE findings
SET
  status = previous_status,
  previous_status = NULL,
  status_reason = '',
  status_by = $2,
  status_at = now(),
  updated_at = now()
WHERE id = $1;
