#!/bin/sh
# Creates the local buckets. Idempotent; re-run with `docker compose up minio-init`.
set -eu

tries=0
until mc alias set local http://minio:9000 "$S3_ACCESS_KEY" "$S3_SECRET_KEY" >/dev/null 2>&1; do
  tries=$((tries + 1))
  if [ "$tries" -gt 30 ]; then
    echo "minio not reachable after 30s" >&2
    exit 1
  fi
  sleep 1
done

for bucket in cityrace-assets cityrace-media cityrace-clips; do
  mc mb --ignore-existing "local/$bucket"
done

echo "buckets ready: cityrace-assets cityrace-media cityrace-clips"
