#!/bin/bash
# Makes the API key and signing secret shared with Email to Order. The server's
# secret gets them, and this Mac's Keychain keeps copies to paste into Render.
# Run it by hand, and again to replace them.
set -euo pipefail

secret=job-service-settings
project=job-service-518510

current=$(gcloud secrets versions access latest --secret="$secret" --project="$project")
key=$(openssl rand -hex 32)
signing=$(openssl rand -hex 32)
security add-generic-password -U -a "$USER" -s email-to-order-job-key -w "$key"
security add-generic-password -U -a "$USER" -s email-to-order-signing-secret -w "$signing"
gcloud secrets versions add "$secret" --project="$project" --data-file=- <<EOF
$(grep -v '^EMAIL_TO_ORDER_' <<<"$current")
EMAIL_TO_ORDER_KEY_HASH=$(printf %s "$key" | shasum -a 256 | cut -d' ' -f1)
EMAIL_TO_ORDER_SECRET=$signing
EOF
echo "Done. Both are in Keychain, as email-to-order-job-key and email-to-order-signing-secret."
