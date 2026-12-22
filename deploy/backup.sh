#!/bin/bash
# Copies the database to Cloud Storage. job-service-backup.timer runs it nightly.
set -euo pipefail

dump=$(mktemp)
trap 'rm -f "$dump"' EXIT

docker exec job-service-postgres-1 pg_dump --username jobs --format custom jobs >"$dump"
# Upload only a file that can be read back to its end.
docker exec --interactive job-service-postgres-1 pg_restore --file /dev/null <"$dump"

name=jobs-$(date -u +%Y-%m-%dT%H-%M-%SZ).dump
gcloud storage cp "$dump" "gs://job-service-518510-backups/$name"
echo "Backed up $(stat --format %s "$dump") bytes as $name"
