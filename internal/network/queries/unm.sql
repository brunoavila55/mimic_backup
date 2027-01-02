-- name: GetUNMSettings :one
SELECT enabled, allowed, public_ip, password_hash, keep_days, max_gb FROM unm_settings;

-- name: SaveUNMSettings :exec
UPDATE unm_settings SET enabled = $1, allowed = $2, public_ip = $3, password_hash = $4, keep_days = $5, max_gb = $6;

-- name: InsertUNMFile :one
INSERT INTO unm_files (path, size, sha256, blob, kind, from_ip) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id;

-- name: RenameUNMFile :execrows
UPDATE unm_files SET path = $2 WHERE id = $1;

-- name: EqualUNMFile :one
SELECT blob FROM unm_files WHERE sha256 = $1 ORDER BY id LIMIT 1;

-- name: GetUNMFile :one
SELECT * FROM unm_files WHERE id = $1;

-- name: ListUNMFiles :many
-- repeated: the same content had already arrived.
SELECT f.id, f.path, f.size, f.kind, f.from_ip, f.received_at,
  EXISTS (SELECT 1 FROM unm_files o WHERE o.sha256 = f.sha256 AND o.id < f.id) AS repeated
FROM unm_files f ORDER BY f.id DESC LIMIT $1;

-- name: UNMTotals :one
SELECT (SELECT count(*) FROM unm_files)::bigint AS files,
  (SELECT COALESCE(sum(size), 0) FROM (SELECT DISTINCT ON (blob) size FROM unm_files) b)::bigint AS bytes;

-- name: DeleteUNMFile :one
DELETE FROM unm_files WHERE id = $1 RETURNING path, blob;

-- name: DeleteOldUNMFiles :many
-- Counts from the last file that arrived, so nothing is deleted when UNM2000 stops sending.
DELETE FROM unm_files WHERE received_at < (SELECT max(received_at) FROM unm_files) - make_interval(days => (SELECT keep_days FROM unm_settings)) RETURNING blob;

-- name: UNMBlobUsed :one
SELECT EXISTS (SELECT 1 FROM unm_files WHERE blob = $1);
