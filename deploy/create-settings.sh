#!/bin/bash
# Fills the server's secret for the first time. Run it once, on a Mac, by hand.
# It generates every value except the tunnel token, and prints none of them.
set -euo pipefail

secret=job-service-settings
project=job-service-518510

# New values would lock the service out of a database that already exists.
existing=$(gcloud secrets versions list "$secret" --project="$project" --format='value(name)')
if [ -n "$existing" ]; then
  echo "$secret already has a value, so nothing was changed." >&2
  exit 1
fi

read -rsp "Paste the tunnel's install command or token, then press Return (nothing will show): " token
echo
token=${token##* }
if [[ ! $token =~ ^eyJ[A-Za-z0-9+/=_-]+$ ]]; then
  echo "That doesn't look like a tunnel token, so nothing was changed." >&2
  exit 1
fi

api_key=$(openssl rand -hex 32)
api_key_hash=$(printf %s "$api_key" | shasum -a 256 | cut -d' ' -f1)

# The service stores only the key's hash, so the key itself is kept here.
security add-generic-password -U -a "$USER" -s job-service-api-key -w "$api_key"

gcloud secrets versions add "$secret" --project="$project" --data-file=- <<EOF
POSTGRES_PASSWORD=$(openssl rand -hex 24)
API_KEYS=conor:$api_key_hash
HANDLER_SECRET=$(openssl rand -hex 32)
TUNNEL_TOKEN=$token
EOF
echo "Done. Your API key is in Keychain as job-service-api-key."
