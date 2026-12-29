-- Mutations share a transaction lock so matching a not-yet-created device,
-- assigning versions, approving vendors and rebuilding rules are atomic.
-- name: LockBackupChanges :exec
SELECT pg_advisory_xact_lock(831409, 1);

-- name: BackupDeviceOptions :many
SELECT id, name, role, vendor, serial, hostname FROM devices ORDER BY name;

-- The default of ai_visible hides it until a person shows it to the AI.
-- name: CreateBackupDevice :one
INSERT INTO devices(name,role,site_id,vendor) VALUES ($1,$2,$3,$4) RETURNING id;

-- name: FillBackupDevice :one
UPDATE devices SET
  vendor = coalesce(nullif(vendor,''),sqlc.arg(vendor)::text),
  model = coalesce(nullif(model,''),sqlc.arg(model)::text),
  os_version = coalesce(nullif(os_version,''),sqlc.arg(os_version)::text),
  serial = coalesce(nullif(serial,''),sqlc.arg(serial)::text),
  hostname = coalesce(nullif(hostname,''),sqlc.arg(hostname)::text),
  updated_at = now()
WHERE id=sqlc.arg(id) RETURNING id;

-- name: LatestBackupVersion :one
SELECT id,version,sha256 FROM backups WHERE device_id=$1 ORDER BY version DESC LIMIT 1;

-- name: InsertBackup :one
INSERT INTO backups(device_id,version,filename,vendor,hostname,device_candidates,uploaded_by,sha256,
                    original_encrypted,masked_text,line_count,masks,suspicions)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,''::bytea,$9,$10,$11,$12) RETURNING id;

-- name: SealBackup :exec
UPDATE backups SET original_encrypted=$2 WHERE id=$1;

-- name: AssignBackupDevice :exec
UPDATE backups SET device_id=$2,version=$3,device_candidates='[]',vendor=$4 WHERE id=$1 AND device_id IS NULL;

-- name: DropDuplicateUpload :exec
DELETE FROM backups WHERE id=$1 AND device_id IS NULL;

-- name: BackupSummaries :many
SELECT b.id,b.version,b.filename,b.vendor,b.hostname,b.uploaded_at,b.line_count,b.mcp_liberado,b.released_at,
  b.device_candidates,COALESCE(u.name,'')::text AS uploaded_by_name,
  jsonb_array_length(b.masks)::int AS mask_count,jsonb_array_length(b.suspicions)::int AS suspicion_count,
  d.id AS device_id,d.name AS device_name,d.vendor AS device_vendor,d.role AS device_role,COALESCE(d.ai_visible,true)::boolean AS ai_visible
FROM backups b LEFT JOIN users u ON u.id=b.uploaded_by LEFT JOIN devices d ON d.id=b.device_id
WHERE CASE WHEN sqlc.arg(backup_id)::bigint=0 THEN NOT b.mcp_liberado AND d.ai_visible IS NOT FALSE ELSE b.id=sqlc.arg(backup_id) END
ORDER BY b.uploaded_at DESC,b.id DESC;

-- name: BackupReviewText :one
SELECT masked_text,line_count,masks,suspicions FROM backups WHERE id=$1;

-- name: EarlierBackup :one
SELECT id FROM backups WHERE device_id=$1 AND version=$2;

-- name: LoadBackupForReview :one
SELECT * FROM backups WHERE id=$1 FOR UPDATE;

-- name: BackupIDsForReview :many
SELECT id FROM backups ORDER BY id;

-- name: UpdateBackupReview :exec
UPDATE backups SET masked_text=$2,masks=$3,suspicions=$4,dismissed=$5 WHERE id=$1;

-- name: CorrectBackupVendor :exec
UPDATE backups SET vendor=$2 WHERE id=$1;

-- name: HoldBackup :exec
UPDATE backups SET mcp_liberado=false,released_at=NULL,released_by=NULL WHERE id=$1;

-- name: HoldHiddenBackups :exec
-- What is hidden from the AI leaves the reading queue, including a reading in progress.
WITH held AS (
  UPDATE backups b SET mcp_liberado=false,released_at=NULL,released_by=NULL
  FROM devices d WHERE d.id=b.device_id AND NOT d.ai_visible AND b.mcp_liberado
)
DELETE FROM reading_queue q USING backups b, devices d
WHERE b.id=q.backup_id AND d.id=b.device_id AND NOT d.ai_visible;

-- name: ApproveBackupVendor :exec
INSERT INTO vendor_approvals(vendor,approved_by) VALUES ($1,$2) ON CONFLICT DO NOTHING;

-- name: PendingVendorBackups :many
SELECT id FROM backups WHERE NOT mcp_liberado AND device_id IS NOT NULL
 AND (id=sqlc.arg(id) OR (vendor=sqlc.arg(vendor) AND vendor<>'' AND suspicions='[]'))
ORDER BY device_id,version;

-- name: ReleaseBackup :execrows
UPDATE backups SET mcp_liberado=true,released_at=now(),released_by=NULLIF(sqlc.arg(actor)::bigint,0)
WHERE backups.id=sqlc.arg(id) AND NOT mcp_liberado
 AND EXISTS (SELECT 1 FROM devices d WHERE d.id=backups.device_id AND d.ai_visible)
 AND (sqlc.arg(manual)::boolean OR (suspicions='[]' AND vendor<>'' AND vendor IN (SELECT vendor FROM vendor_approvals)));

-- name: BackupRules :many
SELECT r.id,r.name,r.key_prefix,(r.literal_encrypted IS NOT NULL)::boolean AS has_literal,
 u.name AS created_by_name,r.created_at FROM redaction_rules r JOIN users u ON u.id=r.created_by
WHERE r.applies_through IS NULL ORDER BY r.id;

-- name: EncryptedBackupRules :many
SELECT id,literal_encrypted,key_prefix,applies_through FROM redaction_rules ORDER BY id;

-- name: AddBackupRule :one
INSERT INTO redaction_rules(name,key_prefix,literal_encrypted,created_by)
VALUES ('Regra manual',$1,''::bytea,$2) RETURNING id;

-- name: SealBackupRule :exec
UPDATE redaction_rules SET literal_encrypted=$2 WHERE id=$1;

-- name: RetireBackupRule :execrows
UPDATE redaction_rules SET applies_through=(SELECT coalesce(max(backups.id),0) FROM backups)
WHERE redaction_rules.id=$1 AND applies_through IS NULL;

-- A value masked after Claude Code already read the file may have been copied
-- into what it recorded. Remove it there too, or it would still leave by MCP.
-- name: ScrubInventory :exec
UPDATE inventory_items SET
  name=replace(name,sqlc.arg(literal)::text,sqlc.arg(mask)::text),
  attributes=replace(attributes::text,sqlc.arg(json_literal)::text,sqlc.arg(mask))::jsonb,
  presumed=replace(presumed::text,sqlc.arg(json_literal),sqlc.arg(mask))::jsonb
WHERE strpos(name,sqlc.arg(literal))>0 OR strpos(attributes::text,sqlc.arg(json_literal))>0
   OR strpos(presumed::text,sqlc.arg(json_literal))>0;

-- name: ScrubFindings :exec
UPDATE findings SET
  title=replace(title,sqlc.arg(literal)::text,sqlc.arg(mask)::text),
  category=replace(category,sqlc.arg(literal),sqlc.arg(mask)),
  description=replace(description,sqlc.arg(literal),sqlc.arg(mask)),
  impact=replace(impact,sqlc.arg(literal),sqlc.arg(mask)),
  fix_commands=replace(fix_commands,sqlc.arg(literal),sqlc.arg(mask)),
  undo_commands=replace(undo_commands,sqlc.arg(literal),sqlc.arg(mask)),
  fix_notes=replace(fix_notes,sqlc.arg(literal),sqlc.arg(mask)),
  access_risk_note=replace(access_risk_note,sqlc.arg(literal),sqlc.arg(mask))
WHERE strpos(concat_ws(E'\n',title,category,description,impact,fix_commands,undo_commands,fix_notes,access_risk_note),sqlc.arg(literal))>0;

-- name: ScrubEvidenceNotes :exec
UPDATE finding_evidences SET note=replace(note,sqlc.arg(literal)::text,sqlc.arg(mask)::text)
WHERE strpos(note,sqlc.arg(literal))>0;

-- name: ScrubAnalyses :exec
UPDATE analyses SET scope=replace(scope,sqlc.arg(literal)::text,sqlc.arg(mask)::text),
  summary=replace(summary,sqlc.arg(literal),sqlc.arg(mask)),
  not_verified=replace(not_verified,sqlc.arg(literal),sqlc.arg(mask))
WHERE strpos(concat_ws(E'\n',scope,summary,not_verified),sqlc.arg(literal))>0;

-- name: ScrubTopologyNotes :exec
WITH l AS (
  UPDATE links SET note=replace(note,sqlc.arg(literal)::text,sqlc.arg(mask)::text),
    reason=replace(reason,sqlc.arg(literal),sqlc.arg(mask))
  WHERE strpos(note,sqlc.arg(literal))>0 OR strpos(reason,sqlc.arg(literal))>0
)
UPDATE paths SET note=replace(note,sqlc.arg(literal),sqlc.arg(mask)) WHERE strpos(note,sqlc.arg(literal))>0;

-- PostgreSQL's own escaping, to search inside jsonb rendered as text.
-- name: JSONText :one
SELECT (sqlc.arg(value)::jsonb)::text AS value;
