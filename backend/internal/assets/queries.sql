-- name: CreateUpload :one
INSERT INTO asset_uploads (id, map_id, asset_id, kind, mime_type, bytes, declared_sha256, storage_key, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetUpload :one
SELECT * FROM asset_uploads WHERE id = $1;

-- name: MarkReady :one
UPDATE asset_uploads SET status = 'ready', sha256 = $2, completed_at = now()
WHERE id = $1 AND status = 'pending'
RETURNING *;

-- name: ReadyByKeys :many
-- Verified uploads for the given storage keys (publish freezes bytes + sha256 from these).
SELECT * FROM asset_uploads WHERE storage_key = ANY(sqlc.arg('keys')::text[]) AND status = 'ready';
