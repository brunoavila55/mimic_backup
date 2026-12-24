-- name: FindingSource :one
SELECT d.id AS device_id,b.uploaded_at FROM backups b JOIN devices d ON b.device_id=d.id
WHERE b.id=$1 AND b.mcp_liberado AND sqlc.arg(first_line)::int >= 1
AND sqlc.arg(last_line)::int BETWEEN sqlc.arg(first_line) AND b.line_count
FOR SHARE OF b;

-- name: FindingAnalysis :one
SELECT id FROM analyses WHERE id=$1 AND token_id=$2 AND finished_at IS NULL FOR SHARE;

-- name: FindingUpsert :one
INSERT INTO findings AS f(fingerprint,analysis_id,title,description,severity,category,confidence,
 impact,fix_commands,undo_commands,fix_notes,access_risk,access_risk_note)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
ON CONFLICT (fingerprint) DO UPDATE SET
 analysis_id=excluded.analysis_id,title=excluded.title,description=excluded.description,
 severity=excluded.severity,category=excluded.category,confidence=excluded.confidence,
 impact=excluded.impact,fix_commands=excluded.fix_commands,undo_commands=excluded.undo_commands,
 fix_notes=excluded.fix_notes,access_risk=excluded.access_risk,access_risk_note=excluded.access_risk_note,
 updated_at=now()
RETURNING id,status;

-- name: FindingReopen :execrows
UPDATE findings SET status='aberto',previous_status='resolvido',status_by=NULL,
 status_at=now(),status_reason='Problema encontrado em um backup mais recente.'
WHERE id=$1 AND status='resolvido' AND status_at<sqlc.arg(latest)::timestamptz;

-- name: FindingAddDevice :exec
INSERT INTO finding_devices(finding_id,device_id) VALUES ($1,$2) ON CONFLICT DO NOTHING;

-- name: FindingAddEvidence :exec
INSERT INTO finding_evidences(finding_id,kind,backup_id,device_id,line_start,line_end,note)
SELECT $1,'config',$2,$3,$4,$5,$6 WHERE NOT EXISTS(
 SELECT 1 FROM finding_evidences WHERE finding_id=$1 AND backup_id=$2 AND line_start=$4 AND line_end=$5
);
