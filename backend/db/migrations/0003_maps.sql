-- +goose Up
-- A map is a slug plus one working draft. Publishing freezes the draft into an
-- immutable map_versions row; races and leaderboards pin (map_id, version).
CREATE TABLE maps (
    id                  text        PRIMARY KEY CHECK (id ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND char_length(id) <= 64),
    -- Denormalised from the draft for lists and search; refreshed on every save.
    title               text        NOT NULL,
    city                text,
    draft               jsonb       NOT NULL,
    -- Optimistic concurrency: the ETag is derived from this and bumps on every save.
    draft_revision      integer     NOT NULL DEFAULT 1,
    -- draft_revision that was last published; differs from draft_revision when the draft has unpublished changes.
    published_revision  integer,
    current_version     integer,
    archived_at         timestamptz,
    created_by          uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_by          uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER maps_updated_at BEFORE UPDATE ON maps
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE map_versions (
    map_id           text        NOT NULL REFERENCES maps (id),
    version          integer     NOT NULL CHECK (version >= 1),
    -- 'current' is not stored: it is maps.current_version.
    status           text        NOT NULL DEFAULT 'published' CHECK (status IN ('published', 'retired')),
    schema_version   text        NOT NULL,
    document         jsonb       NOT NULL, -- authoring form, plaintext answers; never sent to players
    document_sha256  text        NOT NULL,
    release_notes    text,
    published_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    published_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (map_id, version)
);

ALTER TABLE maps ADD CONSTRAINT maps_current_version_fk
    FOREIGN KEY (id, current_version) REFERENCES map_versions (map_id, version) DEFERRABLE INITIALLY DEFERRED;

-- +goose Down
ALTER TABLE maps DROP CONSTRAINT maps_current_version_fk;
DROP TABLE map_versions;
DROP TABLE maps;
