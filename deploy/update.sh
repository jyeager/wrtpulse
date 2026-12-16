#!/usr/bin/env bash
set -euo pipefail

# Resolve symlink if invoked via /usr/local/bin/wrtpulse-update
SOURCE_PATH="${BASH_SOURCE[0]}"
while [[ -L "${SOURCE_PATH}" ]]; do
  LINK_DIR="$(cd -P "$(dirname "${SOURCE_PATH}")" && pwd)"
  SOURCE_PATH="$(readlink "${SOURCE_PATH}")"
  [[ "${SOURCE_PATH}" != /* ]] && SOURCE_PATH="${LINK_DIR}/${SOURCE_PATH}"
done
DEPLOY_DIR="$(cd -P "$(dirname "${SOURCE_PATH}")" && pwd)"
INSTALL_DIR="$(cd -P "${DEPLOY_DIR}/.." && pwd)"
ENV_FILE="${DEPLOY_DIR}/.env"

TARGET_REF="main"
FORCE_REBUILD=0
AUTO_STASH=0
UI_DATA_DIR=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --ref)
      TARGET_REF="${2:-}"
      shift 2
      ;;
    --data-dir)
      UI_DATA_DIR="${2:-}"
      shift 2
      ;;
    --force)
      FORCE_REBUILD=1
      shift
      ;;
    --stash)
      AUTO_STASH=1
      shift
      ;;
    -h|--help)
      echo "Usage: $(basename "$0") [--ref <branch|tag>] [--force] [--stash] [--data-dir <path>]"
      echo "  --ref <branch|tag>  Git branch or release tag to pull from GitHub (default: main)"
      echo "  --force             Rebuild & restart even if already on the latest commit"
      echo "  --stash             Stash local tracked modifications before pulling"
      echo "  --data-dir <path>   Host /data mountpoint for UI status reporting (used by wrtpulse-updater.service)"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

UPDATE_STARTED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
UI_LOG_FILE=""
if [[ -n "${UI_DATA_DIR}" && -d "${UI_DATA_DIR}" ]]; then
  UI_LOG_FILE="${UI_DATA_DIR}/.update.log"
  : > "${UI_LOG_FILE}"
  chmod 644 "${UI_LOG_FILE}" || true
  # Mirror all script stdout/stderr (stripping ANSI codes) into .update.log for live UI visibility.
  exec > >(tee -a >(sed -u -r 's/\x1B\[[0-9;]*[mK]//g' >> "${UI_LOG_FILE}")) 2>&1
fi

write_ui_status() {
  local state="$1"
  local msg="$2"
  local from_sha="${3:-}"
  local to_sha="${4:-}"
  local step_idx="${5:-0}"
  local pct="${6:-0}"
  [[ -z "${UI_DATA_DIR}" || ! -d "${UI_DATA_DIR}" ]] && return 0
  local now
  now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  # Escape double quotes in message for clean JSON.
  msg="${msg//\"/\'}"
  cat > "${UI_DATA_DIR}/.update-status.json" <<EOF
{
  "state": "${state}",
  "message": "${msg}",
  "target_ref": "${TARGET_REF}",
  "started_at": "${UPDATE_STARTED_AT}",
  "updated_at": "${now}",
  "from_commit": "${from_sha}",
  "to_commit": "${to_sha}",
  "step_index": ${step_idx},
  "total_steps": 6,
  "progress_pct": ${pct}
}
EOF
  chmod 644 "${UI_DATA_DIR}/.update-status.json" || true
}

# If triggered from the UI, read target_ref and consume the trigger file immediately.
if [[ -n "${UI_DATA_DIR}" && -f "${UI_DATA_DIR}/.update-request.json" ]]; then
  parsed_ref="$(sed -n 's/.*"target_ref": "\([^"]*\)".*/\1/p' "${UI_DATA_DIR}/.update-request.json" | head -n1 || true)"
  if [[ -n "${parsed_ref}" ]]; then
    TARGET_REF="${parsed_ref}"
  fi
  rm -f "${UI_DATA_DIR}/.update-request.json"
fi

info()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
ok()    { printf '\033[1;32m[OK]\033[0m %s\n' "$*"; }
warn()  { printf '\033[1;33m[WARN]\033[0m %s\n' "$*"; }
fatal() { printf '\033[1;31m[ERROR]\033[0m %s\n' "$*" >&2; exit 1; }

DOCKER_CMD=(docker)
if ! docker info >/dev/null 2>&1; then
  if command -v sudo >/dev/null 2>&1 && sudo docker info >/dev/null 2>&1; then
    DOCKER_CMD=(sudo docker)
  else
    fatal "Cannot communicate with Docker daemon."
  fi
fi

COMPOSE_ARGS=(compose --project-directory "${DEPLOY_DIR}" -f "${DEPLOY_DIR}/docker-compose.yml")
if [[ -f "${ENV_FILE}" ]]; then
  COMPOSE_ARGS+=(--env-file "${ENV_FILE}")
  if grep -qE '^WRTPULSE_SYSLOG_ENABLED=1$' "${ENV_FILE}"; then
    COMPOSE_ARGS+=(-f "${DEPLOY_DIR}/docker-compose.syslog.yml")
  fi
fi

WRTPULSE_PORT="8080"
if [[ -f "${ENV_FILE}" ]]; then
  parsed_port="$(grep -E '^WRTPULSE_PORT=' "${ENV_FILE}" | tail -n1 | cut -d= -f2- || true)"
  [[ -n "${parsed_port}" ]] && WRTPULSE_PORT="${parsed_port}"
fi

echo "============================================================"
echo "  wrtpulse GitHub Updater (${INSTALL_DIR})"
echo "============================================================"

# 1. Check git cleanliness
if ! git -C "${INSTALL_DIR}" diff --quiet || ! git -C "${INSTALL_DIR}" diff --cached --quiet; then
  if [[ "${AUTO_STASH}" -eq 1 ]]; then
    warn "Stashing local tracked modifications..."
    git -C "${INSTALL_DIR}" stash push -m "wrtpulse-update-$(date -u +%Y%m%d-%H%M%S)"
  else
    fatal "Repository has uncommitted tracked changes. Commit/stash them or re-run with --stash."
  fi
fi

PREV_COMMIT="$(git -C "${INSTALL_DIR}" rev-parse HEAD)"
PREV_SHORT="$(git -C "${INSTALL_DIR}" rev-parse --short HEAD)"

info "Fetching updates from GitHub (origin ${TARGET_REF})..."
write_ui_status "fetching" "Fetching latest updates from GitHub (${TARGET_REF})..." "${PREV_SHORT}" "" 2 20
git -C "${INSTALL_DIR}" fetch --tags origin

if git -C "${INSTALL_DIR}" rev-parse --verify "origin/${TARGET_REF}" >/dev/null 2>&1; then
  TARGET_SHA="$(git -C "${INSTALL_DIR}" rev-parse "origin/${TARGET_REF}")"
  IS_BRANCH=1
elif git -C "${INSTALL_DIR}" rev-parse --verify "refs/tags/${TARGET_REF}" >/dev/null 2>&1; then
  TARGET_SHA="$(git -C "${INSTALL_DIR}" rev-parse "refs/tags/${TARGET_REF}^{commit}")"
  IS_BRANCH=0
else
  write_ui_status "error" "GitHub ref '${TARGET_REF}' not found on origin." "${PREV_SHORT}" "" 2 100
  fatal "GitHub ref '${TARGET_REF}' not found on origin."
fi

RUNNING_COMMIT=""
if "${DOCKER_CMD[@]}" ps --format '{{.Names}}' | grep -qx 'wrtpulse'; then
  RUNNING_COMMIT="$("${DOCKER_CMD[@]}" "${COMPOSE_ARGS[@]}" exec -T wrtpulse /usr/local/bin/wrtpulse version --json 2>/dev/null | sed -n 's/.*"commit": "\([^"]*\)".*/\1/p' | head -n1 || true)"
fi

if [[ "${PREV_COMMIT}" == "${TARGET_SHA}" && "${FORCE_REBUILD}" -eq 0 ]]; then
  if [[ -z "${RUNNING_COMMIT}" || "${TARGET_SHA}" == "${RUNNING_COMMIT}"* ]]; then
    write_ui_status "completed" "wrtpulse is already up to date at ${PREV_SHORT}." "${PREV_SHORT}" "${PREV_SHORT}" 6 100
    ok "wrtpulse is already up to date at ${PREV_SHORT} (${TARGET_REF})."
    exit 0
  fi
  warn "Git is at ${PREV_SHORT}, but running container is still on ${RUNNING_COMMIT} — rebuilding container!"
fi

echo
info "Incoming changes (${PREV_SHORT}..${TARGET_SHA:0:7}):"
git -C "${INSTALL_DIR}" log --oneline "${PREV_COMMIT}..${TARGET_SHA}" || true
echo

# 2. Pre-update hot SQLite safety snapshot (keep latest 3)
if "${DOCKER_CMD[@]}" ps --format '{{.Names}}' | grep -qx 'wrtpulse'; then
  SNAP_NAME="pre-update-$(date -u +%Y%m%d-%H%M%S).db"
  info "Creating pre-update SQLite safety snapshot (/data/backups/${SNAP_NAME})..."
  write_ui_status "snapshotting" "Creating pre-update SQLite safety snapshot (${SNAP_NAME})..." "${PREV_SHORT}" "${TARGET_SHA:0:7}" 3 35
  if "${DOCKER_CMD[@]}" "${COMPOSE_ARGS[@]}" exec -T wrtpulse \
    /usr/local/bin/wrtpulse backup snapshot \
    --out "/data/backups/${SNAP_NAME}" \
    --keep 3 \
    --prune-prefix "pre-update-"; then
    ok "Pre-update safety snapshot saved."
  else
    warn "Could not create pre-update snapshot (container may be on an older build without backup CLI). Continuing..."
  fi
fi

# 3. Pull / checkout target ref
info "Updating git working tree to ${TARGET_REF}..."
write_ui_status "pulling" "Pulling latest commits (${PREV_SHORT} -> ${TARGET_SHA:0:7}) from GitHub..." "${PREV_SHORT}" "${TARGET_SHA:0:7}" 4 50
if [[ "${IS_BRANCH}" -eq 1 ]]; then
  git -C "${INSTALL_DIR}" checkout "${TARGET_REF}"
  git -C "${INSTALL_DIR}" pull --ff-only origin "${TARGET_REF}"
else
  git -C "${INSTALL_DIR}" checkout --detach "${TARGET_SHA}"
fi

NEW_COMMIT="$(git -C "${INSTALL_DIR}" rev-parse --short HEAD)"
NEW_VERSION="$(git -C "${INSTALL_DIR}" describe --tags --always 2>/dev/null || echo "${NEW_COMMIT}")"
BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

rollback() {
  warn "Update failed! Rolling back to previous commit ${PREV_SHORT}..."
  write_ui_status "rolled_back" "Update to ${NEW_COMMIT} failed; rolled back to ${PREV_SHORT}." "${PREV_SHORT}" "${NEW_COMMIT}" 6 100
  git -C "${INSTALL_DIR}" checkout "${PREV_COMMIT}" >/dev/null 2>&1 || true
  WRTPULSE_VERSION="${PREV_SHORT}" WRTPULSE_COMMIT="${PREV_SHORT}" WRTPULSE_BUILD_TIME="${BUILD_TIME}" \
    "${DOCKER_CMD[@]}" "${COMPOSE_ARGS[@]}" up -d --build || true
  fatal "Update aborted and rolled back to ${PREV_SHORT}. Check logs with: ${DOCKER_CMD[*]} logs wrtpulse"
}

# 4. Rebuild & restart container
info "Rebuilding and restarting wrtpulse (${NEW_VERSION})..."
write_ui_status "rebuilding" "Building Docker image and restarting container (${NEW_COMMIT})..." "${PREV_SHORT}" "${NEW_COMMIT}" 5 70
if ! WRTPULSE_VERSION="${NEW_VERSION}" WRTPULSE_COMMIT="${NEW_COMMIT}" WRTPULSE_BUILD_TIME="${BUILD_TIME}" \
  "${DOCKER_CMD[@]}" "${COMPOSE_ARGS[@]}" up -d --build; then
  rollback
fi

# Update build metadata in deploy/.env if present
if [[ -f "${ENV_FILE}" ]]; then
  grep -v -E '^WRTPULSE_(VERSION|COMMIT|BUILD_TIME)=' "${ENV_FILE}" > "${ENV_FILE}.tmp" || true
  cat >> "${ENV_FILE}.tmp" <<EOF
WRTPULSE_VERSION=${NEW_VERSION}
WRTPULSE_COMMIT=${NEW_COMMIT}
WRTPULSE_BUILD_TIME=${BUILD_TIME}
EOF
  mv "${ENV_FILE}.tmp" "${ENV_FILE}"
  chmod 600 "${ENV_FILE}"
fi

# 5. Healthcheck verification with automatic rollback
info "Verifying health at http://127.0.0.1:${WRTPULSE_PORT}/api/v1/health ..."
write_ui_status "verifying" "Waiting for updated container to pass /api/v1/health..." "${PREV_SHORT}" "${NEW_COMMIT}" 6 90
HEALTHY=0
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${WRTPULSE_PORT}/api/v1/health" >/dev/null 2>&1; then
    HEALTHY=1
    break
  fi
  sleep 2
done

if [[ "${HEALTHY}" -ne 1 ]]; then
  warn "Container logs (last 40 lines):"
  "${DOCKER_CMD[@]}" logs --tail 40 wrtpulse || true
  rollback
fi

# Ensure existing systemd unit stops cleanly instead of tearing down the container on reboot,
# and remove any stale pre-pinned duplicate images (deploy-wrtpulse / wrtpulse-wrtpulse).
if [[ -f /etc/systemd/system/wrtpulse.service ]] && grep -qE 'ExecStop=.* down$' /etc/systemd/system/wrtpulse.service; then
  info "Updating wrtpulse.service to use 'stop' instead of 'down' on shutdown..."
  if [[ $(id -u) -eq 0 ]]; then
    sed -i -E 's/(ExecStop=.*) down$/\1 stop/' /etc/systemd/system/wrtpulse.service || true
    systemctl daemon-reload >/dev/null 2>&1 || true
  elif command -v sudo >/dev/null 2>&1; then
    sudo sed -i -E 's/(ExecStop=.*) down$/\1 stop/' /etc/systemd/system/wrtpulse.service || true
    sudo systemctl daemon-reload >/dev/null 2>&1 || true
  fi
fi
for stale_img in deploy-wrtpulse:latest wrtpulse-wrtpulse:latest; do
  if "${DOCKER_CMD[@]}" image inspect "${stale_img}" >/dev/null 2>&1; then
    "${DOCKER_CMD[@]}" rmi "${stale_img}" >/dev/null 2>&1 || true
  fi
done

write_ui_status "completed" "Updated wrtpulse from ${PREV_SHORT} to ${NEW_COMMIT} (${NEW_VERSION})." "${PREV_SHORT}" "${NEW_COMMIT}" 6 100
ok "wrtpulse successfully updated from ${PREV_SHORT} to ${NEW_COMMIT} (${NEW_VERSION})!"
