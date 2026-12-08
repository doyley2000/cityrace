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

-- name: InsertBreadcrumbs :execrows
-- Optional values travel as NaN (steps: -1) because array elements cannot be NULL here.
INSERT INTO race_breadcrumbs (race_id, user_id, t_ms, location, acc_m, alt_m, spd_mps, hdg_deg)
SELECT @race_id, @user_id, b.t, ST_SetSRID(ST_MakePoint(b.lng, b.lat), 4326)::geography, b.acc, NULLIF(b.alt, 'NaN'::real), NULLIF(b.spd, 'NaN'::real), NULLIF(b.hdg, 'NaN'::real)
FROM (SELECT unnest(@t::bigint[]) AS t, unnest(@lat::float8[]) AS lat, unnest(@lng::float8[]) AS lng,
             unnest(@acc::real[]) AS acc, unnest(@alt::real[]) AS alt, unnest(@spd::real[]) AS spd, unnest(@hdg::real[]) AS hdg) b
ON CONFLICT DO NOTHING;

-- name: InsertMotion :execrows
INSERT INTO race_motion (race_id, user_id, t_start_ms, t_end_ms, activity, confidence, steps)
SELECT @race_id, @user_id, m.t_start, m.t_end, m.activity, m.confidence, NULLIF(m.steps, -1)
FROM (SELECT unnest(@t_start::bigint[]) AS t_start, unnest(@t_end::bigint[]) AS t_end, unnest(@activity::text[]) AS activity,
             unnest(@confidence::text[]) AS confidence, unnest(@steps::int[]) AS steps) m
ON CONFLICT DO NOTHING;

-- name: Motion :many
SELECT t_start_ms, t_end_ms, activity, confidence FROM race_motion
WHERE race_id = $1 AND user_id = $2 ORDER BY t_start_ms;

-- name: Breadcrumbs :many
SELECT t_ms, ST_Y(location::geometry)::float8 AS lat, ST_X(location::geometry)::float8 AS lng FROM race_breadcrumbs
WHERE race_id = $1 AND user_id = $2 ORDER BY t_ms;

-- name: ClearViolations :exec
DELETE FROM race_violations WHERE race_id = $1 AND user_id = $2;

-- name: InsertViolation :exec
INSERT INTO race_violations (id, race_id, user_id, rule_index, activity, action, started_ms, duration_seconds, penalty_seconds)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: AnyDisqualifying :one
SELECT EXISTS (SELECT 1 FROM race_violations WHERE race_id = $1 AND action = 'disqualify_leaderboard');

-- name: SetDisqualified :exec
UPDATE races SET disqualified = $2 WHERE id = $1;

-- name: PurgeBreadcrumbs :execrows
-- Telemetry is kept for rules.telemetry.retain_days (schema default 90) after the race ended.
DELETE FROM race_breadcrumbs b
USING races r, map_versions v
WHERE b.race_id = r.id AND v.map_id = r.map_id AND v.version = r.map_version
  AND COALESCE(r.finished_at, r.time_limit_at, r.started_at, r.created_at)
      + make_interval(days => COALESCE((v.document #>> '{rules,telemetry,retain_days}')::int, 90)) < @now::timestamptz;

-- name: PurgeMotion :execrows
DELETE FROM race_motion m
USING races r, map_versions v
WHERE m.race_id = r.id AND v.map_id = r.map_id AND v.version = r.map_version
  AND COALESCE(r.finished_at, r.time_limit_at, r.started_at, r.created_at)
      + make_interval(days => COALESCE((v.document #>> '{rules,telemetry,retain_days}')::int, 90)) < @now::timestamptz;

-- name: PurgeLastLocations :execrows
-- The last live-pin position goes with the breadcrumbs.
UPDATE race_participants p SET last_location = NULL, last_location_at = NULL
FROM races r, map_versions v
WHERE p.race_id = r.id AND v.map_id = r.map_id AND v.version = r.map_version AND p.last_location IS NOT NULL
  AND COALESCE(r.finished_at, r.time_limit_at, r.started_at, r.created_at)
      + make_interval(days => COALESCE((v.document #>> '{rules,telemetry,retain_days}')::int, 90)) < @now::timestamptz;

-- name: PurgeDeletedBreadcrumbs :execrows
-- A deleted account's telemetry goes at the next purge, whatever the map's retention.
DELETE FROM race_breadcrumbs b USING users u WHERE b.user_id = u.id AND u.deleted_at IS NOT NULL;

-- name: PurgeDeletedMotion :execrows
DELETE FROM race_motion m USING users u WHERE m.user_id = u.id AND u.deleted_at IS NOT NULL;

-- name: PurgeDeletedLastLocations :execrows
UPDATE race_participants p SET last_location = NULL, last_location_at = NULL
FROM users u
WHERE p.user_id = u.id AND u.deleted_at IS NOT NULL AND p.last_location IS NOT NULL;
