#!/bin/sh
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
docker compose -f compose.yml --profile tools run --rm certbot renew --non-interactive
docker compose -f compose.yml exec -T edge nginx -t
docker compose -f compose.yml exec -T edge nginx -s reload
