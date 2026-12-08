// Package dbtest gives integration tests a migrated, emptied cityrace_test database.
package dbtest

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/platform/db"
)

// Pool returns a pool on TEST_DATABASE_URL with migrations applied and all
// domain tables truncated. Skips the test when TEST_DATABASE_URL is unset.
// Tests using it must not run in parallel with each other.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; run `make up` and use .env.example")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Add new domain tables here as migrations land.
	if _, err := pool.Exec(ctx, `TRUNCATE users, user_identities, refresh_tokens, maps, map_versions, asset_uploads,
		teams, team_members, races, race_participants, idempotency_keys, race_events, leaderboard_entries, race_breadcrumbs, race_motion, race_violations, race_media CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return pool
}
