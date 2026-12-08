-- name: InsertEntry :exec
INSERT INTO leaderboard_entries (race_id, map_id, map_version, division, team_id, user_id, member_count,
                                 adjusted_elapsed_seconds, raw_elapsed_seconds, penalty_seconds, finished_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (race_id) DO UPDATE
SET adjusted_elapsed_seconds = EXCLUDED.adjusted_elapsed_seconds, raw_elapsed_seconds = EXCLUDED.raw_elapsed_seconds,
    penalty_seconds = EXCLUDED.penalty_seconds, finished_at = EXCLUDED.finished_at;

-- name: DeleteEntry :exec
DELETE FROM leaderboard_entries WHERE race_id = $1;

-- name: Board :many
-- Ranked page. division '' means solo and team rank together.
WITH ranked AS (
    SELECT e.race_id, e.team_id, e.user_id, e.member_count, e.adjusted_elapsed_seconds, e.raw_elapsed_seconds,
           e.penalty_seconds, e.finished_at,
           row_number() OVER (ORDER BY e.adjusted_elapsed_seconds,
                                       CASE WHEN @by_penalties::bool THEN e.penalty_seconds ELSE 0 END,
                                       e.finished_at, e.race_id) AS rank,
           count(*) OVER () AS total
    FROM leaderboard_entries e
    WHERE e.map_id = @map_id AND e.map_version = @map_version
      AND (@division::text = '' OR e.division = @division::text)
      AND e.finished_at >= @since
)
SELECT r.race_id, r.member_count, r.adjusted_elapsed_seconds, r.raw_elapsed_seconds, r.penalty_seconds, r.finished_at,
       r.rank::bigint AS rank, r.total::bigint AS total, COALESCE(t.name, u.display_name, '')::text AS name
FROM ranked r
LEFT JOIN teams t ON t.id = r.team_id
LEFT JOIN users u ON u.id = r.user_id
ORDER BY r.rank
OFFSET @skip::int LIMIT @take::int;

-- name: Best :one
-- The best-ranked entry among the given races (the caller's races, or one race).
WITH ranked AS (
    SELECT e.race_id, e.team_id, e.user_id, e.member_count, e.adjusted_elapsed_seconds, e.raw_elapsed_seconds,
           e.penalty_seconds, e.finished_at,
           row_number() OVER (ORDER BY e.adjusted_elapsed_seconds,
                                       CASE WHEN @by_penalties::bool THEN e.penalty_seconds ELSE 0 END,
                                       e.finished_at, e.race_id) AS rank
    FROM leaderboard_entries e
    WHERE e.map_id = @map_id AND e.map_version = @map_version
      AND (@division::text = '' OR e.division = @division::text)
      AND e.finished_at >= @since
)
SELECT r.race_id, r.member_count, r.adjusted_elapsed_seconds, r.raw_elapsed_seconds, r.penalty_seconds, r.finished_at,
       r.rank::bigint AS rank, COALESCE(t.name, u.display_name, '')::text AS name
FROM ranked r
LEFT JOIN teams t ON t.id = r.team_id
LEFT JOIN users u ON u.id = r.user_id
WHERE r.race_id = ANY(@races::uuid[])
ORDER BY r.rank
LIMIT 1;

-- name: RacesOf :many
SELECT race_id FROM race_participants WHERE user_id = $1;

-- name: Entry :one
SELECT map_id, map_version, division FROM leaderboard_entries WHERE race_id = $1;

-- name: BoardVersion :one
-- The version a board is for (the map's current one unless asked), with its rules.
SELECT v.version, v.document
FROM maps m JOIN map_versions v ON v.map_id = m.id
WHERE m.id = @map_id AND v.version = COALESCE(sqlc.narg('version')::int, m.current_version);
