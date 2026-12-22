#!/bin/bash
# Replaces the database with a backup, which it reads from standard input. The
# current database is kept under another name, in case the backup is the wrong one.
set -euo pipefail

service=job-service-job-service-1
old=jobs_before_$(date -u +%Y%m%d_%H%M%S)
in_postgres() { docker exec job-service-postgres-1 "$@"; }

in_postgres dropdb --username jobs --if-exists jobs_restored
in_postgres createdb --username jobs jobs_restored
# The only command that may read the input, or part of the backup would be lost.
docker exec --interactive job-service-postgres-1 \
  pg_restore --username jobs --dbname jobs_restored --single-transaction

# Nothing has changed for the service until here.
docker stop "$service"
trap 'docker start "$service"' EXIT
in_postgres psql --username jobs --dbname postgres --set ON_ERROR_STOP=1 --single-transaction \
  --command "ALTER DATABASE jobs RENAME TO $old" \
  --command "ALTER DATABASE jobs_restored RENAME TO jobs"
echo "Restored. The database before it is now $old"
