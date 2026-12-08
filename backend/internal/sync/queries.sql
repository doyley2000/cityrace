-- name: KnownEvents :many
SELECT event_id FROM race_events WHERE event_id = ANY(@ids::uuid[]);

-- name: InsertEvent :one
INSERT INTO race_events (event_id, race_id, user_id, device_id, batch_id, type, monotonic_ms, payload, rejected_code)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING seq;

-- name: LastSeq :one
SELECT COALESCE(max(seq), 0)::bigint FROM race_events WHERE race_id = $1;

-- name: Presence :many
SELECT user_id, device_id, last_seen_at,
       (last_location IS NOT NULL)::bool AS has_location,
       COALESCE(ST_Y(last_location::geometry), 0)::float8 AS lat,
       COALESCE(ST_X(last_location::geometry), 0)::float8 AS lng,
       last_location_at
FROM race_participants WHERE race_id = $1 ORDER BY user_id;

-- name: Touch :exec
UPDATE race_participants SET device_id = $3, last_seen_at = $4 WHERE race_id = $1 AND user_id = $2;

-- name: SetLocation :exec
UPDATE race_participants
SET last_location = ST_SetSRID(ST_MakePoint(@lng::float8, @lat::float8), 4326)::geography, last_location_at = @at
WHERE race_id = @race_id AND user_id = @user_id;

-- name: SaveState :exec
UPDATE races SET state = $2 WHERE id = $1;

-- name: SetOutcome :exec
UPDATE races SET status = $2, finished_at = $3 WHERE id = $1;

-- name: SeenAt :exec
-- A live pin: the racer is heard from and located without a sync.
UPDATE race_participants
SET last_seen_at = @at, last_location_at = @at,
    last_location = ST_SetSRID(ST_MakePoint(@lng::float8, @lat::float8), 4326)::geography
WHERE race_id = @race_id AND user_id = @user_id;
