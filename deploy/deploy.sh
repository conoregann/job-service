#!/bin/bash
# Runs one version of the service on the server: sudo ./deploy.sh <image tag>
# An older tag undoes a release.
set -euo pipefail
cd "$(dirname "$0")"

registry=us-east1-docker.pkg.dev
export IMAGE=$registry/job-service-518510/job-service/job-service:${1:?image tag}

# Held in memory and removed on exit. Docker keeps what each container needs.
work=$(mktemp -d /run/job-service.XXXXXX)
trap 'rm -rf "$work"' EXIT
export DOCKER_CONFIG=$work

gcloud secrets versions access latest --secret=job-service-settings >"$work/settings"
gcloud auth print-access-token | docker login --username oauth2accesstoken --password-stdin "$registry"

docker compose --env-file "$work/settings" up --detach --remove-orphans --wait --wait-timeout 120
curl --fail --silent --show-error --retry 15 --retry-delay 2 --retry-all-errors http://127.0.0.1:8090/readyz
