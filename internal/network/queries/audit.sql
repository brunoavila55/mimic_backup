-- name: InsertAudit :exec
INSERT INTO audit_log (user_id, token_id, action, target, detail) VALUES ($1, $2, $3, $4, $5);

-- name: ListAudit :many
SELECT a.id, a.at, a.action, a.target, a.detail, u.name AS user_name, t.name AS token_name
FROM audit_log a LEFT JOIN users u ON u.id = a.user_id LEFT JOIN mcp_tokens t ON t.id = a.token_id
WHERE (sqlc.narg(before_id)::bigint IS NULL OR a.id < sqlc.narg(before_id))
ORDER BY a.id DESC LIMIT $1;
