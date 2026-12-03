# ADR-0005: Local infrastructure and object storage

Status: Proposed (Phase 0) · Date: 2026-12-02

## Context
The brief specifies PostgreSQL 16 + PostGIS and MinIO locally, S3/R2 in production. In late 2025 MinIO
stopped publishing community Docker images and later archived the community repository, so
`minio/minio` is no longer a dependable image source.

## Decision
* Postgres: `postgis/postgis:16-3.6` (verified in Phase 0: PostGIS 3.6.4 on PG 16). An init script enables
  `postgis`, `pgcrypto`, `citext` and creates a separate `cityrace_test` database.
* Object storage locally: Chainguard's maintained MinIO build (`chainguard/minio:latest`) plus
  `chainguard/minio-client:latest-dev` for bucket bootstrap. Buckets: `cityrace-assets` (map audio/images),
  `cityrace-media` (race photos), `cityrace-clips` (Iteration 2 highlight clips).
* Backend uses only the S3 API (aws-sdk-go-v2 with path-style + custom endpoint), so the local server is
  swappable (Garage, SeaweedFS) and production can be Cloudflare R2 (no egress fees, good for audio bundles)
  or AWS S3.
* Deployment target for V1: single Fly.io machine in `ewr` (closest to NYC players) with managed Postgres;
  Cloud Run is the fallback. Decided in B9.

## Consequences
* Chainguard free images only publish `latest`; if reproducibility becomes an issue we pin by digest.
