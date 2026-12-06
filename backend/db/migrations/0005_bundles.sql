-- +goose Up
-- Publishing also builds the offline race bundle (bundle form of the frozen
-- document: answers hashed with per-version salts, storage keys removed) and
-- stores the catalogue's start point. Asset URIs are presigned per download,
-- so they are not part of the stored bundle or of bundle_sha256.
-- Columns are nullable only for versions published before this migration
-- (local dev data); re-seed or republish to give them a bundle.
ALTER TABLE map_versions
    ADD COLUMN bundle        jsonb,
    ADD COLUMN bundle_sha256 text,
    ADD COLUMN bundle_bytes  bigint,
    ADD COLUMN start         geography(Point, 4326);

-- +goose Down
ALTER TABLE map_versions
    DROP COLUMN start,
    DROP COLUMN bundle_bytes,
    DROP COLUMN bundle_sha256,
    DROP COLUMN bundle;
