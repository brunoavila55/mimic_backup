-- name: CountRecentOAuthClients :one
SELECT count(*) FROM oauth_clients WHERE created_at > now() - interval '1 hour';

-- name: CreateOAuthClient :exec
INSERT INTO oauth_clients (id, provider, redirect_uris, auth_method, secret_hash) VALUES ($1, $2, $3, $4, $5);

-- name: GetOAuthClient :one
SELECT * FROM oauth_clients WHERE id = $1;

-- name: CreateOAuthCode :exec
INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, challenge, scope, name, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: TakeOAuthCode :one
-- A code works once, even when the exchange fails.
DELETE FROM oauth_codes WHERE code_hash = $1 RETURNING *;

-- name: ReplaceOAuthConnections :exec
-- Authorizing the same app again replaces the previous connection of that user.
UPDATE mcp_tokens SET revoked_at = now() WHERE client_id = $1 AND created_by = $2 AND revoked_at IS NULL;

-- name: CreateOAuthConnection :one
INSERT INTO mcp_tokens (name, scope, created_by, client_id)
SELECT $1, $2, u.id, $3 FROM users u WHERE u.id = $4 AND u.disabled_at IS NULL
RETURNING id;

-- name: CreateOAuthToken :exec
INSERT INTO oauth_tokens (hash, token_id, kind, expires_at) VALUES ($1, $2, $3, $4);

-- name: GetOAuthRefresh :one
SELECT o.token_id, o.expires_at, o.rotated_at, t.client_id, t.scope
FROM oauth_tokens o JOIN mcp_tokens t ON t.id = o.token_id JOIN users u ON u.id = t.created_by
WHERE o.hash = $1 AND o.kind = 'refresh' AND t.revoked_at IS NULL AND u.disabled_at IS NULL
FOR UPDATE OF o;

-- name: RotateOAuthRefresh :exec
UPDATE oauth_tokens SET rotated_at = COALESCE(rotated_at, now()) WHERE hash = $1;

-- name: ExtendOAuthRefresh :exec
UPDATE oauth_tokens SET expires_at = $2 WHERE hash = $1;

-- name: RevokeOAuthConnection :exec
UPDATE mcp_tokens t SET revoked_at = now() FROM oauth_tokens o
WHERE o.hash = $1 AND t.id = o.token_id AND t.client_id = $2 AND t.revoked_at IS NULL;

-- name: CleanOAuthCodes :exec
DELETE FROM oauth_codes WHERE expires_at < now();

-- name: CleanOAuthTokens :exec
DELETE FROM oauth_tokens WHERE expires_at < now() OR rotated_at < now() - interval '30 days';

-- name: CleanOAuthClients :exec
-- Registered but never authorized.
DELETE FROM oauth_clients c WHERE c.created_at < now() - interval '7 days'
  AND NOT EXISTS (SELECT 1 FROM mcp_tokens t WHERE t.client_id = c.id);
