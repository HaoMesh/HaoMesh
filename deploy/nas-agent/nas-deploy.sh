#!/usr/bin/env bash
# HaoMesh NAS deployment/diagnostic agent.
#
# Designed to run either:
#   - on the NAS by the GitHub Actions self-hosted runner (deploy-nas.yml),
#   - or manually on the NAS: bash nas-deploy.sh deploy|diagnose|rollback
#
# Environment:
#   HAOMESH_NAS_DIR            deploy directory containing compose + .env
#   HAOMESH_COMPOSE_FILE       compose file name (default docker-compose.yml)
#   HAOMESH_ENV_FILE           env file name (default .env)
#   HAOMESH_SERVICE            app service name in compose (default haomesh)
#   HAOMESH_IMAGE              optional image ref override for compose (e.g. pinned tag)
#   HAOMESH_EXPECTED_MIGRATION expected schema version (e.g. 2); optional locally
#   HAOMESH_DIAG_OUT           diagnostics artifact directory (default under deploy dir)
#   HAOMESH_HEALTH_TIMEOUT     seconds to wait after deploy (default 180)
#   HAOMESH_ROLLBACK_TIMEOUT   seconds to wait after rollback (default 90)
set -u -o pipefail

ACTION=${1:-${HAOMESH_ACTION:-deploy}}
DEPLOY_DIR=${HAOMESH_NAS_DIR:-/volume1/docker/haomesh}
COMPOSE_FILE=${HAOMESH_COMPOSE_FILE:-docker-compose.yml}
ENV_FILE=${HAOMESH_ENV_FILE:-.env}
SERVICE=${HAOMESH_SERVICE:-haomesh}
HEALTH_TIMEOUT=${HAOMESH_HEALTH_TIMEOUT:-180}
ROLLBACK_TIMEOUT=${HAOMESH_ROLLBACK_TIMEOUT:-90}
EXPECTED_MIGRATION=${HAOMESH_EXPECTED_MIGRATION:-}
STATE_DIR="$DEPLOY_DIR/.haomesh-deploy"
STATE_FILE="$STATE_DIR/previous-image"
DC=(docker compose)
DIAG_COLLECTED=0

log() { printf '[haomesh-agent] %s\n' "$*"; }
http_prefix=""
if [ -n "${HAOMESH_DIAG_OUT:-}" ]; then
  DIAG_DIR=$HAOMESH_DIAG_OUT
else
  DIAG_DIR="$DEPLOY_DIR/.haomesh-diagnostics/$(date -u +%Y%m%dT%H%M%SZ)"
fi

RESULT_STATUS="unknown"
RESULT_HEALTH="unknown"
RESULT_MIGRATION="unknown"
RESULT_PREV_IMAGE=""
RESULT_NEW_IMAGE=""
RESULT_ROLLBACK="not attempted"
RESULT_NOTE=""

mask_stream() {
  sed -E \
    -e 's#(postgres(ql)?://)[^/@[:space:]]+:[^/@[:space:]]+@#\1***@#g' \
    -e 's#(https?://)[^/@[:space:]]+:[^/@[:space:]]+@#\1***@#g' \
    -e 's#(NODE_SECRET_KEY|TENANT_IDENTITY_KEY|POSTGRES_PASSWORD|GITHUB_TOKEN|RUNNER_TOKEN|HAOMESH_IMAGE|token|secret|password|passwd)([=:]+)[^[:space:]]+#\1\2***#g' \
    -e 's#(Authorization:)[[:space:]]+[^[:space:]]+#\1 ***#g'
}

write_summary() {
  [ -n "${GITHUB_STEP_SUMMARY:-}" ] || return 0
  {
    printf '## HaoMesh NAS %s: %s\n\n' "$ACTION" "$RESULT_STATUS"
    printf '| Field | Value |\n|---|---|\n'
    printf '| Deploy dir | `%s` |\n' "$DEPLOY_DIR"
    printf '| Service | `%s` |\n' "$SERVICE"
    printf '| Health | `%s` |\n' "$RESULT_HEALTH"
    printf '| Migration | `%s` |\n' "$RESULT_MIGRATION"
    printf '| Previous image | `%s` |\n' "${RESULT_PREV_IMAGE:-n/a}"
    printf '| Current image | `%s` |\n' "${RESULT_NEW_IMAGE:-n/a}"
    printf '| Rollback | `%s` |\n' "$RESULT_ROLLBACK"
    [ -n "$RESULT_NOTE" ] && printf '| Note | %s |\n' "$RESULT_NOTE"
    printf '\nDiagnostics: `%s` (workflow artifact `nas-diagnostics-<run-id>-<attempt>`)\n' "$DIAG_DIR"
  } >> "$GITHUB_STEP_SUMMARY"
}

redact_health() {
  local raw=${1:-}
  if [ -z "$raw" ]; then
    printf 'unavailable'
  else
    printf '%s' "$raw" | tr -d '\r\n' | head -c 500
  fi
}

collect_diag() {
  local reason=${1:-}
  mkdir -p "$DIAG_DIR"
  DIAG_COLLECTED=1
  log "collecting diagnostics ($reason) -> $DIAG_DIR"
  (
    printf 'time=%s\naction=%s\nreason=%s\ndeploy_dir=%s\ncompose_file=%s\nenv_file=%s\nservice=%s\n' \
      "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$ACTION" "$reason" "$DEPLOY_DIR" "$COMPOSE_FILE" "$ENV_FILE" "$SERVICE"
    printf '\n--- versions ---\n'
    "${DC[@]}" version 2>&1 || true
    docker info --format 'docker_server={{.ServerVersion}}' 2>&1 || true
    printf '\n--- compose ps ---\n'
    run_compose ps -a 2>&1 || true
    cid=$(run_compose ps -q "$SERVICE" 2>/dev/null | head -n 1 || true)
    if [ -n "$cid" ]; then
      printf '\n--- container inspect ---\n'
      docker inspect --format 'container={{.Name}} image={{.Image}} image_ref={{.Config.Image}} status={{.State.Status}} restarts={{.RestartCount}} started={{.State.StartedAt}} exit={{.State.ExitCode}}' "$cid" 2>&1 || true
      docker inspect --format 'labels={{json .Config.Labels}}' "$cid" 2>&1 | head -c 4000 || true
    fi
    printf '\n--- in-container health ---\n'
    run_compose exec -T "$SERVICE" sh -c 'wget -qO- http://127.0.0.1:8080/healthz; echo; wget -qO- http://127.0.0.1:8080/readyz; echo' 2>&1 || true
    printf '\n--- migration ---\n'
    run_compose exec -T "$SERVICE" haomesh-migrate -direction version 2>&1 || true
    printf '\n--- data dir ---\n'
    run_compose exec -T "$SERVICE" sh -c 'ls -la /data/geodata 2>&1 || true; df -h /data 2>&1 || true' 2>&1 || true
    printf '\n--- app logs (tail 300) ---\n'
    run_compose logs --no-color --tail=300 "$SERVICE" 2>&1 || true
    if run_compose ps --status running -q postgres 2>/dev/null | grep -q .; then
      printf '\n--- postgres logs (tail 120) ---\n'
      run_compose logs --no-color --tail=120 postgres 2>&1 || true
    fi
  ) 2>&1 | mask_stream > "$DIAG_DIR/context.txt"
  printf 'action=%s\nreason=%s\ntime=%s\n' "$ACTION" "$reason" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" > "$DIAG_DIR/metadata.txt"
}

wait_healthy() {
  local timeout=$1 start now
  start=$(date +%s)
  while :; do
    if run_compose exec -T "$SERVICE" sh -c \
      'wget -qO- http://127.0.0.1:8080/healthz >/dev/null && wget -qO- http://127.0.0.1:8080/readyz >/dev/null' >/dev/null 2>&1; then
      return 0
    fi
    now=$(date +%s)
    if [ $((now - start)) -ge "$timeout" ]; then
      return 1
    fi
    sleep 3
  done
}

health_json() {
  run_compose exec -T "$SERVICE" wget -qO- http://127.0.0.1:8080/healthz 2>/dev/null | tr -d '\r' | head -c 500 || true
}

migration_version() {
  # haomesh-migrate requires the same secrets the API uses; the container
  # persists them in /data/.haomesh-secrets when they were not supplied via env.
  run_compose exec -T "$SERVICE" sh -lc \
    'if [ -z "${TENANT_IDENTITY_KEY:-}" ] && [ -f /data/.haomesh-secrets ]; then set -a; . /data/.haomesh-secrets; set +a; fi; haomesh-migrate -direction version' \
    2>&1 | tr -d '\r' | tail -n 1 || true
}

verify_migration() {
  local out
  out=$(migration_version)
  RESULT_MIGRATION=${out:-unavailable}
  case "$out" in
    *"dirty=true"*) return 1 ;;
  esac
  if [ -n "$EXPECTED_MIGRATION" ]; then
    case "$out" in
      *"version=${EXPECTED_MIGRATION} dirty=false"*) return 0 ;;
      *"no migrations applied"*) return 1 ;;
      *) return 1 ;;
    esac
  fi
  return 0
}

state_value() {
  local key=$1
  [ -f "$STATE_FILE" ] || return 0
  grep -E "^${key}=" "$STATE_FILE" 2>/dev/null | head -n 1 | cut -d= -f2-
}

save_state() {
  local image_id=$1 image_ref=$2
  mkdir -p "$STATE_DIR"
  chmod 700 "$STATE_DIR" 2>/dev/null || true
  {
    printf 'image_id=%s\n' "$image_id"
    printf 'image_ref=%s\n' "$image_ref"
    printf 'updated_at=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  } > "$STATE_FILE"
  chmod 600 "$STATE_FILE" 2>/dev/null || true
}

current_container() {
  run_compose ps -q "$SERVICE" 2>/dev/null | head -n 1 || true
}

current_image_id() {
  local cid=$1
  [ -n "$cid" ] && docker inspect -f '{{.Image}}' "$cid" 2>/dev/null || true
}

current_image_ref() {
  local cid=$1
  [ -n "$cid" ] && docker inspect -f '{{.Config.Image}}' "$cid" 2>/dev/null || true
}

perform_rollback() {
  local prev_id prev_ref rollback_ref
  prev_id=$(state_value image_id)
  prev_ref=$(state_value image_ref)
  [ -n "$prev_id" ] || return 1
  docker image inspect "$prev_id" >/dev/null 2>&1 || return 1
  rollback_ref="ghcr.io/haomesh/haomesh:rollback-local"
  if ! docker tag "$prev_id" "$rollback_ref" >/dev/null 2>&1; then
    return 1
  fi
  if [ -n "$prev_ref" ]; then
    case "$prev_ref" in
      *@sha256:*) ;;
      *) docker tag "$prev_id" "$prev_ref" >/dev/null 2>&1 || true ;;
    esac
  fi
  log "rolling back to $prev_id (ref $prev_ref)"
  # Compose files honoring HAOMESH_IMAGE use the local rollback tag; legacy
  # compose files pull by their hardcoded reference, which was retagged above.
  (
    export HAOMESH_IMAGE="$rollback_ref"
    run_compose up -d --no-deps --force-recreate "$SERVICE"
  ) || return 1
  wait_healthy "$ROLLBACK_TIMEOUT" || return 1
  RESULT_ROLLBACK="succeeded ($prev_id)"
  return 0
}

require_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    RESULT_NOTE="docker CLI not found"
    return 1
  fi
  if ! docker info >/dev/null 2>&1; then
    RESULT_NOTE="docker daemon unreachable or runner user lacks docker permission"
    return 1
  fi
  if docker compose version >/dev/null 2>&1; then
    DC=(docker compose)
  elif command -v docker-compose >/dev/null 2>&1; then
    DC=(docker-compose)
  else
    RESULT_NOTE="docker compose plugin not installed"
    return 1
  fi
  return 0
}

run_compose() {
  (cd "$DEPLOY_DIR" && "${DC[@]}" --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@")
}

# pull_image pulls the service image. Registry blob downloads are frequently
# throttled or blocked while manifest requests still succeed; the Docker CLI
# honors HTTPS_PROXY for registry traffic, so a reachable local proxy is enough
# and no daemon restart or /etc/docker/daemon.json change is required.
pull_image() {
  if [ -z "${HAOMESH_REGISTRY_PROXY:-}" ]; then
    run_compose pull "$SERVICE"
    return $?
  fi
  log "pulling $SERVICE through $HAOMESH_REGISTRY_PROXY"
  HTTPS_PROXY="$HAOMESH_REGISTRY_PROXY" \
  HTTP_PROXY="$HAOMESH_REGISTRY_PROXY" \
  https_proxy="$HAOMESH_REGISTRY_PROXY" \
  http_proxy="$HAOMESH_REGISTRY_PROXY" \
    run_compose pull "$SERVICE"
}

fail_and_collect() {
  local reason=$1 message=$2
  log "ERROR: $message"
  RESULT_STATUS="failed"
  RESULT_NOTE=${RESULT_NOTE:-$message}
  [ "$DIAG_COLLECTED" = 1 ] || collect_diag "$reason" || true
  write_summary
  exit 1
}

# Initialise path/state; diagnostics directory must be writable for summaries.
mkdir -p "$DIAG_DIR" 2>/dev/null || true
RESULT_STATUS="initialising"

if ! require_docker; then
  fail_and_collect "preflight" "${RESULT_NOTE:-docker preflight failed}"
fi

if [ ! -d "$DEPLOY_DIR" ]; then
  fail_and_collect "preflight" "deploy directory not found: $DEPLOY_DIR"
fi
if [ ! -f "$DEPLOY_DIR/$COMPOSE_FILE" ]; then
  fail_and_collect "preflight" "compose file not found: $DEPLOY_DIR/$COMPOSE_FILE"
fi
if [ ! -f "$DEPLOY_DIR/$ENV_FILE" ]; then
  fail_and_collect "preflight" "env file not found: $DEPLOY_DIR/$ENV_FILE"
fi
if [ -n "${HAOMESH_IMAGE:-}" ]; then
  export HAOMESH_IMAGE
fi
log "action=$ACTION dir=$DEPLOY_DIR compose=$COMPOSE_FILE service=$SERVICE"

case "$ACTION" in
  diagnose)
    mkdir -p "$DIAG_DIR"
    if wait_healthy 15; then
      RESULT_HEALTH=healthy
      h=$(health_json)
      RESULT_MIGRATION=$(migration_version)
    else
      RESULT_HEALTH=unhealthy
    fi
    cid=$(current_container)
    RESULT_NEW_IMAGE=$(current_image_id "$cid")
    RESULT_PREV_IMAGE=$(current_image_ref "$cid")
    collect_diag "manual-diagnose" || true
    RESULT_STATUS="diagnosed"
    write_summary
    log "diagnostics complete; see $DIAG_DIR/context.txt"
    exit 0
    ;;

  rollback)
    cid=$(current_container)
    RESULT_PREV_IMAGE=$(current_image_ref "$cid")
    if perform_rollback; then
      RESULT_HEALTH=healthy
      RESULT_NEW_IMAGE=$(current_image_id "$(current_container)")
      RESULT_MIGRATION=$(migration_version)
      RESULT_STATUS="rolled-back"
      collect_diag "rollback-succeeded" || true
      write_summary
      log "rollback succeeded"
      exit 0
    else
      RESULT_HEALTH=unhealthy
      RESULT_STATUS="rollback-failed"
      RESULT_NOTE="previous image unavailable or rollback did not become healthy"
      collect_diag "rollback-failed" || true
      write_summary
      exit 1
    fi
    ;;

  deploy)
    cid=$(current_container)
    prev_id=$(current_image_id "$cid")
    prev_ref=$(current_image_ref "$cid")
    RESULT_PREV_IMAGE=${prev_id:-none}
    if [ -n "$prev_id" ]; then
      save_state "$prev_id" "$prev_ref"
      mkdir -p "$STATE_DIR"
      cp -f "$DEPLOY_DIR/$COMPOSE_FILE" "$STATE_DIR/previous-compose.yml" 2>/dev/null || true
    else
      rm -f "$STATE_FILE"
    fi

    log "pulling $SERVICE"
    if ! pull_image; then
      fail_and_collect "pull-failed" "docker compose pull failed"
    fi
    log "recreating $SERVICE"
    if ! run_compose up -d --no-deps --force-recreate "$SERVICE"; then
      collect_diag "up-failed" || true
      RESULT_ROLLBACK="attempted"
      perform_rollback || true
      fail_and_collect "deploy-up-failed" "docker compose up failed"
    fi
    if ! wait_healthy "$HEALTH_TIMEOUT"; then
      RESULT_HEALTH="unhealthy"
      collect_diag "health-timeout" || true
      if perform_rollback; then
        RESULT_ROLLBACK="succeeded"
      else
        RESULT_ROLLBACK="failed"
      fi
      fail_and_collect "deploy-health-failed" "service did not become healthy within ${HEALTH_TIMEOUT}s"
    fi
    RESULT_HEALTH=healthy
    if ! verify_migration; then
      collect_diag "migration-mismatch" || true
      if perform_rollback; then
        RESULT_ROLLBACK="succeeded"
      else
        RESULT_ROLLBACK="failed"
      fi
      fail_and_collect "migration-failed" "migration version '$RESULT_MIGRATION' does not match expected '$EXPECTED_MIGRATION' (or is dirty)"
    fi
    new_cid=$(current_container)
    RESULT_NEW_IMAGE=$(current_image_id "$new_cid")
    RESULT_STATUS=deployed
    write_summary
    log "deploy succeeded image=$RESULT_NEW_IMAGE health=$RESULT_HEALTH migration=$RESULT_MIGRATION"
    exit 0
    ;;

  *)
    fail_and_collect "preflight" "unknown action: $ACTION (use deploy, diagnose or rollback)"
    ;;
esac
