# PRD 0007: Linux Docker Installer, Boot Auto-Start & GitHub Updater (Epic)

- **Status:** Implemented
- **Author:** @jyeager
- **Created:** 2026-12-12
- **Updated:** 2026-12-12

## 1. Problem Statement

Setting up `wrtpulse` on a fresh Linux machine (e.g., Raspberry Pi, Ubuntu/Debian mini PC, Proxmox LXC/VM, or home server) currently requires manually installing Docker, cloning the repository, configuring environment variables and secret files, building/starting containers, wiring boot auto-start, and manually restoring a backup through the Web UI after boot. Keeping a deployed instance up to date with new releases from GitHub similarly requires manual `git pull`, safety backups, image rebuilds, and container restarts.

Users need a turnkey, guided **Linux installer** and **GitHub updater** that handles end-to-end Docker setup, encryption key provisioning, optional backup restore during install, boot auto-start, and safe one-command updates with automatic rollback protection.

## 2. Goals

- **Turnkey Linux Installation (`deploy/install.sh` + one-line bootstrap):** Guide the user from a clean Linux host to a running, healthy `wrtpulse` Docker container—checking/verifying Docker & Docker Compose, configuring ports & optional syslog/proxy settings, provisioning the Docker secret master key, optionally restoring an existing backup file, and starting the stack.
- **Restore-First Interactive Install Flow:**
  - Ask for an optional **restore file first** (`.wrtpulse-backup.enc` portable archive from PRD 0006, or a raw SQLite `.db` snapshot) plus its passphrase/source key.
  - When a restore file is provided, inspect its contents and **automatically skip** any setup questions already answered by the backup (such as trusted reverse proxy IPs, direct syslog listener ports, and already-configured settings), only asking for host-level choices not covered by the backup (e.g., target host HTTP port override, new-host Docker secret key generation/reuse, and start-on-boot).
  - Prompt for an existing master encryption key (hidden input) or auto-generate a 256-bit random key stored in `deploy/secrets/wrtpulse_master_key` (`0600`), isolated from `/data/wrtpulse.db`.
  - Restore all nodes, topology, layout, devices, auth, reverse proxy, syslog sources, and alert rules **before** the web server starts accepting traffic.
- **Start on Machine Boot (`systemd` + Docker restart policy):** Offer to install and enable a `systemd` unit (`/etc/systemd/system/wrtpulse.service`) alongside Docker's `restart: unless-stopped` policy so `wrtpulse` starts reliably on machine reboot and can be managed via `systemctl status/restart wrtpulse`.
- **Safe GitHub Update Workflow (`deploy/update.sh` / `wrtpulse-update`):**
  - Fetch and inspect updates from GitHub (`https://github.com/jyeager/wrtpulse.git`, supporting `main` or release tags).
  - Automatically take a pre-update SQLite safety snapshot (`VACUUM INTO`) before rebuilding.
  - Rebuild and recreate the Docker container cleanly with zero loss of `/data` or Docker secrets.
  - Verify `/api/v1/health` after restart, and offer/perform rollback if the updated container fails health checks.
- **Headless CLI Subcommands (`wrtpulse backup ...`):** Support running `wrtpulse backup restore`, `wrtpulse backup export`, and `wrtpulse backup snapshot` directly via `docker compose run --rm` so both the installer and updater operate cleanly without needing to log into the Web UI first.

## 3. Non-Goals

- Unattended remote self-modification of the host's Docker daemon from inside the unprivileged `wrtpulse` container (the container will **not** mount `/var/run/docker.sock` to preserve least-privilege isolation; updates run on the host via `wrtpulse-update` / `deploy/update.sh`).
- Native Windows or macOS installers (Linux Docker hosts are the target deployment platform).
- Custom Kubernetes Helm charts or multi-node Docker Swarm orchestration.

## 4. User Stories

- As a home network admin setting up a fresh Linux box, I want to run a single install script that checks Docker, asks for my encryption key and optional `.wrtpulse-backup.enc` restore file, sets up the Docker containers, and offers to enable start-on-boot so I am fully migrated in minutes.
- As a home network admin, I want to run a single update command (`wrtpulse-update` or `./deploy/update.sh`) that pulls the latest changes from GitHub, backs up my database first, rebuilds and restarts the container, and confirms `wrtpulse` is healthy.
- As a home network admin, I want to see in the `wrtpulse` UI whether a newer version is available on GitHub and copy the exact update command.

## 5. Functional Requirements

### 5.1 Headless Backup & Version CLI (`cmd/wrtpulse`)
1. **Version & Build Metadata:** Embed build version, Git commit SHA, and build timestamp via Go `-ldflags` during Docker builds, exposed via `wrtpulse version` and `GET /api/v1/system/version`.
2. **Headless Backup Subcommands:**
   - `wrtpulse backup restore --file <path> [--passphrase-file <path> | --passphrase-env <VAR> | --source-key-file <path>] [--categories <csv>]` — validates and restores a `.wrtpulse-backup.enc` archive directly against `/data/wrtpulse.db` using the container's active Docker secret master key, re-encrypting all secrets automatically.
   - `wrtpulse backup snapshot --out <path>` — runs a hot SQLite `VACUUM INTO` snapshot (used by the updater before every upgrade).
   - `wrtpulse backup export --out <path> [--passphrase-env <VAR> | --master-key]` — enables cron-friendly headless exports.

### 5.2 Complete Linux Installer (`deploy/install.sh`)
3. **Host Preflight & Dependency Checks:**
   - Detect Linux distro, architecture (`amd64`/`arm64`), `git`, `docker`, and `docker compose` (v2 plugin).
   - If Docker or Git is missing, offer to install via the distro's official package manager or print exact install commands and exit cleanly.
   - Verify the current user can communicate with the Docker daemon (or instruct running with `sudo` / adding user to `docker` group).
4. **Repository & Directory Setup:**
   - Support running either from an already-cloned repo or as a standalone curl/download bootstrap script that clones `https://github.com/jyeager/wrtpulse.git` into a chosen install directory (default `/opt/wrtpulse`).
5. **Optional Restore File First (Smart Skip):**
   - Immediately after preflight & install directory selection, ask: `"Do you have a wrtpulse backup file to restore? [y/N]"`
   - If yes, prompt for the local path to a `.wrtpulse-backup.enc` archive (or raw `.db` snapshot) and its backup passphrase / source master key (hidden input).
   - Inspect the backup (via `wrtpulse backup inspect` for `.wrtpulse-backup.enc`) to detect settings already answered by the backup (e.g., `trusted_proxies`, whether the direct syslog listener is enabled and its port, and whether auth/reverse proxy are already configured).
   - **Automatically skip** interactive prompts for any setting already answered by the restore file, showing a concise summary of what will be restored and applying matching Docker port mappings automatically (e.g., exposing syslog port only if enabled in the restored config).
6. **Master Encryption Key Setup (PRD 0006 M1 integration):**
   - If restoring a raw `.db` snapshot, require the matching master encryption key so the existing database can be decrypted.
   - For a fresh install or `.wrtpulse-backup.enc` migration, prompt the user to paste an existing master key (hidden input + confirmation) or press Enter to generate a new cryptographically random 256-bit base64 key (with `.wrtpulse-backup.enc` secrets automatically re-encrypted under the new host's key during restore).
   - Save to `deploy/secrets/wrtpulse_master_key` (`0600`, inside `deploy/secrets/` `0700`).
7. **Remaining Host Configuration Prompts (`.env` generation — skipped when answered by restore):**
   - HTTP listen port (default `8080`).
   - Timezone (`TZ`, auto-detected from host's `/etc/timezone` or `UTC`).
   - *Skipped if restored:* Optional direct syslog listener port mapping (`514:5514` or `5514:5514`, off by default per PRD 0004).
   - *Skipped if restored:* Optional trusted reverse proxy IP(s) (`WRTPULSE_TRUSTED_PROXIES`).
   - Writes non-secret deployment settings to `deploy/.env` (gitignored).
   - If a restore file was provided, build the image and run `docker compose run --rm` with `wrtpulse backup restore` (mounting the backup file read-only) — or copy the `.db` snapshot into `/data/wrtpulse.db` (`0600`) — and verify restore succeeded before starting the live service.
8. **Start on Machine Boot (`systemd`):**
   - Ask: `"Start wrtpulse automatically when this machine boots? [Y/n]"`
   - If yes:
     - Ensure `docker.service` is enabled (`systemctl enable docker`).
     - Install `/etc/systemd/system/wrtpulse.service` (referencing the chosen install path and `docker compose -f <dir>/deploy/docker-compose.yml up -d` / `down`, `After=docker.service network-online.target`, `Requires=docker.service`), run `systemctl daemon-reload`, and `systemctl enable wrtpulse.service`.
   - Also install convenient host symlinks (optional, e.g., `/usr/local/bin/wrtpulse-update` → `<install_dir>/deploy/update.sh`).
9. **Container Build, Startup & Health Verification:**
   - Build and start the container via `docker compose up -d --build`.
   - Poll `http://127.0.0.1:<port>/api/v1/health` (up to 60s) and print a clean summary (URL, `systemctl` commands, backup key location, and `wrtpulse-update` command).

### 5.3 GitHub Updater (`deploy/update.sh`)
10. **GitHub Fetch & Change Summary:**
    - Check current commit SHA / version and `git fetch origin` from GitHub.
    - Show incoming commits / release notes between current HEAD and `origin/main` (or requested `--ref <tag|branch>`), and exit cleanly if already up to date (unless `--force` is passed).
    - Refuse to proceed if there are unexpected dirty tracked files (unless `--stash` is requested).
11. **Pre-Update Safety Snapshot:**
    - Run `docker compose exec -T wrtpulse /usr/local/bin/wrtpulse backup snapshot --out /data/backups/pre-update-<timestamp>.db` (keeping latest 3 pre-update snapshots) before touching the running container.
12. **Zero-Data-Loss Rebuild, Restart & Health Check:**
    - Pull updates (`git pull --ff-only origin <branch>`).
    - Rebuild with build metadata (`WRTPULSE_VERSION`, `WRTPULSE_COMMIT`, `WRTPULSE_BUILD_TIME`) and recreate container (`docker compose up -d --build`).
    - Wait for `/api/v1/health` to return `200 OK`.
    - **Automatic Rollback on Failure:** If the build or post-update health check fails, log the container tail, roll back git HEAD to the previous SHA, rebuild/restart the previous known-good container, and report the error clearly.
13. **In-App Version, Update Check & One-Click Update Trigger (Settings → Backup & Restore):**
    - `GET /api/v1/system/version` returns current version, commit SHA, and build date.
    - `POST /api/v1/system/check-update` (`RequireAdmin`, opt-in) queries GitHub's public repo API (`https://api.github.com/repos/jyeager/wrtpulse/commits/main`) to report whether a newer commit is available.
    - `POST /api/v1/system/trigger-update` & `GET /api/v1/system/update-status` (`RequireAdmin`) let Admins click **Update Now** directly in the Web UI: `wrtpulse` writes `/data/.update-request.json` (zero Docker socket inside the container), triggering the host's `wrtpulse-updater.path` systemd unit (installed by `deploy/install.sh`) to run `deploy/update.sh --data-dir <mountpoint>`, streaming live progress back to the UI and auto-reloading once the updated container passes `/api/v1/health`.

## 6. Technical & Architecture Notes

### Docker Compose & `.env` Parameterization
- Parameterize `deploy/docker-compose.yml` cleanly with defaults so it works out of the box even without `.env`:
  - `WRTPULSE_PORT` (default `8080`)
  - `TZ` (default `UTC`)
  - `WRTPULSE_TRUSTED_PROXIES` (default empty)
  - Build args `WRTPULSE_VERSION`, `WRTPULSE_COMMIT`, `WRTPULSE_BUILD_TIME` injected into `deploy/Dockerfile` via `-ldflags`.
- Add `deploy/.env` to `.gitignore` so per-host settings are never committed.

### Security & Least Privilege
- The `wrtpulse` container **never** mounts `/var/run/docker.sock`. Updates execute strictly on the host via `deploy/update.sh` / `wrtpulse-update`.
- Backup passphrases and master keys entered in `deploy/install.sh` are read with `read -r -s` (never echoed to terminal or shell history) and passed into the temporary restore container via environment variables or `0600` temp files wiped on exit (`trap cleanup EXIT`).
- Update checks from the Web UI are opt-in / Admin-triggered (respecting offline-first principles—zero unsolicited background calls to GitHub).

## 7. Epic Breakdown (Suggested Delivery Milestones)

1. **Milestone 1 — Build Version Metadata & Headless Backup CLI (`cmd/wrtpulse`, `deploy/Dockerfile`):** Embed version/commit/build-time via `-ldflags`, add `wrtpulse version` and `wrtpulse backup restore|export|snapshot` CLI subcommands, and update `Dockerfile` + `docker-compose.yml` with `.env` parameterization.
2. **Milestone 2 — Complete Linux Installer (`deploy/install.sh`) & `systemd` Boot Service:** Full interactive Linux installer with Docker/Git preflight, `.env` prompts, master encryption key setup, optional `.wrtpulse-backup.enc` / `.db` restore during install, `systemd` auto-start service setup, and healthcheck verification.
3. **Milestone 3 — GitHub Updater (`deploy/update.sh`):** One-command GitHub fetch/pull updater with pre-update `VACUUM INTO` safety snapshot, Docker rebuild & restart, health verification, and automatic rollback on failure.
4. **Milestone 4 — In-App Version & Update Check UI (`Settings → Backup & Restore` / About):** `GET /api/v1/system/version` + Admin-triggered GitHub update check showing current vs. latest commit/release and the copyable host update command, plus updated `README.md` install/update guide.

## 8. Acceptance Criteria

- [x] Running `deploy/install.sh` on a Linux host with Docker checks prerequisites, asks for an optional restore file first (skipping prompts already answered by the backup), prompts for or generates the Docker secret master key (`0600`), restores any provided `.wrtpulse-backup.enc` (with cross-key re-encryption) or `.db` snapshot, optionally installs & enables `wrtpulse.service` for start-on-boot, builds/starts the Docker container, and confirms `/api/v1/health` returns `200 OK`.
- [x] Running `wrtpulse backup restore`, `wrtpulse backup export`, and `wrtpulse backup snapshot` headlessly works cleanly via CLI and via `docker compose run --rm` without starting the HTTP server.
- [x] Running `deploy/update.sh` (or `wrtpulse-update`) fetches updates from GitHub, creates a pre-update SQLite safety snapshot, rebuilds and restarts the container without losing `/data` or `deploy/secrets/wrtpulse_master_key`, verifies `/api/v1/health`, and automatically rolls back to the previous commit if the updated container fails health checks.
- [x] `GET /api/v1/system/version` reports the running version/commit/build time, and Admins can check for newer GitHub updates from the UI without any unsolicited background outbound calls.
- [x] Unit tests cover the headless CLI backup subcommands and version/update check endpoints; shell scripts pass `bash -n` syntax validation cleanly.

## 9. Open Questions

- **GitHub Update Channel:** Should `deploy/update.sh` default to tracking `main` (recommended while iterating rapidly) with an optional `--tag vX.Y.Z` flag for pinned releases? *(Recommended: default to `main`, support `--ref <tag|branch>`.)*
- **Direct Syslog Port Prompt:** Should the installer ask whether to expose port `514/udp+tcp` during install (defaulting to No, matching PRD 0004's off-by-default listener)? *(Recommended: yes, default No.)*
