#!/usr/bin/env bash
set -euo pipefail

REPO_URL="${WRTPULSE_REPO_URL:-https://github.com/jyeager/wrtpulse.git}"
DEFAULT_INSTALL_DIR="/opt/wrtpulse"

# Ensure any temporary secret files are always wiped on exit.
TMP_SECRET_DIR=""
cleanup() {
  if [[ -n "${TMP_SECRET_DIR}" && -d "${TMP_SECRET_DIR}" ]]; then
    rm -rf "${TMP_SECRET_DIR}"
  fi
}
trap cleanup EXIT

info()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
ok()    { printf '\033[1;32m[OK]\033[0m %s\n' "$*"; }
warn()  { printf '\033[1;33m[WARN]\033[0m %s\n' "$*"; }
fatal() { printf '\033[1;31m[ERROR]\033[0m %s\n' "$*" >&2; exit 1; }

run_root() {
  if [[ "$(id -u)" -eq 0 ]]; then
    "$@"
  elif command -v sudo >/dev/null 2>&1; then
    sudo "$@"
  else
    fatal "Root privileges are required for: $* (install sudo or run as root)"
  fi
}

echo "============================================================"
echo "  wrtpulse Linux Docker Installer"
echo "============================================================"
echo

if [[ "$(uname -s)" != "Linux" ]]; then
  warn "This installer targets Linux Docker hosts (detected $(uname -s)). Continuing anyway..."
fi

install_docker_engine() {
  if command -v pacman >/dev/null 2>&1; then
    info "Detected Arch-based Linux (pacman) — installing docker and docker-compose..."
    run_root pacman -Sy --noconfirm --needed docker docker-compose
  elif command -v apk >/dev/null 2>&1; then
    info "Detected Alpine Linux (apk) — installing docker and docker-cli-compose..."
    run_root apk add --no-cache docker docker-cli-compose
  elif command -v zypper >/dev/null 2>&1; then
    info "Detected openSUSE (zypper) — installing docker and docker-compose..."
    run_root zypper install -y docker docker-compose
  else
    info "Installing Docker Engine via get.docker.com..."
    curl -fsSL https://get.docker.com | run_root sh
  fi

  if command -v systemctl >/dev/null 2>&1; then
    run_root systemctl enable --now docker || true
  fi
  if [[ "$(id -u)" -ne 0 ]]; then
    run_root usermod -aG docker "${USER}" || true
  fi
}

# 1. Host preflight checks (git, docker, docker compose v2)
info "Checking prerequisites (git, docker, docker compose)..."
if ! command -v git >/dev/null 2>&1; then
  fatal "git is not installed. Install it first (e.g., sudo pacman -S git or sudo apt-get install -y git) and re-run."
fi
if ! command -v docker >/dev/null 2>&1; then
  echo "Docker is not installed on this machine."
  read -r -p "Install Docker Engine and Docker Compose now? [y/N] " install_docker
  if [[ "${install_docker:-N}" =~ ^[Yy]$ ]]; then
    install_docker_engine
  else
    fatal "Docker is required. Install Docker Engine + Compose plugin and re-run."
  fi
fi

DOCKER_CMD=(docker)
if ! docker info >/dev/null 2>&1; then
  if command -v sudo >/dev/null 2>&1 && sudo docker info >/dev/null 2>&1; then
    DOCKER_CMD=(sudo docker)
    warn "Using 'sudo docker' because your user cannot access the Docker socket without sudo."
  elif command -v systemctl >/dev/null 2>&1; then
    info "Docker daemon is not running — starting docker.service..."
    run_root systemctl start docker || true
    if docker info >/dev/null 2>&1; then
      DOCKER_CMD=(docker)
    elif command -v sudo >/dev/null 2>&1 && sudo docker info >/dev/null 2>&1; then
      DOCKER_CMD=(sudo docker)
    else
      fatal "Cannot communicate with the Docker daemon. Ensure Docker is running (sudo systemctl start docker)."
    fi
  else
    fatal "Cannot communicate with the Docker daemon. Ensure Docker is running (sudo systemctl start docker)."
  fi
fi

if ! "${DOCKER_CMD[@]}" compose version >/dev/null 2>&1; then
  if command -v pacman >/dev/null 2>&1; then
    read -r -p "Docker Compose plugin is missing. Install 'docker-compose' via pacman now? [Y/n] " install_compose
    if [[ "${install_compose:-Y}" =~ ^[Yy]$ ]]; then
      run_root pacman -Sy --noconfirm --needed docker-compose
    fi
  fi
  if ! "${DOCKER_CMD[@]}" compose version >/dev/null 2>&1; then
    fatal "Docker Compose v2 plugin ('docker compose') is required. Install docker-compose-plugin (or docker-compose on Arch/CachyOS) and re-run."
  fi
fi
ok "Prerequisites verified ($(git --version | head -n1), $("${DOCKER_CMD[@]}" compose version))."

# 2. Locate or clone the wrtpulse repository
SCRIPT_PATH="${BASH_SOURCE[0]:-}"
INSTALL_DIR=""
if [[ -n "${SCRIPT_PATH}" && -f "${SCRIPT_PATH}" ]]; then
  CANDIDATE_DIR="$(cd "$(dirname "${SCRIPT_PATH}")/.." && pwd)"
  if [[ -f "${CANDIDATE_DIR}/deploy/docker-compose.yml" ]]; then
    INSTALL_DIR="${CANDIDATE_DIR}"
  fi
fi

if [[ -z "${INSTALL_DIR}" ]]; then
  read -r -p "Install directory [${DEFAULT_INSTALL_DIR}]: " chosen_dir
  INSTALL_DIR="${chosen_dir:-${DEFAULT_INSTALL_DIR}}"
  if [[ -d "${INSTALL_DIR}/.git" ]]; then
    info "Using existing repository at ${INSTALL_DIR}"
  else
    info "Cloning wrtpulse into ${INSTALL_DIR}..."
    if [[ -w "$(dirname "${INSTALL_DIR}")" ]]; then
      git clone "${REPO_URL}" "${INSTALL_DIR}"
    else
      run_root mkdir -p "${INSTALL_DIR}"
      run_root chown "$(id -u):$(id -g)" "${INSTALL_DIR}"
      git clone "${REPO_URL}" "${INSTALL_DIR}"
    fi
  fi
fi

DEPLOY_DIR="${INSTALL_DIR}/deploy"
SECRETS_DIR="${DEPLOY_DIR}/secrets"
SECRET_FILE="${SECRETS_DIR}/wrtpulse_master_key"
ENV_FILE="${DEPLOY_DIR}/.env"
COMPOSE_FILE="${DEPLOY_DIR}/docker-compose.yml"

ok "Using wrtpulse directory: ${INSTALL_DIR}"

# 3. RESTORE-FIRST FLOW: Ask for a backup file BEFORE asking redundant config questions!
RESTORE_MODE="" # "" | "enc" | "db"
RESTORE_FILE=""
RESTORE_MOUNT_FILE=""
RESTORE_SECRET_VALUE=""
SKIP_TRUSTED_PROXIES=0
SKIP_SYSLOG_PROMPT=0
RESTORED_TRUSTED_PROXIES=""
RESTORED_SYSLOG_ENABLED=0
RESTORED_SYSLOG_PORT=5514

echo
read -r -p "Do you have a wrtpulse backup file to restore (.wrtpulse-backup.enc or .db)? [y/N] " want_restore
if [[ "${want_restore:-N}" =~ ^[Yy]$ ]]; then
  while true; do
    read -r -p "Path to backup file: " raw_restore_path
    # Expand leading ~ if entered interactively
    raw_restore_path="${raw_restore_path/#\~/$HOME}"
    if [[ -z "${raw_restore_path}" ]]; then
      warn "Skipping restore."
      break
    fi
    if [[ ! -f "${raw_restore_path}" ]]; then
      warn "File not found: ${raw_restore_path}. Please check the path or press Enter to skip."
      continue
    fi
    RESTORE_FILE="$(cd "$(dirname "${raw_restore_path}")" && pwd)/$(basename "${raw_restore_path}")"
    if [[ "${RESTORE_FILE}" == *.db || "${RESTORE_FILE}" == *.sqlite || "${RESTORE_FILE}" == *.sqlite3 ]]; then
      RESTORE_MODE="db"
      SKIP_TRUSTED_PROXIES=1
      SKIP_SYSLOG_PROMPT=1
      ok "Selected raw SQLite snapshot: ${RESTORE_FILE}"
    else
      RESTORE_MODE="enc"
      ok "Selected encrypted portable backup: ${RESTORE_FILE}"
      TMP_SECRET_DIR="$(mktemp -d)"
      chmod 755 "${TMP_SECRET_DIR}"
      # Copy backup to a temp file readable by container UID 10001 (cleaned up on EXIT).
      cp "${RESTORE_FILE}" "${TMP_SECRET_DIR}/backup.enc"
      chmod 644 "${TMP_SECRET_DIR}/backup.enc"
      RESTORE_MOUNT_FILE="${TMP_SECRET_DIR}/backup.enc"
      echo "Enter the backup passphrase (or source host master key if encrypted with master key,"
      echo "or press Enter if using the same master key as this host):"
      read -r -s -p "Backup passphrase / source key (hidden): " RESTORE_SECRET_VALUE
      echo
    fi
    break
  done
fi

# 4. Master Encryption Key Setup (isolated Docker secret)
echo
info "Master Encryption Key Setup (Docker Secret)"
mkdir -p "${SECRETS_DIR}"
chmod 700 "${SECRETS_DIR}"

if [[ -s "${SECRET_FILE}" ]]; then
  echo "An existing master key was found at ${SECRET_FILE}."
  read -r -p "Keep existing key? [Y/n] " keep_choice
  if [[ "${keep_choice:-Y}" =~ ^[Nn]$ ]]; then
    rm -f "${SECRET_FILE}"
  fi
fi

if [[ ! -s "${SECRET_FILE}" ]]; then
  if [[ "${RESTORE_MODE}" == "db" ]]; then
    echo "Because you are restoring a raw SQLite .db snapshot, you MUST provide the exact"
    echo "master encryption key that was used on the original host."
    while true; do
      read -r -s -p "Original master encryption key (hidden): " user_key
      echo
      if [[ -z "${user_key}" ]]; then
        warn "A master key is required for a raw .db restore."
        continue
      fi
      read -r -s -p "Confirm master encryption key: " user_key_confirm
      echo
      if [[ "${user_key}" != "${user_key_confirm}" ]]; then
        warn "Keys did not match. Try again."
        continue
      fi
      printf '%s\n' "${user_key}" > "${SECRET_FILE}"
      unset user_key user_key_confirm
      break
    done
  else
    echo "Enter an existing master key (base64 key or passphrase), or press Enter to"
    echo "generate a new cryptographically random 256-bit key for this host:"
    read -r -s -p "Master encryption key (hidden, Enter to generate): " user_key
    echo
    if [[ -n "${user_key}" ]]; then
      read -r -s -p "Confirm master encryption key: " user_key_confirm
      echo
      if [[ "${user_key}" != "${user_key_confirm}" ]]; then
        fatal "Master encryption keys did not match."
      fi
      printf '%s\n' "${user_key}" > "${SECRET_FILE}"
      unset user_key user_key_confirm
      ok "Saved provided master key to ${SECRET_FILE} (mode 0600)."
    else
      if command -v openssl >/dev/null 2>&1; then
        openssl rand -base64 32 > "${SECRET_FILE}"
      else
        head -c 32 /dev/urandom | base64 | tr -d '\n' > "${SECRET_FILE}"
        printf '\n' >> "${SECRET_FILE}"
      fi
      ok "Generated new 256-bit master key at ${SECRET_FILE} (mode 0600)."
    fi
  fi
  chmod 600 "${SECRET_FILE}"
fi
# Ensure container user (UID 10001) can read the Docker secret bind mount while keeping mode 0600.
if [[ "$(id -u)" -eq 0 ]] || command -v sudo >/dev/null 2>&1; then
  chmod 755 "${SECRETS_DIR}"
  run_root chown 10001:10001 "${SECRET_FILE}"
  run_root chmod 600 "${SECRET_FILE}"
else
  chmod 755 "${SECRETS_DIR}"
  chmod 644 "${SECRET_FILE}"
fi

# 5. Build Docker image now (needed for inspecting/restoring encrypted backups and starting the service)
GIT_COMMIT="$(git -C "${INSTALL_DIR}" rev-parse --short HEAD 2>/dev/null || echo unknown)"
GIT_VERSION="$(git -C "${INSTALL_DIR}" describe --tags --always 2>/dev/null || echo "${GIT_COMMIT}")"
BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

export WRTPULSE_VERSION="${GIT_VERSION}"
export WRTPULSE_COMMIT="${GIT_COMMIT}"
export WRTPULSE_BUILD_TIME="${BUILD_TIME}"

info "Building wrtpulse Docker image (${GIT_VERSION})..."
"${DOCKER_CMD[@]}" compose -f "${COMPOSE_FILE}" build

# 6. If restoring an encrypted portable backup, inspect it NOW so we can skip answered questions!
if [[ "${RESTORE_MODE}" == "enc" ]]; then
  while true; do
    info "Inspecting backup archive to detect already-configured settings..."
    set +e
    INSPECT_JSON="$("${DOCKER_CMD[@]}" compose -f "${COMPOSE_FILE}" run --rm --no-deps \
      -e "WRTPULSE_RESTORE_SECRET=${RESTORE_SECRET_VALUE}" \
      -v "${RESTORE_MOUNT_FILE}:/restore/backup.enc:ro" \
      wrtpulse backup inspect \
      --file /restore/backup.enc \
      --passphrase-env WRTPULSE_RESTORE_SECRET \
      --source-key-env WRTPULSE_RESTORE_SECRET \
      --json)"
    INSPECT_RC=$?
    set -e
    if [[ "${INSPECT_RC}" -eq 0 ]]; then
      ok "Backup archive validated!"
      break
    fi
    warn "Could not decrypt or validate backup archive."
    read -r -p "[R]etry passphrase, [S]kip restore and continue install (restore via Web UI later), or [Q]uit? [R/s/q] " retry_choice
    case "${retry_choice:-R}" in
      [Rr])
        read -r -s -p "Backup passphrase / source key (hidden): " RESTORE_SECRET_VALUE
        echo
        ;;
      [Ss])
        warn "Skipping backup restore — continuing fresh install (you can restore anytime in Settings -> Backup & Restore)."
        RESTORE_MODE=""
        break
        ;;
      *)
        fatal "Installation cancelled."
        ;;
    esac
  done
fi

if [[ "${RESTORE_MODE}" == "enc" ]]; then
  # Parse key detected settings using standard POSIX tools (no jq dependency required).
  if echo "${INSPECT_JSON}" | grep -q '"has_auth_settings": true'; then
    SKIP_TRUSTED_PROXIES=1
    RESTORED_TRUSTED_PROXIES="$(echo "${INSPECT_JSON}" | sed -n 's/.*"trusted_proxies": "\([^"]*\)".*/\1/p' | head -n1)"
  fi
  if echo "${INSPECT_JSON}" | grep -q '"has_syslog_settings": true'; then
    SKIP_SYSLOG_PROMPT=1
    if echo "${INSPECT_JSON}" | grep -q '"syslog_listener_enabled": true'; then
      RESTORED_SYSLOG_ENABLED=1
      parsed_port="$(echo "${INSPECT_JSON}" | sed -n 's/.*"syslog_listener_port": \([0-9]*\).*/\1/p' | head -n1)"
      if [[ -n "${parsed_port}" && "${parsed_port}" -gt 0 ]]; then
        RESTORED_SYSLOG_PORT="${parsed_port}"
      fi
    fi
  fi

  node_cnt="$(echo "${INSPECT_JSON}" | sed -n 's/.*"node_count": \([0-9]*\).*/\1/p' | head -n1)"
  echo "  Detected in backup: ${node_cnt:-0} OpenWRT node(s), auth_settings=${SKIP_TRUSTED_PROXIES}, syslog_settings=${SKIP_SYSLOG_PROMPT}"
  echo "  Skipping configuration questions already answered by your backup."
fi

# 7. Remaining host-level configuration prompts (skipping anything answered by restore)
echo
info "Host Deployment Configuration"

DEFAULT_TZ="UTC"
if [[ -f /etc/timezone ]]; then
  DEFAULT_TZ="$(tr -d '[:space:]' < /etc/timezone)"
fi
read -r -p "HTTP listen port on this host [8080]: " WRTPULSE_PORT
WRTPULSE_PORT="${WRTPULSE_PORT:-8080}"

read -r -p "Timezone [${DEFAULT_TZ}]: " HOST_TZ
HOST_TZ="${HOST_TZ:-${DEFAULT_TZ}}"

TRUSTED_PROXIES="${RESTORED_TRUSTED_PROXIES}"
if [[ "${SKIP_TRUSTED_PROXIES}" -eq 0 ]]; then
  read -r -p "Trusted reverse proxy IP(s) (comma-separated, optional, Enter to skip): " TRUSTED_PROXIES
fi

ENABLE_SYSLOG_PORTS="${RESTORED_SYSLOG_ENABLED}"
SYSLOG_HOST_PORT="514"
SYSLOG_CONTAINER_PORT="${RESTORED_SYSLOG_PORT}"
if [[ "${SKIP_SYSLOG_PROMPT}" -eq 0 ]]; then
  read -r -p "Expose direct UDP/TCP syslog listener ports (off by default)? [y/N] " expose_syslog
  if [[ "${expose_syslog:-N}" =~ ^[Yy]$ ]]; then
    ENABLE_SYSLOG_PORTS=1
    read -r -p "Host syslog port [514 (use 5514 for rootless Docker)]: " SYSLOG_HOST_PORT
    SYSLOG_HOST_PORT="${SYSLOG_HOST_PORT:-514}"
  fi
elif [[ "${ENABLE_SYSLOG_PORTS}" -eq 1 ]]; then
  info "Restored backup has direct syslog listener enabled (port ${SYSLOG_CONTAINER_PORT}); enabling syslog port mapping."
  read -r -p "Host syslog port [514 (use 5514 for rootless Docker)]: " SYSLOG_HOST_PORT
  SYSLOG_HOST_PORT="${SYSLOG_HOST_PORT:-514}"
fi

cat > "${ENV_FILE}" <<EOF
# Generated by wrtpulse deploy/install.sh on $(date -u +%Y-%m-%dT%H:%M:%SZ)
WRTPULSE_PORT=${WRTPULSE_PORT}
TZ=${HOST_TZ}
WRTPULSE_TRUSTED_PROXIES=${TRUSTED_PROXIES}
WRTPULSE_SYSLOG_ENABLED=${ENABLE_SYSLOG_PORTS}
WRTPULSE_SYSLOG_HOST_PORT=${SYSLOG_HOST_PORT}
WRTPULSE_SYSLOG_CONTAINER_PORT=${SYSLOG_CONTAINER_PORT}
WRTPULSE_VERSION=${GIT_VERSION}
WRTPULSE_COMMIT=${GIT_COMMIT}
WRTPULSE_BUILD_TIME=${BUILD_TIME}
EOF
chmod 600 "${ENV_FILE}"
ok "Wrote deployment configuration to ${ENV_FILE}."

COMPOSE_FILE_ARGS=(-f "${DEPLOY_DIR}/docker-compose.yml")
if [[ "${ENABLE_SYSLOG_PORTS}" -eq 1 ]]; then
  COMPOSE_FILE_ARGS+=(-f "${DEPLOY_DIR}/docker-compose.syslog.yml")
fi

# 8. Execute Restore BEFORE starting the live HTTP server
if [[ "${RESTORE_MODE}" == "enc" ]]; then
  info "Restoring portable encrypted backup (re-encrypting secrets under this host's master key)..."
  "${DOCKER_CMD[@]}" compose --env-file "${ENV_FILE}" -f "${COMPOSE_FILE}" run --rm --no-deps \
    -e "WRTPULSE_RESTORE_SECRET=${RESTORE_SECRET_VALUE}" \
    -v "${RESTORE_MOUNT_FILE}:/restore/backup.enc:ro" \
    wrtpulse backup restore \
    --file /restore/backup.enc \
    --passphrase-env WRTPULSE_RESTORE_SECRET \
    --source-key-env WRTPULSE_RESTORE_SECRET
  unset RESTORE_SECRET_VALUE
  ok "Backup restored successfully!"
elif [[ "${RESTORE_MODE}" == "db" ]]; then
  info "Copying SQLite snapshot into /data/wrtpulse.db..."
  "${DOCKER_CMD[@]}" compose --env-file "${ENV_FILE}" -f "${COMPOSE_FILE}" run --rm --no-deps \
    --entrypoint /bin/sh \
    -v "${RESTORE_FILE}:/restore/source.db:ro" \
    wrtpulse -c "cp /restore/source.db /data/wrtpulse.db && chmod 600 /data/wrtpulse.db"
  ok "SQLite database restored!"
fi

# 9. Start wrtpulse container and verify health
info "Starting wrtpulse container..."
(cd "${DEPLOY_DIR}" && "${DOCKER_CMD[@]}" compose --env-file "${ENV_FILE}" "${COMPOSE_FILE_ARGS[@]}" up -d)

info "Waiting for wrtpulse health check on http://127.0.0.1:${WRTPULSE_PORT}/api/v1/health ..."
HEALTHY=0
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${WRTPULSE_PORT}/api/v1/health" >/dev/null 2>&1; then
    HEALTHY=1
    break
  fi
  sleep 2
done

if [[ "${HEALTHY}" -eq 1 ]]; then
  ok "wrtpulse is healthy and listening on port ${WRTPULSE_PORT}!"
else
  warn "Health check did not pass within 60s. Check logs with: ${DOCKER_CMD[*]} logs wrtpulse"
fi

# 10. Offer Start on Machine Boot (systemd) + wrtpulse-update CLI symlink
if command -v systemctl >/dev/null 2>&1 && [[ -d /etc/systemd/system ]]; then
  echo
  read -r -p "Start wrtpulse automatically when this machine boots (install systemd service)? [Y/n] " enable_boot
  if [[ "${enable_boot:-Y}" =~ ^[Yy]$ ]]; then
    DOCKER_BIN="$(command -v docker)"
    run_root systemctl enable docker >/dev/null 2>&1 || true
    SYSTEMD_COMPOSE_FILES="-f ${DEPLOY_DIR}/docker-compose.yml"
    if [[ "${ENABLE_SYSLOG_PORTS}" -eq 1 ]]; then
      SYSTEMD_COMPOSE_FILES="-f ${DEPLOY_DIR}/docker-compose.yml -f ${DEPLOY_DIR}/docker-compose.syslog.yml"
    fi
    run_root tee /etc/systemd/system/wrtpulse.service >/dev/null <<EOF
[Unit]
Description=wrtpulse OpenWRT Network Monitor
Requires=docker.service
After=docker.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
WorkingDirectory=${DEPLOY_DIR}
ExecStart=${DOCKER_BIN} compose --project-directory ${DEPLOY_DIR} --env-file ${ENV_FILE} ${SYSTEMD_COMPOSE_FILES} up -d
ExecStop=${DOCKER_BIN} compose --project-directory ${DEPLOY_DIR} --env-file ${ENV_FILE} ${SYSTEMD_COMPOSE_FILES} stop
TimeoutStartSec=0

[Install]
WantedBy=multi-user.target
EOF
    run_root systemctl daemon-reload
    run_root systemctl enable wrtpulse.service
    ok "Installed and enabled wrtpulse.service (will start automatically on boot)."

    # Wire host-side systemd path watcher so Admins can trigger one-click updates from the Web UI
    # without mounting /var/run/docker.sock inside the container.
    DATA_MOUNTPOINT="$("${DOCKER_CMD[@]}" inspect --format '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Source}}{{end}}{{end}}' wrtpulse 2>/dev/null || true)"
    if [[ -n "${DATA_MOUNTPOINT}" && -d "${DATA_MOUNTPOINT}" && -f "${DEPLOY_DIR}/update.sh" ]]; then
      run_root touch "${DATA_MOUNTPOINT}/.updater-watcher-active"
      run_root chmod 644 "${DATA_MOUNTPOINT}/.updater-watcher-active"
      run_root tee /etc/systemd/system/wrtpulse-updater.service >/dev/null <<EOF
[Unit]
Description=wrtpulse One-Click UI Updater
After=docker.service network-online.target

[Service]
Type=oneshot
ExecStart=${DEPLOY_DIR}/update.sh --data-dir ${DATA_MOUNTPOINT}
EOF
      run_root tee /etc/systemd/system/wrtpulse-updater.path >/dev/null <<EOF
[Unit]
Description=Watch for wrtpulse Web UI Update Requests

[Path]
PathExists=${DATA_MOUNTPOINT}/.update-request.json
Unit=wrtpulse-updater.service

[Install]
WantedBy=multi-user.target
EOF
      run_root systemctl daemon-reload
      run_root systemctl enable --now wrtpulse-updater.path
      ok "Enabled one-click Web UI updater watcher (wrtpulse-updater.path)."
    fi
  fi
fi

if [[ -f "${DEPLOY_DIR}/update.sh" ]]; then
  echo
  read -r -p "Install 'wrtpulse-update' command into /usr/local/bin? [Y/n] " install_symlink
  if [[ "${install_symlink:-Y}" =~ ^[Yy]$ ]]; then
    run_root ln -sf "${DEPLOY_DIR}/update.sh" /usr/local/bin/wrtpulse-update
    ok "Installed /usr/local/bin/wrtpulse-update"
  fi
fi

echo
echo "============================================================"
echo "  wrtpulse Installation Complete!"
echo "============================================================"
echo "  Web UI:      http://$(hostname -I 2>/dev/null | awk '{print $1}' || echo localhost):${WRTPULSE_PORT}/"
echo "  Install dir: ${INSTALL_DIR}"
echo "  Master key:  ${SECRET_FILE} (back this up securely!)"
echo "  Update cmd:  wrtpulse-update (or ${DEPLOY_DIR}/update.sh)"
echo "  Service:     sudo systemctl status wrtpulse"
echo "============================================================"
