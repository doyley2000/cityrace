-- name: GetMedia :one
SELECT media_id, race_id, user_id, kind, mime_type, bytes, sha256, storage_key, status FROM race_media WHERE media_id = $1;

-- name: CreateMedia :exec
INSERT INTO race_media (media_id, race_id, user_id, kind, mime_type, bytes, sha256, stop_id, captured_at, location, storage_key)
VALUES (@media_id, @race_id, @user_id, @kind, @mime_type, @bytes, @sha256, @stop_id, @captured_at,
        CASE WHEN @has_location::bool THEN ST_SetSRID(ST_MakePoint(@lng::float8, @lat::float8), 4326)::geography END,
        @storage_key);

-- name: MarkUploaded :exec
UPDATE race_media SET status = 'uploaded' WHERE media_id = $1 AND status = 'pending';

-- name: ListDeletedUsersMedia :many
-- Photos of accounts that have been deleted, oldest first, for the purge.
SELECT m.media_id, m.storage_key FROM race_media m JOIN users u ON u.id = m.user_id
WHERE u.deleted_at IS NOT NULL
ORDER BY m.created_at, m.media_id
LIMIT @lim;

-- name: DeleteMedia :exec
DELETE FROM race_media WHERE media_id = $1;
