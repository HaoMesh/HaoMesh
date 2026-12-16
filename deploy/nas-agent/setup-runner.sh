#!/usr/bin/env bash
# One-time setup for a GitHub Actions self-hosted runner on the NAS.
#
# Usage on the NAS (as a user that can run `docker` commands):
#   export GITHUB_TOKEN=...        # PAT with repo administration/actions write
#   export HAOMESH_NAS_DIR=/volume1/docker/haomesh
#   bash setup-runner.sh
#
# The runner only makes outbound HTTPS connections to GitHub; no inbound port
# is opened on the NAS. GitHub self-hosted runner jobs do not consume hosted
# minutes, so deploy-nas.yml remains free for manual/automatic deployments.
set -euo pipefail

REPO_SLUG=${HAOMESH_REPO:-HaoMesh/HaoMesh}
RUNNER_DIR=${RUNNER_DIR:-"$HOME/actions-runner-haomesh"}
RUNNER_NAME=${RUNNER_NAME:-"$(hostname)-haomesh-nas"}
RUNNER_LABELS=${RUNNER_LABELS:-haomesh-nas}
DEPLOY_DIR=${HAOMESH_NAS_DIR:-/volume1/docker/haomesh}

if ! command -v docker >/dev/null 2>&1; then
  echo "docker CLI not found on this host" >&2
  exit 1
fi
if ! docker info >/dev/null 2>&1; then
  echo "current user cannot access the Docker daemon; add the user to the docker group first" >&2
  exit 1
fi
if [ ! -d "$DEPLOY_DIR" ]; then
  echo "warning: deploy dir $DEPLOY_DIR not found yet; create it and place docker-compose.yml + .env there before deploying" >&2
fi

TOKEN=${GITHUB_TOKEN:-${GH_TOKEN:-}}
if [ -z "$TOKEN" ]; then
  echo "GITHUB_TOKEN is required (PAT with repo Actions runner registration permission)" >&2
  exit 1
fi

case "$(uname -s)" in
  Linux) ;;
  *) echo "this setup script targets the Linux NAS" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) RUNNER_ARCH=x64 ;;
  aarch64|arm64) RUNNER_ARCH=arm64 ;;
  *) echo "unsupported CPU architecture: $(uname -m)" >&2; exit 1 ;;
esac

if [ -f "$RUNNER_DIR/.runner" ]; then
  echo "runner already configured in $RUNNER_DIR; starting it without re-registering"
else
  echo "resolving latest GitHub Actions runner version..."
  VERSION=$(curl -fsSL https://api.github.com/repos/actions/runner/releases/latest \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"v\([^"]*\)".*/\1/p' | head -n 1)
  if [ -z "$VERSION" ]; then
    echo "could not resolve the latest actions/runner release" >&2
    exit 1
  fi
  echo "downloading actions runner v$VERSION ($RUNNER_ARCH)..."
  mkdir -p "$RUNNER_DIR"
  TARBALL="$RUNNER_DIR/actions-runner-linux-${RUNNER_ARCH}-${VERSION}.tar.gz"
  curl -fsSL -o "$TARBALL" \
    "https://github.com/actions/runner/releases/download/v${VERSION}/actions-runner-linux-${RUNNER_ARCH}-${VERSION}.tar.gz"
  tar -xzf "$TARBALL" -C "$RUNNER_DIR"
  rm -f "$TARBALL"

  echo "requesting a runner registration token..."
  REG_TOKEN=$(curl -fsSL -X POST \
    -H "Authorization: Bearer $TOKEN" \
    -H "Accept: application/vnd.github+json" \
    -H "X-GitHub-Api-Version: 2022-11-28" \
    "https://api.github.com/repos/${REPO_SLUG}/actions/runners/registration-token" \
    | sed -n 's/.*"token"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)
  if [ -z "$REG_TOKEN" ]; then
    echo "failed to obtain runner registration token (check the PAT permissions)" >&2
    exit 1
  fi
  (
    cd "$RUNNER_DIR"
    ./config.sh \
      --url "https://github.com/${REPO_SLUG}" \
      --token "$REG_TOKEN" \
      --name "$RUNNER_NAME" \
      --labels "$RUNNER_LABELS" \
      --work "$RUNNER_DIR/_work" \
      --unattended \
      --replace
  )
fi

if [ "$(id -u)" -eq 0 ]; then
  printf 'RUNNER_ALLOW_RUNASROOT=1\n' >> "$RUNNER_DIR/.env"
fi

echo
echo "Runner configured: name=$RUNNER_NAME labels=$RUNNER_LABELS dir=$RUNNER_DIR"
if command -v systemctl >/dev/null 2>&1 && systemctl list-units >/dev/null 2>&1; then
  if [ "$(id -u)" -eq 0 ]; then
    (cd "$RUNNER_DIR" && ./svc.sh install && ./svc.sh start)
  else
    echo "systemd detected; install the service with:"
    echo "  sudo $RUNNER_DIR/svc.sh install $USER && sudo $RUNNER_DIR/svc.sh start"
  fi
else
  echo "No usable systemd detected (common on NAS). Start the runner persistently with your NAS task scheduler:"
  echo "  cd $RUNNER_DIR && ./run.sh"
  echo "or for an immediate background start:"
  echo "  cd $RUNNER_DIR && nohup ./run.sh > runner.log 2>&1 &"
fi
echo
echo "Next: in GitHub set repository variable HAOMESH_NAS_DIR=$DEPLOY_DIR"
echo "Then run Actions -> deploy-nas -> Run workflow (action=deploy), or trigger via API."
