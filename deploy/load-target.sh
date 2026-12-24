#!/bin/bash
# Runs a second copy of the current release beside the real one, for load tests.
# It has its own database, so the test jobs never mix with real ones, and it can
# be reached only from the server itself.
#
# Usage: sudo load-target.sh start <SHA-256 of an API key> | stop
set -euo pipefail

real=job-service-job-service-1
in_postgres() { docker exec job-service-postgres-1 "$@"; }
remove() {
  docker rm --force load-service load-handler >/dev/null 2>&1 || true
  in_postgres dropdb --username jobs --if-exists --force load
}

case ${1:-} in
start)
  remove
  in_postgres createdb --username jobs load
  image=$(docker inspect --format '{{.Config.Image}}' "$real")
  database=$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$real" | sed -n 's|^DATABASE_URL=||p')
  secret=$(openssl rand -hex 16)
  run() { docker run --detach --network job-service_default --log-opt max-size=10m "$@"; }
  export DATABASE_URL=${database/\/jobs\?/\/load?} HANDLER_SECRET=$secret
  [[ $DATABASE_URL == */load\?* ]] || { echo "The database address isn't as expected." >&2; exit 1; }
  export HANDLERS='{"demo.task": {"url": "http://load-handler:8091", "secret": "'$secret'"}}'
  run --name load-handler --memory 30m --env HANDLER_ADDR=:8091 --env HANDLER_SECRET \
    --entrypoint /usr/local/bin/fake-handler "$image"
  run --name load-service --memory 100m --publish 127.0.0.1:8190:8090 \
    --env LISTEN_ADDR=:8090 --env API_KEYS="load:${2:?}" --env DATABASE_URL --env HANDLERS "$image"
  ;;
stop) remove ;;
*)
  echo "Usage: $0 start <SHA-256 of an API key> | stop" >&2
  exit 1
  ;;
esac
