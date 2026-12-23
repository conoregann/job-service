#!/bin/bash
# Makes a new password for the admin page and keeps it in this Mac's Keychain.
# The server's secret gets only its hash. It takes effect at the next release.
set -euo pipefail

secret=job-service-settings
project=job-service-518510

current=$(gcloud secrets versions access latest --secret="$secret" --project="$project")
password=$(openssl rand -hex 24)
security add-generic-password -U -a "$USER" -s job-service-operator -w "$password"
gcloud secrets versions add "$secret" --project="$project" --data-file=- <<EOF
$(grep -v '^OPERATOR_PASSWORD_HASH=' <<<"$current")
OPERATOR_PASSWORD_HASH=$(printf %s "$password" | shasum -a 256 | cut -d' ' -f1)
EOF
echo "Done. The password is in Keychain as job-service-operator."
