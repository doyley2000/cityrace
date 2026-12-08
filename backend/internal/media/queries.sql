-- name: GetMedia :one
SELECT media_id, race_id, user_id, kind, mime_type, bytes, sha256, storage_key, status FROM race_media WHERE media_id = $1;

-- name: CreateMedia :exec
INSERT INTO race_media (media_id, race_id, user_id, kind, mime_type, bytes, sha256, stop_id, captured_at, location, storage_key)
VALUES (@media_id, @race_id, @user_id, @kind, @mime_type, @bytes, @sha256, @stop_id, @captured_at,
        CASE WHEN @has_location::bool THEN ST_SetSRID(ST_MakePoint(@lng::float8, @lat::float8), 4326)::geography END,
        @storage_key);

-- name: MarkUploaded :exec
UPDATE race_media SET status = 'uploaded' WHERE media_id = $1 AND status = 'pending';
