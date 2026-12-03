-- +goose Up
CREATE TABLE users (
    id            uuid        PRIMARY KEY,
    display_name  text        NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 40),
    avatar_color  text        CHECK (avatar_color ~ '^#[0-9A-Fa-f]{6}$'),
    email         citext,
    roles         text[]      NOT NULL DEFAULT ARRAY['player'],
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    -- Account deletion (App Store requirement): row is anonymised, not removed, so
    -- leaderboard foreign keys stay valid. See DeleteUser in internal/auth/queries.sql.
    deleted_at    timestamptz
);
CREATE TRIGGER users_updated_at BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One row per external login. (provider, subject) is the stable identity key:
-- Apple `sub` / Google `sub`, or the email for local dev login.
CREATE TABLE user_identities (
    provider    text        NOT NULL CHECK (provider IN ('apple', 'google', 'dev')),
    subject     text        NOT NULL,
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    email       citext,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject)
);
CREATE INDEX user_identities_user_id ON user_identities (user_id);

-- Opaque rotating refresh tokens. Only the SHA-256 of the token is stored.
-- A token is single-use: presenting a used token revokes its whole family (theft detection).
CREATE TABLE refresh_tokens (
    id          uuid        PRIMARY KEY,
    family_id   uuid        NOT NULL,
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash  bytea       NOT NULL UNIQUE,
    device_id   uuid,
    issued_at   timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    revoked_at  timestamptz
);
CREATE INDEX refresh_tokens_family ON refresh_tokens (family_id);
CREATE INDEX refresh_tokens_user ON refresh_tokens (user_id);

-- +goose Down
DROP TABLE refresh_tokens;
DROP TABLE user_identities;
DROP TABLE users;
