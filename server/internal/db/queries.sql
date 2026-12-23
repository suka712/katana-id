-- name: CreateUser :one
INSERT INTO users (username, email)
VALUES ($1, $2)
RETURNING *;

-- name: CreateOTP :exec
INSERT INTO otps (email, otp, expires_at)
VALUES ($1, $2, $3);

-- name: CreateSession :one
INSERT INTO sessions (email, expires_at)
VALUES ($1, $2)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1 LIMIT 1;

-- name: GetOTPByEmail :one
SELECT * FROM otps WHERE email = $1 AND expires_at > NOW() ORDER BY expires_at DESC LIMIT 1;

-- name: DeleteOTPsByEmail :exec
DELETE FROM otps WHERE email = $1;

-- name: CreateProvider :one
INSERT INTO providers (user_id, provider_name, provider_account_id)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetSession :one
SELECT * FROM sessions WHERE token = $1 AND expires_at > NOW();

-- name: DeleteSessionByToken :exec
DELETE FROM sessions WHERE token = $1;

-- name: LockUserByEmail :one
SELECT id FROM users WHERE email = $1 FOR UPDATE;

-- name: CountActiveAPIKeys :one
SELECT COUNT(*) FROM api_keys WHERE user_id = $1 AND revoked_at IS NULL;

-- name: CreateAPIKey :one
INSERT INTO api_keys (user_id, name, prefix, key_hash)
VALUES ($1, $2, $3, $4)
RETURNING id, name, prefix, daily_limit, created_at;

-- name: ListAPIKeys :many
SELECT k.id, k.name, k.prefix, k.daily_limit, k.created_at, k.last_used_at
FROM api_keys k JOIN users u ON u.id = k.user_id
WHERE u.email = $1 AND k.revoked_at IS NULL
ORDER BY k.created_at DESC;

-- name: RevokeAPIKey :execrows
UPDATE api_keys k SET revoked_at = NOW()
FROM users u
WHERE k.id = $1 AND u.id = k.user_id AND u.email = $2 AND k.revoked_at IS NULL;

-- name: GetActiveAPIKey :one
SELECT id, user_id, daily_limit FROM api_keys WHERE key_hash = $1 AND revoked_at IS NULL;

-- name: TouchAPIKey :exec
UPDATE api_keys SET last_used_at = NOW()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '1 minute');

-- name: CountActiveGrants :one
SELECT COUNT(*) FROM agent_grants WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > NOW();

-- name: CreateGrant :one
INSERT INTO agent_grants (user_id, agent_id, scopes, audiences, prefix, secret_hash, expires_at, workload)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, agent_id, scopes, audiences, prefix, created_at, expires_at, workload;

-- name: ListGrants :many
SELECT g.id, g.agent_id, g.scopes, g.audiences, g.prefix, g.created_at, g.expires_at, g.workload
FROM agent_grants g JOIN users u ON u.id = g.user_id
WHERE u.email = $1 AND g.revoked_at IS NULL AND g.expires_at > NOW()
ORDER BY g.created_at DESC;

-- name: RevokeGrant :one
UPDATE agent_grants g SET revoked_at = NOW()
FROM users u
WHERE g.id = $1 AND u.id = g.user_id AND u.email = $2 AND g.revoked_at IS NULL
RETURNING g.user_id;

-- name: GetLiveGrant :one
SELECT id, user_id, agent_id, scopes, audiences, expires_at, workload FROM agent_grants
WHERE secret_hash = $1 AND revoked_at IS NULL AND expires_at > NOW();

-- name: CreateRevocation :one
-- Returns no row when the token was already revoked.
INSERT INTO agent_revocations (user_id, kind, target, cutoff)
VALUES ($1, $2, $3, $4)
ON CONFLICT (target) WHERE kind = 'token' DO NOTHING
RETURNING id;

-- name: RecentRevocations :many
SELECT id, user_id, kind, target, cutoff, created_at FROM agent_revocations
WHERE created_at > $1
ORDER BY created_at;
