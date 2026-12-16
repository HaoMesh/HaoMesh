#!/bin/sh
# Create a compressed PostgreSQL backup of the HaoMesh production database.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
COMPOSE_FILE=${COMPOSE_FILE:-"$ROOT/docker-compose.yml"}
ENV_FILE=${ENV_FILE:-"$ROOT/.env"}
BACKUP_DIR=${BACKUP_DIR:-"$HOME/haomesh-backups"}
KEEP_DAYS=${BACKUP_KEEP_DAYS:-14}

if [ ! -f "$ENV_FILE" ]; then
  echo "missing environment file: $ENV_FILE" >&2
  exit 1
fi
if ! [ "$KEEP_DAYS" -ge 1 ] 2>/dev/null; then
  echo "BACKUP_KEEP_DAYS must be a positive integer" >&2
  exit 1
fi

umask 077
mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

timestamp=$(date -u +%Y%m%dT%H%M%SZ)
target="$BACKUP_DIR/haomesh-$timestamp.dump"

# Run pg_dump inside the PostgreSQL container so it reads POSTGRES_USER and
# POSTGRES_DB from that container's environment (compose interpolates .env
# into it), instead of assuming shell variables match the .env file.
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" \
  exec -T postgres sh -c 'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' > "$target"

chmod 600 "$target"
find "$BACKUP_DIR" -type f -name 'haomesh-*.dump' -mtime +"$KEEP_DAYS" -delete

echo "backup written: $target ($(du -h "$target" | cut -f1))"
