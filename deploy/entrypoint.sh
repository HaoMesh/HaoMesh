#!/bin/sh
# Single-container two-process entrypoint for HaoMesh:
#   1. Auto-generate persistent encryption keys on first start if unset
#   2. Wait for PostgreSQL and run schema migrations
#   3. Run haomesh-api (Web UI + Control Plane API) and haomesh-worker (Probes + Gateway)
set -eu

SECRETS_FILE="${HAOMESH_SECRETS_FILE:-/data/.haomesh-secrets}"
mkdir -p /data/gateway

gen_hex32() {
  od -An -N32 -tx1 /dev/urandom | tr -d ' \n'
}

if [ -z "${TENANT_IDENTITY_KEY:-}" ] || [ -z "${NODE_SECRET_KEY:-}" ]; then
  if [ ! -f "$SECRETS_FILE" ]; then
    umask 077
    {
      echo "TENANT_IDENTITY_KEY=$(gen_hex32)"
      echo "NODE_SECRET_KEY=$(gen_hex32)"
    } > "$SECRETS_FILE"
  fi
  # shellcheck disable=SC1090
  set -a
  . "$SECRETS_FILE"
  set +a
fi

attempt=0
until /usr/local/bin/haomesh-migrate -direction up; do
  attempt=$((attempt + 1))
  if [ "$attempt" -ge 15 ]; then
    echo "database migration failed after $attempt attempts" >&2
    exit 1
  fi
  echo "waiting for database before migration ($attempt/15)..." >&2
  sleep 2
done

API_PID=""
WORKER_PID=""

shutdown() {
  trap - INT TERM
  [ -n "$WORKER_PID" ] && kill -TERM "$WORKER_PID" 2>/dev/null || true
  [ -n "$API_PID" ] && kill -TERM "$API_PID" 2>/dev/null || true
  wait 2>/dev/null || true
  exit 0
}

trap shutdown INT TERM

/usr/local/bin/haomesh-api &
API_PID=$!

/usr/local/bin/haomesh-worker &
WORKER_PID=$!

while kill -0 "$API_PID" 2>/dev/null && kill -0 "$WORKER_PID" 2>/dev/null; do
  sleep 2
done

echo "a HaoMesh process exited unexpectedly; shutting down container" >&2
[ -n "$WORKER_PID" ] && kill -TERM "$WORKER_PID" 2>/dev/null || true
[ -n "$API_PID" ] && kill -TERM "$API_PID" 2>/dev/null || true
wait 2>/dev/null || true
exit 1
