-- name: CreateMap :one
INSERT INTO maps (id, title, city, draft, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $5)
ON CONFLICT (id) DO NOTHING
RETURNING *;

-- name: GetMap :one
SELECT * FROM maps WHERE id = $1;

-- name: GetMapForUpdate :one
SELECT * FROM maps WHERE id = $1 FOR UPDATE;

-- name: ListMaps :many
-- Keyset pagination on id. q matches the id or title.
SELECT * FROM maps
WHERE id > sqlc.arg('after')::text
  AND (sqlc.narg('q')::text IS NULL OR id ILIKE '%' || sqlc.narg('q') || '%' OR title ILIKE '%' || sqlc.narg('q') || '%')
ORDER BY id
LIMIT sqlc.arg('lim');

-- name: SaveDraft :one
UPDATE maps
SET draft = $2, title = $3, city = $4, updated_by = $5, draft_revision = draft_revision + 1
WHERE id = $1 AND draft_revision = $6 AND archived_at IS NULL
RETURNING *;

-- name: ArchiveMap :execrows
UPDATE maps SET archived_at = now(), updated_by = $2 WHERE id = $1 AND archived_at IS NULL;

-- name: MarkPublished :exec
UPDATE maps
SET published_revision = draft_revision, updated_by = $2,
    current_version = CASE WHEN sqlc.arg('make_current')::boolean THEN sqlc.arg('version')::integer ELSE current_version END
WHERE id = $1;

-- name: SetCurrentVersion :exec
UPDATE maps SET current_version = $2, updated_by = $3 WHERE id = $1;

-- name: NextVersion :one
SELECT COALESCE(MAX(version), 0)::integer + 1 FROM map_versions WHERE map_id = $1;

-- name: InsertVersion :one
INSERT INTO map_versions (map_id, version, schema_version, document, document_sha256, release_notes, published_by,
                          bundle, bundle_sha256, bundle_bytes, start)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
        ST_SetSRID(ST_MakePoint(sqlc.arg('start_lng')::float8, sqlc.arg('start_lat')::float8), 4326)::geography)
RETURNING *;

-- name: ListVersions :many
SELECT * FROM map_versions WHERE map_id = $1 ORDER BY version DESC;

-- name: GetVersion :one
SELECT * FROM map_versions WHERE map_id = $1 AND version = $2;

-- name: SetVersionStatus :one
UPDATE map_versions SET status = $3 WHERE map_id = $1 AND version = $2 RETURNING *;

-- name: GetBundle :one
-- A version's stored bundle with what the download needs to decide 404/410.
SELECT v.map_id, v.version, v.status, v.document, v.bundle, v.bundle_sha256, v.published_at,
       m.archived_at
FROM map_versions v JOIN maps m ON m.id = v.map_id
WHERE v.map_id = $1 AND v.version = $2;

-- name: ListCatalogue :many
-- Current versions of live maps. With near, sorted by distance to the start;
-- otherwise by map id. Offset paging (the catalogue is small).
SELECT v.map_id, v.version, v.document, v.bundle_bytes,
       -- -1 when near is not given (every row ties, so the order falls back to id).
       COALESCE(ST_Distance(v.start, ST_SetSRID(ST_MakePoint(sqlc.narg('near_lng')::float8, sqlc.narg('near_lat')::float8), 4326)::geography), -1)::float8 AS distance_m
FROM maps m JOIN map_versions v ON v.map_id = m.id AND v.version = m.current_version
WHERE m.archived_at IS NULL AND v.status = 'published' AND v.bundle IS NOT NULL
  AND (sqlc.narg('city')::text IS NULL OR lower(m.city) = lower(sqlc.narg('city')::text))
ORDER BY distance_m, m.id
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: GetCatalogueEntry :one
SELECT v.map_id, v.version, v.document, v.bundle_bytes
FROM maps m JOIN map_versions v ON v.map_id = m.id AND v.version = m.current_version
WHERE m.id = $1 AND m.archived_at IS NULL AND v.status = 'published' AND v.bundle IS NOT NULL;
