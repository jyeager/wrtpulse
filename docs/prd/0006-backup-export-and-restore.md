# PRD 0006: Secret Key Isolation, Portable Backup/Export & Seamless Host Migration (Epic)

- **Status:** Draft (Milestone 1 Implemented)
- **Author:** @jyeager
- **Created:** 2026-12-12
- **Updated:** 2026-12-12

## 1. Problem Statement

`wrtpulse` accumulates substantial operator-curated state over time: OpenWRT node credentials, unmanaged/"dumb" topology devices and manual link overrides, custom topology canvas positions, merged/named/watched connected devices, OAuth/OIDC & allowlist rules, OpenWRT reverse proxy & DDNS settings, external syslog server mappings, and tuned alert rules & notification channels.

Moving `wrtpulse` to a new machine (e.g., Raspberry Pi → mini PC, NAS migration, or disaster recovery) or backing up configuration safely currently requires stopping the container and manually copying `/data/wrtpulse.db` and `/data/.master.key`. Furthermore, storing `.master.key` in the same `/data` volume as `wrtpulse.db` couples encrypted secrets with their decryption key in a single backup tarball.

Users need:
1. **Master encryption key separation** via Docker secrets with interactive install setup and admin-only backup retrieval.
2. **One-click portable export & restore** that captures all configuration, topology, curated inventory, and (optionally) historical data, validates the archive before applying, and seamlessly re-encrypts secrets onto a new host—even if the destination host uses a different master key.

## 2. Goals

- **Isolated Master Encryption Key (Docker Secret):** Load the AES-256-GCM master key from a Docker secret (`/run/secrets/wrtpulse_master_key` / `WRTPULSE_SECRET_KEY_FILE`) separate from `/data/wrtpulse.db`, prompt for or generate the key during `./deploy/install.sh`, and allow Admins to check key separation status and retrieve a backup copy (audit-logged) from the Web UI.
- **Portable Configuration & Topology Export:** Generate a single versioned, integrity-verified backup archive (`.wrtpulse-backup`) containing all configuration, credentials, topology, curated device metadata, auth/proxy config, syslog sources/aliases, and alert rules/channels.
- **Flexible Data Scope:**
  - **Configuration & Curated State (default, lightweight ~KB–MB):** Everything needed to seamlessly resume monitoring on a new host without bloating backups with gigabytes of raw metrics or syslog history.
  - **Optional Historical Data:** Opt-in checkboxes to include metrics history (`node_health_metrics`, `interface_traffic_metrics`, `wan_latency_metrics`, `wan_status_snapshots`), alert history (`alert_events`, `alert_deliveries`), or full SQLite hot-backup snapshot (`VACUUM INTO`).
- **Safe, Atomic Restore & Cross-Key Re-Encryption:**
  - Pre-import **Dry-Run Preview** displaying archive metadata, schema version compatibility, and per-category item counts before modifying anything.
  - Automatic **secret re-encryption** when moving between hosts with different master keys (using a backup passphrase or the source host's master key during import).
  - **Atomic SQLite Restore** inside a single transaction with an automatic pre-restore safety snapshot so a failed import never corrupts the running instance.
  - Immediate post-restore service reload (re-hydrating environment, auth policy, metrics/device/syslog pollers, and alert engine without requiring a manual container restart).

## 3. Non-Goals

- Cloud backup sync providers (S3, Google Drive, Backblaze B2) in the initial release—backups are local downloads/uploads via the Web UI or CLI, keeping `wrtpulse` self-contained and offline-first.
- Multi-instance active/active clustering or live database replication.
- Exporting active user login sessions (`auth_sessions`)—sessions should always remain host-bound and re-authenticate cleanly on a new device.

## 4. User Stories

- As a home network admin, I want my master encryption key stored in a Docker secret separate from SQLite, prompted during install, and retrievable for backup by an Admin so that a leaked DB backup alone cannot expose my router passwords.
- As a home network admin moving `wrtpulse` from a Raspberry Pi to a new mini PC, I want to click **Export Backup**, upload that file on the fresh install, preview what will be restored, and immediately have all my routers, custom topology layout, unmanaged switches/MoCA adapters, named devices, syslog sources, and alert rules working on the new host.
- As a security-conscious admin, I want to protect an exported backup with a one-time backup passphrase (or my existing master key) and have the new host automatically re-encrypt all secrets under its own Docker secret key on import.
- As an admin restoring a backup, I want `wrtpulse` to take a local safety snapshot first and roll back cleanly if anything fails or if the archive is tampered with or corrupted.

## 5. Functional Requirements

### 5.1 Master Encryption Key Isolation & Admin Backup (Milestone 1 — Implemented)
1. **Key Resolution Priority:**
   1. `WRTPULSE_SECRET_KEY_FILE` (explicit path; fails closed if missing or empty)
   2. Auto-detected Docker secret at `/run/secrets/wrtpulse_master_key`
   3. `WRTPULSE_SECRET_KEY` environment variable
   4. Fallback `<dataDir>/.master.key` (`0600`) for local non-Docker development
2. **Interactive Installer (`deploy/install.sh`):** Prompts the user to paste an existing master key (hidden input + confirmation) or press Enter to generate a cryptographically random 256-bit base64 key saved to `deploy/secrets/wrtpulse_master_key` (`0600`), mounted via `deploy/docker-compose.yml` `secrets:`.
3. **Admin Key Status & Retrieval UI:**
   - **Settings → Access & Auth → Master Encryption Key & Backup** displays separation status (`Separated · Docker Secret`, `Separated · Env Variable`, or `Stored Alongside DB`), algorithm (`AES-256-GCM`), key path, and 12-char SHA-256 fingerprint.
   - Admin-only **Retrieve Key for Backup** modal with explicit security warning, masked/revealable base64 key, Copy to Clipboard, and Download `wrtpulse_master_key` file (`Cache-Control: no-store`, recorded in `auth_audit_log`).

### 5.2 Backup Archive Format & Scope
4. **Encrypted Portable Archive (`.wrtpulse-backup.enc`):**
   - Self-describing envelope containing:
     - Unencrypted header (`format_version`, `wrtpulse_schema_version`, `created_at`, `key_mode` [`passphrase` | `master_key`], `kdf_params` [Argon2id salt/memory/time/threads when passphrase-protected], `source_key_fingerprint`, `included_categories`, and `sha256` integrity checksum).
     - AES-256-GCM encrypted gzipped JSON bundle (`manifest.json` + categorized table snapshots).
   - **Passphrase Protection (Recommended Default):** When exporting, the admin either enters a backup passphrase (key derived via Argon2id with unique 16-byte salt) or chooses **"Encrypt with active Master Key"** (for automated/same-key restores).
   - **Option: Redacted / Config-Only Export (No Secrets):** Optional checkbox to strip all passwords, SSH keys, OAuth secrets, and webhook tokens for safe sharing or issue debugging.
5. **Included Data Categories:**
   - **Core Infrastructure & Nodes:** `nodes` (with decrypted-in-memory credentials re-sealed into the archive), `node_facts`, `interfaces`, `vlans`, `vlan_ports`, `dhcp_servers` (including expected/notes overrides), `dhcp_pools`, `wireless_radios`, `wireless_vifs`.
   - **Topology & Custom Layout:** `topology_devices` (unmanaged/"dumb" switches, MoCA, modems, wired endpoints), `topology_links` (manual, confirmed, suppressed, and inferred links), `topology_layout` (saved node canvas positions).
   - **Connected Devices & Inventory:** `devices` (custom names, types, icons, notes, watched/archived flags), `device_interfaces`, `device_addresses`, `device_settings`.
   - **Authentication & Reverse Proxy:** `auth_settings` (including Argon2id break-glass hash & OAuth credentials), `auth_allowlist`, `reverse_proxy_config` (domain, ACME/TLS settings, DDNS config).
   - **Syslog & Alerting:** `syslog_settings`, `syslog_sources` (credentials & paths), `syslog_node_files`, `syslog_host_aliases`, `alert_channels` (provider configs), `alert_rules`.
   - **Metrics & Polling Settings:** `metrics_settings`.
   - **Optional Historical Data (unchecked by default):**
     - Metrics history (`node_health_metrics`, `interface_traffic_metrics`, `wan_status_snapshots`, `wan_latency_metrics`)
     - Alert & drift history (`alert_events`, `alert_deliveries`, `environment_changes`)
     - Note: `auth_sessions`, `interface_counter_state`, `syslog_checkpoints`, and `syslog_entries` (raw logs) are excluded from portable JSON backups by default (an optional **Full SQLite Snapshot** download via `VACUUM INTO` is provided for exact byte-for-byte cold/warm clones).

### 5.3 Restore / Import Workflow
6. **Upload & Dry-Run Inspection:**
   - Admin uploads a `.wrtpulse-backup.enc` file in **Settings → Backup & Restore** (or via CLI/API) and provides the backup passphrase (or source master key if encrypted with a different host's master key).
   - Server decrypts and validates the archive **in memory without touching SQLite**, returning a Dry-Run Preview:
     - Archive timestamp, schema version, compatibility check (supports older schema versions via forward migration/defaults; rejects future incompatible schema versions cleanly).
     - Exact item counts per category (e.g., `4 nodes, 6 unmanaged topology devices, 13 topology links, 48 devices, 12 alert rules, 2 notification channels`).
     - Warnings if secrets were redacted in the backup (flagging which nodes/channels will need credentials re-entered).
7. **Restore Modes:**
   - **Full Migration Restore (Default):** Replaces all selected categories atomically inside a single SQLite transaction, re-encrypting every secret with the destination host's active master key.
   - **Selective Category Restore:** Allows checking/unchecking individual categories (e.g., restore only **Topology & Layout** or **Alert Rules & Channels**) with clear dependency warnings (e.g., `syslog_node_files` depends on `nodes`).
8. **Pre-Restore Safety Snapshot & Post-Restore Hot Reload:**
   - Before modifying SQLite, `wrtpulse` automatically creates a timestamped safety copy of `wrtpulse.db` in `/data/backups/pre-restore-<timestamp>.db` (retaining the last 3 safety snapshots).
   - On commit, `wrtpulse` reloads in-memory caches and restarts background pollers (discovery hydration, auth policy, metrics/device/syslog services, and alert engine) cleanly and records a `backup_restored` event in `auth_audit_log`.
   - If the destination instance had **Local Setup Mode** (unauthenticated) and the restored backup enables OAuth/Break-Glass auth, the UI immediately notifies the user and prompts them to sign in with their restored credentials.

### 5.4 CLI Support (Headless / Disaster Recovery)
9. Support headless export/restore subcommands on the `wrtpulse` binary (or `docker exec wrtpulse wrtpulse backup export ...` / `backup restore ...`) so admins can automate backups via cron or restore before starting the HTTP server.

## 6. Technical & Architecture Notes

### Storage & Atomic Safety
- **Hot SQLite Snapshot:** Use SQLite's `VACUUM INTO` for pre-restore safety snapshots and optional full-DB clones—safe while WAL mode is active with zero container downtime.
- **Transactional JSON Import:** Disable/defer foreign-key checks cleanly inside a single `BEGIN IMMEDIATE` transaction (or insert in topological FK order: `nodes` → `vlans`/`interfaces`/`dhcp`/`wireless` → `topology_devices` → `topology_links`/`topology_layout` → `devices` → `device_interfaces`/`device_addresses` → `syslog_sources` → `syslog_node_files` → `alert_channels`/`alert_rules` → settings), verifying `PRAGMA foreign_key_check` before `COMMIT`.
- **Forward Compatibility:** Embed `schema_version` in the archive header and apply deterministic defaults for any newer columns added in future `wrtpulse` releases.

### API Surface Area (Strictly `RequireAdmin`)
- `GET /api/v1/settings/encryption` — Key source, separation status, algorithm, and SHA-256 fingerprint *(Implemented)*
- `POST /api/v1/settings/encryption/backup` — Audit-logged master key backup retrieval (`Cache-Control: no-store`) *(Implemented)*
- `POST /api/v1/backup/export` — Streams a `.wrtpulse-backup.enc` download with selected categories and passphrase/master-key protection
- `POST /api/v1/backup/snapshot` — Streams a full SQLite `VACUUM INTO` snapshot (`wrtpulse-snapshot-<date>.db`)
- `POST /api/v1/backup/inspect` — Multipart upload + decryption passphrase/key → returns Dry-Run Preview counts & compatibility warnings without modifying DB
- `POST /api/v1/backup/restore` — Multipart upload + decryption passphrase/key + selected categories + explicit `confirm: true` → atomic transactional restore, secret re-encryption, and service hot-reload

### UI Surface Area
- **Settings → Access & Auth:** **Master Encryption Key & Backup** card *(Implemented)*.
- **Settings → Backup & Restore (new Admin tab):**
  - **Export Card:** Category checkboxes (Config & Topology pre-selected; optional Metrics/Alert History; optional Redact Secrets), Passphrase input (or "Use Active Master Key"), and **Download Backup** + **Download Full SQLite Snapshot** buttons.
  - **Restore Card:** Drag-and-drop `.wrtpulse-backup.enc` upload, decryption passphrase/key field, **Inspect Backup (Dry Run)** button → displays structured preview table + category toggles + **Restore Backup** confirmation dialog with live status feedback.

### Security & Privacy Notes
- All backup/restore endpoints are strictly gated behind `RequireAdmin` and emit `backup_exported`, `backup_snapshot_downloaded`, `backup_inspected`, and `backup_restored` events to `auth_audit_log` (never logging passphrases or keys).
- Passphrase-encrypted exports derive a 256-bit key using **Argon2id** (`m=64 MiB`, `t=3`, `p=2`, unique 16-byte salt) and seal the payload with **AES-256-GCM** (authenticated encryption detects any tampering or wrong passphrase immediately).
- Upload size limits (e.g., `64 MiB` for config backups) and gzip decompression bomb limits (`io.LimitReader`) prevent memory exhaustion on malformed uploads.
- All unit and round-trip integration tests must use anonymized fixtures (RFC 5737 IPs, synthetic MACs, dummy credentials).

## 7. Epic Breakdown (Suggested Delivery Milestones)

1. **Milestone 1 — Master Encryption Key Isolation & Admin Backup *(Implemented)*:** Docker secret key loading (`WRTPULSE_SECRET_KEY_FILE` / `/run/secrets/wrtpulse_master_key`), interactive `deploy/install.sh`, `deploy/docker-compose.yml` secrets mount, and Admin **Master Encryption Key & Backup** API + UI card.
2. **Milestone 2 — Portable Backup Archive Engine (`internal/backup`):** Archive envelope format (Argon2id + AES-256-GCM + gzipped JSON), full category exporter, secret decryption/re-encryption pipeline, dry-run inspector, atomic transactional importer with `VACUUM INTO` safety snapshot, and comprehensive round-trip unit tests (including cross-key host migration).
3. **Milestone 3 — Backup & Restore API + Service Hot-Reload:** Admin HTTP handlers (`/api/v1/backup/export`, `/snapshot`, `/inspect`, `/restore`), audit logging, upload/decompression safety guards, and post-restore hot reload of discovery/auth/metrics/devices/syslog/alert services.
4. **Milestone 4 — Settings → Backup & Restore UI & Headless CLI:** Interactive Export & Dry-Run Restore UI tab in Settings, plus optional `wrtpulse backup export/restore` CLI subcommands and migration documentation.

## 8. Acceptance Criteria

- [x] Master encryption key loads from a Docker secret (`/run/secrets/wrtpulse_master_key` / `WRTPULSE_SECRET_KEY_FILE`) separate from `/data/wrtpulse.db`, `deploy/install.sh` prompts for or generates the key, and Admins can inspect separation status and retrieve a backup copy in Settings (audit-logged).
- [ ] An Admin can export a passphrase-protected (or master-key-protected) `.wrtpulse-backup.enc` archive containing all nodes, credentials, VLAN/DHCP/Wi-Fi metadata, unmanaged topology devices, manual/confirmed links, saved topology layout, curated devices, auth/allowlist, reverse proxy/DDNS, syslog sources/aliases, alert channels/rules, and settings.
- [ ] Uploading a backup on a **fresh `wrtpulse` instance with a brand-new master encryption key** shows an accurate Dry-Run Preview, decrypts the archive using the backup passphrase (or source key), re-encrypts all secrets with the new host's master key, and restores the full environment atomically.
- [ ] Restoring automatically creates a pre-restore SQLite safety snapshot (`VACUUM INTO`), rolls back cleanly with zero corruption on invalid/tampered archives or wrong passphrases, and hot-reloads active services without requiring a container restart.
- [ ] Optional redacted export strips all credentials/secrets cleanly while preserving topology, layout, device names, and alert rule definitions.
- [ ] Unit and integration tests verify full export → cross-key import round-trips across all categories, tamper detection, wrong-passphrase rejection, selective category restore, and schema compatibility using anonymized fixtures.

## 9. Open Questions

- **Scheduled Local Backups:** Should we include an optional scheduled local backup job (e.g., daily encrypted backup to `/data/backups/` with configurable retention count) in Milestone 4 or defer it to a follow-up?
- **OUI / GeoIP Databases:** Should offline `.mmdb` and OUI cache files stay excluded from backups (re-downloadable in one click) to keep backups small and fast? *(Recommended: yes, exclude and keep backups lightweight.)*
