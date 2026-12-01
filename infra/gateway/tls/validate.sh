#!/bin/sh
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
docker compose -f compose.yml config --quiet
nginx_image=$(docker compose -f compose.yml config --format json |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["services"]["edge"]["image"])')
temporary=$(mktemp -d "${TMPDIR:-/tmp}/fitai-tls-test.XXXXXX")
trap 'rm -f "$temporary/fullchain.pem" "$temporary/privkey.pem"; rmdir "$temporary"' EXIT HUP INT TERM
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
  -keyout "$temporary/privkey.pem" -out "$temporary/fullchain.pem"
docker run --rm -v "$PWD/http.conf:/etc/nginx/conf.d/default.conf:ro" \
  "$nginx_image" nginx -t
docker run --rm --add-host fitai-gateway:127.0.0.1 \
  -v "$PWD/grpc.conf:/etc/nginx/conf.d/default.conf:ro" \
  -v "$temporary:/etc/letsencrypt/live/fitai-gateway:ro" \
  "$nginx_image" nginx -t
