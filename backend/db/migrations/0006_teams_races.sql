-- +goose Up
-- Teams are per map. A team sits in the lobby until its captain starts a race;
-- the invite code is how members join (QR / universal link carry the same code).
CREATE TABLE teams (
    id           uuid        PRIMARY KEY,
    map_id       text        NOT NULL REFERENCES maps (id),
    name         text        NOT NULL CHECK (char_length(name) BETWEEN 2 AND 40),
    invite_code  text        NOT NULL UNIQUE CHECK (invite_code ~ '^[0-9A-HJKMNP-TV-Z]{6}$'),
    status       text        NOT NULL DEFAULT 'lobby' CHECK (status IN ('lobby', 'racing', 'finished', 'disbanded')),
    max_size     integer     NOT NULL CHECK (max_size BETWEEN 1 AND 10),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE team_members (
    team_id              uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    user_id              uuid        NOT NULL REFERENCES users (id),
    role                 text        NOT NULL CHECK (role IN ('captain', 'member')),
    ready                boolean     NOT NULL DEFAULT false,
    -- bundle_sha256 the member verified when they marked ready; start checks it
    -- against the race's pinned version.
    ready_bundle_sha256  text,
    joined_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (team_id, user_id)
);
CREATE INDEX team_members_user ON team_members (user_id);

-- A race pins (map_id, map_version). Solo races have no team. state is the
-- server-derived progress snapshot (filled by sync, B5).
CREATE TABLE races (
    id             uuid        PRIMARY KEY,
    map_id         text        NOT NULL,
    map_version    integer     NOT NULL,
    team_id        uuid        REFERENCES teams (id),
    created_by     uuid        NOT NULL REFERENCES users (id),
    status         text        NOT NULL DEFAULT 'lobby'
                               CHECK (status IN ('lobby', 'in_progress', 'finished', 'abandoned', 'timed_out')),
    started_at     timestamptz,
    finished_at    timestamptz,
    time_limit_at  timestamptz,
    state          jsonb,
    created_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (map_id, map_version) REFERENCES map_versions (map_id, version)
);
-- One open (lobby or running) race per team.
CREATE UNIQUE INDEX races_one_open_per_team ON races (team_id) WHERE status IN ('lobby', 'in_progress');
CREATE INDEX races_created_by ON races (created_by, created_at DESC);

-- Who raced: the creator for solo, the team as it was at start.
CREATE TABLE race_participants (
    race_id  uuid NOT NULL REFERENCES races (id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users (id),
    PRIMARY KEY (race_id, user_id)
);
CREATE INDEX race_participants_user ON race_participants (user_id);

-- Idempotency-Key replay: the key names the resource the first call produced.
CREATE TABLE idempotency_keys (
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key          uuid        NOT NULL,
    operation    text        NOT NULL,
    resource_id  uuid        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key, operation)
);

-- +goose Down
DROP TABLE idempotency_keys;
DROP TABLE race_participants;
DROP TABLE races;
DROP TABLE team_members;
DROP TABLE teams;
