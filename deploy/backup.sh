#!/bin/bash
# Copies the database to Cloud Storage. job-service-backup.timer runs it nightly.
set -euo pipefail

dump=$(mktemp)
trap 'rm -f "$dump"' EXIT

docker exec job-service-postgres-1 pg_dump --username jobs --format custom jobs >"$dump"
# Upload only a file that can be read back to its end.
docker exec --interactive job-service-postgres-1 pg_restore --file /dev/null <"$dump"

name=jobs-$(date -u +%Y-%m-%dT%H-%M-%SZ).dump
# "gcloud storage cp" also needs to read the bucket, which the server may not do.
curl --fail --silent --show-error --output /dev/null --request POST --upload-file "$dump" \
  --header @<(echo "Authorization: Bearer $(gcloud auth print-access-token)") \
  "https://storage.googleapis.com/upload/storage/v1/b/job-service-518510-backups/o?uploadType=media&name=$name"
echo "Backed up $(stat --format %s "$dump") bytes as $name"
