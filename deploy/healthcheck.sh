#!/bin/sh
# Minimal health probe for HaoMesh.
set -eu

URL=${HEALTHCHECK_URL:-http://127.0.0.1:${HEALTHCHECK_PORT:-8080}/healthz}
TIMEOUT=${HEALTHCHECK_TIMEOUT:-5}

if curl -fsS --max-time "$TIMEOUT" "$URL" >/dev/null; then
  exit 0
fi

message="HaoMesh health check failed: $URL"
logger -t haomesh-health "$message" 2>/dev/null || echo "$message" >&2

if [ -n "${ALERT_WEBHOOK_URL:-}" ]; then
  curl -fsS --max-time "$TIMEOUT" \
    -H 'Content-Type: application/json' \
    -d "{\"text\":\"$message\"}" \
    "$ALERT_WEBHOOK_URL" >/dev/null || true
fi

exit 1
