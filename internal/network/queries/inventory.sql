-- name: InventoryEvidence :one
SELECT masked_text,line_count FROM backups
WHERE id=$1 AND device_id IS NOT NULL AND mcp_liberado FOR SHARE;

-- name: InventorySave :exec
INSERT INTO inventory_items(backup_id,kind,name,attributes,presumed,line_start,line_end)
VALUES($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT(backup_id,kind,name,line_start) DO UPDATE
SET attributes=excluded.attributes,presumed=excluded.presumed,
    line_end=excluded.line_end,updated_at=now();
