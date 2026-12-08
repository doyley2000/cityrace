-- name: CreateRace :one
INSERT INTO races (id, map_id, map_version, team_id, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: GetRace :one
SELECT * FROM races WHERE id = $1;

-- name: GetRaceForUpdate :one
SELECT * FROM races WHERE id = $1 FOR UPDATE;

-- name: StartRace :one
UPDATE races SET status = 'in_progress', started_at = $2, time_limit_at = $3 WHERE id = $1 RETURNING *;

-- name: CloseRace :one
UPDATE races SET status = $2, finished_at = $3 WHERE id = $1 RETURNING *;

-- name: AddParticipant :exec
INSERT INTO race_participants (race_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListParticipants :many
SELECT user_id FROM race_participants WHERE race_id = $1 ORDER BY user_id;

-- name: OpenSoloRace :one
SELECT id FROM races
WHERE created_by = $1 AND map_id = $2 AND team_id IS NULL AND status IN ('lobby', 'in_progress')
LIMIT 1;

-- name: GetVersionForRace :one
SELECT v.status, v.document, v.bundle_sha256, m.archived_at, m.title
FROM map_versions v JOIN maps m ON m.id = v.map_id
WHERE v.map_id = $1 AND v.version = $2;

-- name: SetState :exec
UPDATE races SET state = $2 WHERE id = $1;

-- name: MarkAllSeen :exec
-- Everyone is present at the start; from here presence comes from sync and pins.
UPDATE race_participants SET last_seen_at = $2 WHERE race_id = $1;

-- name: ListViolations :many
SELECT id, user_id, activity, action, started_ms, duration_seconds, penalty_seconds
FROM race_violations WHERE race_id = $1 ORDER BY started_ms, id;

-- name: ListOverdueRaces :many
-- Races of a racer that are still marked in progress although their time limit has passed.
SELECT r.id FROM races r
WHERE r.status = 'in_progress' AND r.time_limit_at <= @now
  AND (r.created_by = @user_id OR EXISTS (SELECT 1 FROM race_participants p WHERE p.race_id = r.id AND p.user_id = @user_id));

-- name: ListRacesOfUser :many
-- A racer's history, newest first. The cursor is the id of the last race of the page before.
SELECT r.* FROM races r
WHERE (r.created_by = @user_id OR EXISTS (SELECT 1 FROM race_participants p WHERE p.race_id = r.id AND p.user_id = @user_id))
  AND (sqlc.narg('status')::text IS NULL OR r.status = sqlc.narg('status'))
  AND (sqlc.narg('after')::uuid IS NULL
       OR (r.created_at, r.id) < (SELECT c.created_at, c.id FROM races c WHERE c.id = sqlc.narg('after')))
ORDER BY r.created_at DESC, r.id DESC
LIMIT @lim;
