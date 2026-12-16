#!/bin/sh
# Single-container two-process entrypoint for HaoMesh:
#   1. Preserve explicitly supplied keys; auto-generate only missing keys and
#      persist them to /data/.haomesh-secrets (0600)
#   2. Wait for PostgreSQL and run schema migrations
#   3. Run haomesh-api (Web UI + Control Plane API) and haomesh-worker (Probes + Gateway)
set -eu

SECRETS_FILE="${HAOMESH_SECRETS_FILE:-/data/.haomesh-secrets}"
mkdir -p /data/gateway /data/geodata

gen_hex32() {
  od -An -N32 -tx1 /dev/urandom | tr -d ' \n'
}

# Read persisted values without overriding keys passed explicitly via the
# environment. This keeps operator-provided keys authoritative on upgrades.
if [ -f "$SECRETS_FILE" ]; then
  while IFS='=' read -r key value; do
    case "$key" in
      TENANT_IDENTITY_KEY)
        [ -n "${TENANT_IDENTITY_KEY:-}" ] || TENANT_IDENTITY_KEY="$value"
        ;;
      NODE_SECRET_KEY)
        [ -n "${NODE_SECRET_KEY:-}" ] || NODE_SECRET_KEY="$value"
        ;;
    esac
  done < "$SECRETS_FILE"
fi

need_write=0
if [ -z "${TENANT_IDENTITY_KEY:-}" ]; then
  TENANT_IDENTITY_KEY="$(gen_hex32)"
  need_write=1
fi
if [ -z "${NODE_SECRET_KEY:-}" ]; then
  NODE_SECRET_KEY="$(gen_hex32)"
  need_write=1
fi
if [ "$need_write" = 1 ]; then
  old_umask=$(umask)
  umask 077
  tmp="${SECRETS_FILE}.tmp.$$"
  {
    printf 'TENANT_IDENTITY_KEY=%s\n' "$TENANT_IDENTITY_KEY"
    printf 'NODE_SECRET_KEY=%s\n' "$NODE_SECRET_KEY"
  } > "$tmp"
  chmod 600 "$tmp"
  mv "$tmp" "$SECRETS_FILE"
  umask "$old_umask"
fi
export TENANT_IDENTITY_KEY NODE_SECRET_KEY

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
