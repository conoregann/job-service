#!/bin/bash
# Runs as root each time the server starts, so every step can be repeated.
set -euo pipefail

if [ ! -f /swapfile ]; then
  fallocate -l 1G /swapfile.new
  chmod 600 /swapfile.new
  mkswap /swapfile.new
  mv /swapfile.new /swapfile
fi
swapon --show=NAME --noheadings | grep -qx /swapfile || swapon /swapfile

if ! docker compose version >/dev/null 2>&1; then
  apt-get update
  DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends docker.io docker-cli docker-compose
fi
