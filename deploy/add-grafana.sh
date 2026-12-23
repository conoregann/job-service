#!/bin/bash
# Adds the Grafana Cloud address and token to the server's secret. Run it by
# hand, and again to replace the token. The other values stay the same.
set -euo pipefail

secret=job-service-settings
project=job-service-518510

read -rp "Remote write URL (ends in /api/prom/push): " url
read -rp "Username (a number): " user
read -rsp "Token (nothing will show): " token
echo
stop() {
  echo "$1 Nothing was changed." >&2
  exit 1
}
[[ $url =~ ^https://[a-z0-9.-]+\.grafana\.net/api/prom/push$ ]] || stop "That URL doesn't look right."
[[ $user =~ ^[0-9]+$ ]] || stop "The username should be a number."
[ -n "$token" ] || stop "The token was empty."
[[ $token == glc_* ]] || stop "The token should start with glc_, but this one doesn't."
[[ $token =~ ^glc_[A-Za-z0-9+/=_-]+$ ]] || stop "The token contains a space or another unexpected character."
host=${url#https://}
if [ -z "$(dig +short AAAA "${host%%/*}")" ]; then
  stop "That Grafana region has no IPv6 address, so the server can't reach it."
fi
# An empty request is refused as invalid (400), but only after the login is checked.
status=$(curl --silent --output /dev/null --write-out '%{http_code}' --request POST \
  --config <(printf 'user = "%s:%s"\n' "$user" "$token") "$url" || true)
if [[ $status != 400 && $status != 2?? ]]; then
  stop "Grafana answered $status to that login."
fi

current=$(gcloud secrets versions access latest --secret="$secret" --project="$project")
gcloud secrets versions add "$secret" --project="$project" --data-file=- <<EOF
$(grep -v '^GRAFANA_' <<<"$current")
GRAFANA_URL=$url
GRAFANA_USER=$user
GRAFANA_TOKEN=$token
EOF
echo "Done."
