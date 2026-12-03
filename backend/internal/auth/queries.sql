-- name: GetUser :one
SELECT * FROM users WHERE id = $1 AND deleted_at IS NULL;

-- name: GetIdentity :one
SELECT * FROM user_identities WHERE provider = $1 AND subject = $2;

-- name: CreateUser :one
INSERT INTO users (id, display_name, email, roles)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: CreateIdentity :exec
INSERT INTO user_identities (provider, subject, user_id, email)
VALUES ($1, $2, $3, $4);

-- name: ListProviders :many
SELECT provider FROM user_identities WHERE user_id = $1 ORDER BY provider;

-- name: UpdateUserProfile :one
UPDATE users
SET display_name = COALESCE(sqlc.narg('display_name'), display_name),
    avatar_color = COALESCE(sqlc.narg('avatar_color'), avatar_color)
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: SetUserRoles :exec
UPDATE users SET roles = $2 WHERE id = $1;

-- name: AnonymiseUser :exec
-- Leaderboard rows keep pointing at the user; the name shown becomes "Deleted racer".
UPDATE users
SET display_name = 'Deleted racer', avatar_color = NULL, email = NULL,
    roles = ARRAY['player'], deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: DeleteIdentities :exec
DELETE FROM user_identities WHERE user_id = $1;

-- name: InsertRefreshToken :exec
INSERT INTO refresh_tokens (id, family_id, user_id, token_hash, device_id, expires_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetRefreshTokenForUpdate :one
SELECT * FROM refresh_tokens WHERE token_hash = $1 FOR UPDATE;

-- name: MarkRefreshTokenUsed :exec
UPDATE refresh_tokens SET used_at = now() WHERE id = $1;

-- name: RevokeRefreshFamily :exec
UPDATE refresh_tokens SET revoked_at = now() WHERE family_id = $1 AND revoked_at IS NULL;

-- name: RevokeUserRefreshTokens :exec
UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL;
