-- name: CreateMCPToken :one
INSERT INTO mcp_tokens (name, token_hash, scope, created_by) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: ListMCPTokens :many
SELECT t.id, t.name, t.scope, t.created_at, t.last_used_at, t.revoked_at, t.created_by, u.name AS created_by_name, c.provider
FROM mcp_tokens t JOIN users u ON u.id = t.created_by LEFT JOIN oauth_clients c ON c.id = t.client_id
ORDER BY t.revoked_at IS NOT NULL, t.created_at DESC;

-- name: RevokeMCPToken :execrows
-- People close their own connections. Administrators can close any.
UPDATE mcp_tokens SET revoked_at = now()
WHERE id = $1 AND revoked_at IS NULL AND (created_by = sqlc.arg(user_id) OR sqlc.arg(any_owner)::boolean);

-- name: UseMCPToken :one
-- Accepts a fixed token or an access token of a web connection. The connection never does more
-- than its owner can do now: deleted users are refused and read-only roles cannot write.
UPDATE mcp_tokens t SET last_used_at = now()
FROM users u
WHERE u.id = t.created_by AND u.disabled_at IS NULL AND t.revoked_at IS NULL
  AND t.id = (
    SELECT m.id FROM mcp_tokens m WHERE m.token_hash = $1
    UNION ALL
    SELECT o.token_id FROM oauth_tokens o WHERE o.hash = $1 AND o.kind = 'access' AND o.expires_at > now()
  )
RETURNING t.id, t.name, (CASE WHEN u.role IN ('Administrator','Operator') THEN t.scope ELSE 'read' END)::text AS scope;
