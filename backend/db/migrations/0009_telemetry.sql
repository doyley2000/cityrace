-- +goose Up
-- Movement telemetry uploaded by sync. Breadcrumbs and motion segments are
-- keyed so a re-sent batch stores nothing twice. Retention is
-- rules.telemetry.retain_days (purge job: B9).
CREATE TABLE race_breadcrumbs (
    race_id   uuid    NOT NULL REFERENCES races (id) ON DELETE CASCADE,
    user_id   uuid    NOT NULL REFERENCES users (id),
    t_ms      bigint  NOT NULL,
    location  geography(Point, 4326) NOT NULL,
    acc_m     real    NOT NULL,
    alt_m     real,
    spd_mps   real,
    hdg_deg   real,
    PRIMARY KEY (race_id, user_id, t_ms)
);

CREATE TABLE race_motion (
    race_id     uuid    NOT NULL REFERENCES races (id) ON DELETE CASCADE,
    user_id     uuid    NOT NULL REFERENCES users (id),
    t_start_ms  bigint  NOT NULL,
    t_end_ms    bigint  NOT NULL,
    activity    text    NOT NULL,
    confidence  text    NOT NULL CHECK (confidence IN ('low', 'medium', 'high')),
    steps       integer,
    PRIMARY KEY (race_id, user_id, t_start_ms, activity)
);

-- Every time a movement rule fired, re-derived from all of a racer's telemetry.
CREATE TABLE race_violations (
    id                uuid    PRIMARY KEY,
    race_id           uuid    NOT NULL REFERENCES races (id) ON DELETE CASCADE,
    user_id           uuid    NOT NULL REFERENCES users (id),
    rule_index        integer NOT NULL,
    activity          text    NOT NULL,
    action            text    NOT NULL CHECK (action IN ('warn', 'time_penalty', 'disqualify_leaderboard')),
    started_ms        bigint  NOT NULL,
    duration_seconds  integer NOT NULL,
    penalty_seconds   integer NOT NULL DEFAULT 0
);
CREATE INDEX race_violations_race ON race_violations (race_id, started_ms);

ALTER TABLE races ADD COLUMN disqualified boolean NOT NULL DEFAULT false;

-- Photos taken during a race (challenge photos, manual check-in evidence).
-- media_id is chosen by the client so events can reference it before upload.
CREATE TABLE race_media (
    media_id     uuid        PRIMARY KEY,
    race_id      uuid        NOT NULL REFERENCES races (id) ON DELETE CASCADE,
    user_id      uuid        NOT NULL REFERENCES users (id),
    kind         text        NOT NULL CHECK (kind IN ('challenge_photo', 'checkin_evidence')),
    mime_type    text        NOT NULL,
    bytes        bigint      NOT NULL,
    sha256       text,
    stop_id      text,
    captured_at  timestamptz NOT NULL,
    location     geography(Point, 4326),
    storage_key  text        NOT NULL,
    status       text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'uploaded')),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX race_media_race ON race_media (race_id);

-- +goose Down
DROP TABLE race_media;
ALTER TABLE races DROP COLUMN disqualified;
DROP TABLE race_violations;
DROP TABLE race_motion;
DROP TABLE race_breadcrumbs;
