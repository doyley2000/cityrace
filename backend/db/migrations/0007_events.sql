-- +goose Up
-- The append-only event log behind sync. Every event a device uploads lands
-- here exactly once (event_id is the idempotency key), with its final verdict.
CREATE TABLE race_events (
    seq            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id       uuid        NOT NULL UNIQUE,
    race_id        uuid        NOT NULL REFERENCES races (id) ON DELETE CASCADE,
    user_id        uuid        NOT NULL REFERENCES users (id),
    device_id      uuid        NOT NULL,
    batch_id       uuid        NOT NULL,
    type           text        NOT NULL,
    monotonic_ms   bigint      NOT NULL,
    payload        jsonb       NOT NULL,
    rejected_code  text,
    received_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX race_events_race ON race_events (race_id, seq);

-- Presence for team rules: the device a racer syncs from, when they were last
-- heard from and where they last were.
ALTER TABLE race_participants
    ADD COLUMN device_id         uuid,
    ADD COLUMN last_seen_at      timestamptz,
    ADD COLUMN last_location     geography(Point, 4326),
    ADD COLUMN last_location_at  timestamptz;

-- +goose Down
ALTER TABLE race_participants
    DROP COLUMN last_location_at,
    DROP COLUMN last_location,
    DROP COLUMN last_seen_at,
    DROP COLUMN device_id;
DROP TABLE race_events;
