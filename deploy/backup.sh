#!/bin/sh
# Create a compressed PostgreSQL backup of the HaoMesh production database.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
COMPOSE_FILE=${COMPOSE_FILE:-"$ROOT/docker-compose.yml"}
ENV_FILE=${ENV_FILE:-"$ROOT/.env"}
BACKUP_DIR=${BACKUP_DIR:-"$HOME/haomesh-backups"}
KEEP_DAYS=${BACKUP_KEEP_DAYS:-14}
DB_USER=${POSTGRES_USER:-haomesh}
DB_NAME=${POSTGRES_DB:-haomesh}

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

docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" \
  exec -T postgres pg_dump -U "$DB_USER" -Fc "$DB_NAME" > "$target"

chmod 600 "$target"
find "$BACKUP_DIR" -type f -name 'haomesh-*.dump' -mtime +"$KEEP_DAYS" -delete

echo "backup written: $target ($(du -h "$target" | cut -f1))"
