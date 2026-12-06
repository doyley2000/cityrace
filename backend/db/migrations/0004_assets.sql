-- +goose Up
-- One row per upload slot. The editor PUTs bytes straight to object storage,
-- then completes the upload; the server checks size, MIME sniffing and sha256
-- before the row turns ready. Each upload gets its own storage key, so a
-- published version keeps pointing at the bytes it was published with even if
-- the asset is replaced later.
CREATE TABLE asset_uploads (
    id               uuid        PRIMARY KEY,
    map_id           text        NOT NULL CHECK (map_id ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND char_length(map_id) <= 64),
    asset_id         text        NOT NULL CHECK (asset_id ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND char_length(asset_id) <= 64),
    kind             text        NOT NULL,
    mime_type        text        NOT NULL,
    bytes            bigint      NOT NULL CHECK (bytes > 0),
    declared_sha256  text,
    storage_key      text        NOT NULL UNIQUE,
    status           text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready')),
    sha256           text,       -- verified on completion
    created_by       uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    completed_at     timestamptz,
    CHECK (status = 'pending' OR (sha256 IS NOT NULL AND completed_at IS NOT NULL))
);
CREATE INDEX asset_uploads_map ON asset_uploads (map_id, asset_id);

-- +goose Down
DROP TABLE asset_uploads;
