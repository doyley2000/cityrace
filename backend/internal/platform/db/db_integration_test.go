package db

import (
	"context"
	"os"
	"testing"
	"time"
)

// Integration test against the docker compose `cityrace_test` database.
// Skipped when TEST_DATABASE_URL is unset so `go test ./...` works without Docker.
func TestOpenAndMigrate(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; run `make up` and export it from .env.example")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer pool.Close()

	// Running twice proves migrations are idempotent at the goose level.
	for i := 0; i < 2; i++ {
		if err := Migrate(ctx, pool); err != nil {
			t.Fatalf("migrate (run %d): %v", i+1, err)
		}
	}

	var postgis string
	if err := pool.QueryRow(ctx, "SELECT postgis_lib_version()").Scan(&postgis); err != nil {
		t.Fatalf("postgis not available: %v", err)
	}
	var dist float64
	q := `SELECT ST_Distance('SRID=4326;POINT(-73.97722 40.75272)'::geography,
	                         'SRID=4326;POINT(-73.98170 40.75310)'::geography)`
	if err := pool.QueryRow(ctx, q).Scan(&dist); err != nil {
		t.Fatalf("geography query: %v", err)
	}
	// Grand Central clock to the library lions is roughly 380 m.
	if dist < 300 || dist > 450 {
		t.Errorf("distance = %.0f m, want ~380 m", dist)
	}
}
