-- name: CreateTeam :one
INSERT INTO teams (id, map_id, name, invite_code, max_size) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: GetTeam :one
SELECT * FROM teams WHERE id = $1;

-- name: GetTeamForUpdate :one
SELECT * FROM teams WHERE id = $1 FOR UPDATE;

-- name: GetTeamByCodeForUpdate :one
SELECT * FROM teams WHERE invite_code = $1 FOR UPDATE;

-- name: SetInviteCode :exec
UPDATE teams SET invite_code = $2 WHERE id = $1;

-- name: SetTeamStatus :exec
UPDATE teams SET status = $2 WHERE id = $1;

-- name: AddMember :exec
INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, $3);

-- name: RemoveMember :execrows
DELETE FROM team_members WHERE team_id = $1 AND user_id = $2;

-- name: SetMemberRole :exec
UPDATE team_members SET role = $3 WHERE team_id = $1 AND user_id = $2;

-- name: SetMemberReady :exec
UPDATE team_members SET ready = $3, ready_bundle_sha256 = $4 WHERE team_id = $1 AND user_id = $2;

-- name: ResetReady :exec
UPDATE team_members SET ready = false, ready_bundle_sha256 = NULL WHERE team_id = $1;

-- name: ListMembers :many
SELECT tm.*, u.display_name, u.avatar_color
FROM team_members tm JOIN users u ON u.id = tm.user_id
WHERE tm.team_id = $1
ORDER BY tm.joined_at, tm.user_id;

-- name: ActiveTeamForUser :one
-- The caller's open team (lobby or racing) for a map, if any.
SELECT t.id FROM teams t JOIN team_members tm ON tm.team_id = t.id
WHERE tm.user_id = $1 AND t.map_id = $2 AND t.status IN ('lobby', 'racing')
LIMIT 1;

-- name: OpenRaceForTeam :one
SELECT id, map_version FROM races WHERE team_id = $1 AND status IN ('lobby', 'in_progress');

-- name: CurrentVersionRules :one
-- The map's current published version with the team rules needed for a lobby.
SELECT v.version, v.bundle_sha256, (v.document #> '{rules,team}')::jsonb AS team_rules
FROM maps m JOIN map_versions v ON v.map_id = m.id AND v.version = m.current_version
WHERE m.id = $1 AND m.archived_at IS NULL AND v.status = 'published';

-- name: VersionBundleSHA :one
SELECT bundle_sha256 FROM map_versions WHERE map_id = $1 AND version = $2;

-- name: GetIdempotent :one
SELECT resource_id FROM idempotency_keys
WHERE user_id = $1 AND key = $2 AND operation = $3 AND created_at > now() - interval '24 hours';

-- name: PutIdempotent :exec
INSERT INTO idempotency_keys (user_id, key, operation, resource_id) VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, key, operation) DO UPDATE SET resource_id = EXCLUDED.resource_id, created_at = now();
