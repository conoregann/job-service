#!/bin/bash
# Runs one version of the service on the server. If it doesn't become ready,
# the version before it is started again.
#
# Usage: sudo /opt/job-service/releases/<image tag>/deploy.sh
set -euo pipefail

release=$(cd "$(dirname "$0")" && pwd)
current=/opt/job-service/current
registry=us-east1-docker.pkg.dev

# Held in memory and removed on exit. Docker keeps what each container needs.
work=$(mktemp -d /run/job-service.XXXXXX)
trap 'rm -rf "$work"' EXIT
export DOCKER_CONFIG=$work

gcloud secrets versions access latest --secret=job-service-settings >"$work/settings"
# Each release makes a new key for the sample jobs, so none has to be stored.
SAMPLES_KEY=$(openssl rand -hex 32)
SAMPLES_KEY_HASH=$(printf %s "$SAMPLES_KEY" | sha256sum | cut -d' ' -f1)
export SAMPLES_KEY SAMPLES_KEY_HASH
gcloud auth print-access-token | docker login --username oauth2accesstoken --password-stdin "$registry"

# Starts the release in a folder that is named after its image tag.
start() {
  IMAGE=$registry/job-service-518510/job-service/job-service:$(basename "$1") \
    docker compose --file "$1/compose.yaml" --env-file "$work/settings" \
    up --detach --remove-orphans &&
    curl --fail --silent --show-error --retry 15 --retry-delay 2 --retry-all-errors http://127.0.0.1:8090/readyz
}

if start "$release"; then
  ln -sfn "$release" "$current"
  cp "$release"/job-service-backup.* /etc/systemd/system/
  systemctl daemon-reload
  systemctl enable --now job-service-backup.timer
  docker image prune --all --force >/dev/null
  echo "Released $(basename "$release")"
  exit
fi

echo "$(basename "$release") didn't become ready. Its log ends with:" >&2
docker logs --tail 20 job-service-job-service-1 >&2 || true
if [ -e "$current" ]; then
  previous=$(readlink -f "$current")
  start "$previous"
  echo "Went back to $(basename "$previous")" >&2
fi
exit 1
