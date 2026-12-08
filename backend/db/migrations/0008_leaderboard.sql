-- +goose Up
-- One row per finished, eligible race. Scores are copied from the race when it
-- finishes so ranking is an index scan; names are joined at read time, so a
-- deleted account shows as "Deleted racer" without touching these rows.
CREATE TABLE leaderboard_entries (
    race_id                   uuid        PRIMARY KEY REFERENCES races (id) ON DELETE CASCADE,
    map_id                    text        NOT NULL,
    map_version               integer     NOT NULL,
    division                  text        NOT NULL CHECK (division IN ('solo', 'team')),
    team_id                   uuid        REFERENCES teams (id),
    user_id                   uuid        REFERENCES users (id),
    member_count              integer     NOT NULL,
    adjusted_elapsed_seconds  integer     NOT NULL,
    raw_elapsed_seconds       integer     NOT NULL,
    penalty_seconds           integer     NOT NULL,
    finished_at               timestamptz NOT NULL,
    FOREIGN KEY (map_id, map_version) REFERENCES map_versions (map_id, version),
    CHECK ((division = 'team') = (team_id IS NOT NULL)),
    CHECK ((division = 'solo') = (user_id IS NOT NULL))
);
CREATE INDEX leaderboard_rank ON leaderboard_entries (map_id, map_version, division, adjusted_elapsed_seconds, finished_at);

-- +goose Down
DROP TABLE leaderboard_entries;
