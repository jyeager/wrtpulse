#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SECRETS_DIR="${SCRIPT_DIR}/secrets"
SECRET_FILE="${SECRETS_DIR}/wrtpulse_master_key"

echo "============================================================"
echo "  wrtpulse Docker Installer — Master Encryption Key Setup"
echo "============================================================"
echo
echo "wrtpulse encrypts router passwords, SSH keys, OAuth secrets,"
echo "and alert webhook tokens with AES-256-GCM using a master key"
echo "stored separately from SQLite as a Docker secret."
echo

mkdir -p "${SECRETS_DIR}"
chmod 700 "${SECRETS_DIR}"

if [[ -s "${SECRET_FILE}" ]]; then
  echo "An existing master key was found at:"
  echo "  ${SECRET_FILE}"
  read -r -p "Keep existing key? [Y/n] " keep_choice
  keep_choice="${keep_choice:-Y}"
  if [[ ! "${keep_choice}" =~ ^[Yy]$ ]]; then
    rm -f "${SECRET_FILE}"
  fi
fi

if [[ ! -s "${SECRET_FILE}" ]]; then
  echo "Enter an existing master key (base64 key or passphrase) to restore,"
  echo "or press Enter to generate a new cryptographically random 256-bit key:"
  read -r -s -p "Master encryption key (hidden): " user_key
  echo

  if [[ -n "${user_key}" ]]; then
    read -r -s -p "Confirm master encryption key: " user_key_confirm
    echo
    if [[ "${user_key}" != "${user_key_confirm}" ]]; then
      echo "Error: keys did not match. Aborting." >&2
      exit 1
    fi
    printf '%s\n' "${user_key}" > "${SECRET_FILE}"
    echo "Saved provided master key to ${SECRET_FILE} (mode 0600)."
  else
    if command -v openssl >/dev/null 2>&1; then
      openssl rand -base64 32 > "${SECRET_FILE}"
    else
      head -c 32 /dev/urandom | base64 | tr -d '\n' > "${SECRET_FILE}"
      printf '\n' >> "${SECRET_FILE}"
    fi
    echo "Generated new 256-bit master key at ${SECRET_FILE} (mode 0600)."
  fi
  chmod 600 "${SECRET_FILE}"
  echo
  echo "IMPORTANT: Store a backup copy of this key in your password manager."
  echo "Admins can also retrieve/download a backup copy anytime in:"
  echo "  Settings -> Access & Auth -> Encryption Key & Backup"
fi

echo
read -r -p "Start wrtpulse with Docker Compose now? [Y/n] " start_choice
start_choice="${start_choice:-Y}"
if [[ "${start_choice}" =~ ^[Yy]$ ]]; then
  docker compose -f "${SCRIPT_DIR}/docker-compose.yml" up -d --build
  echo
  echo "wrtpulse is starting! Open http://localhost:8080/ once healthy."
else
  echo
  echo "To start later, run:"
  echo "  docker compose -f ${SCRIPT_DIR}/docker-compose.yml up -d --build"
fi
