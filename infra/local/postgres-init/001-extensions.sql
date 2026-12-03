-- Runs once on first container start (empty volume). The schema itself is owned by
-- backend migrations (backend/db/migrations), never by this file.
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS citext;

-- Separate database for `go test` integration tests so they never touch dev data.
CREATE DATABASE cityrace_test;
\connect cityrace_test
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS citext;
