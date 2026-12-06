// Package s3test gives integration tests the local MinIO assets bucket.
package s3test

import (
	"os"
	"testing"

	"github.com/doyley2000/cityrace/backend/internal/platform/config"
	"github.com/doyley2000/cityrace/backend/internal/platform/s3"
)

// Assets returns a client on the assets bucket from the S3_* environment
// (.env.example), or nil when S3_ENDPOINT is unset. Use Require in tests that
// cannot run without it.
func Assets() *s3.Client {
	if os.Getenv("S3_ENDPOINT") == "" {
		return nil
	}
	c, _ := config.Load()
	return s3.New(c.S3, c.S3.BucketAssets)
}

// Require skips the test when no object storage is configured.
func Require(t *testing.T) *s3.Client {
	t.Helper()
	c := Assets()
	if c == nil {
		t.Skip("S3_ENDPOINT not set; run `make up` and use .env.example")
	}
	return c
}
