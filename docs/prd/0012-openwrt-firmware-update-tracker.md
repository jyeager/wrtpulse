# PRD 0012: OpenWRT Firmware Update Tracker & Alerting

- **Status:** Implemented
- **Author:** wrtpulse
- **Created:** 2026-12-18
- **Dependencies:** PRD 0001 (OpenWRT Node Discovery), PRD 0004 (Unified Multi-Channel Alerting)

## 1. Overview & Goals

Keeping multi-node OpenWRT fleets patched against security vulnerabilities requires checking whether each router/AP's running OpenWRT release (`node_facts.release_version`) is behind the latest official stable release.

PRD 0012 adds an automated **OpenWRT Firmware Update Tracker & Alerting** capability:
1. **Official Release Comparison:** Periodically fetches OpenWRT's official Sysupgrade release manifest (`https://sysupgrade.openwrt.org/json/v1/overview.json`) on startup and every 12 hours (plus on-demand manual check), comparing each discovered node's `release_version` against both the latest stable OpenWRT release and the latest point release on its current branch.
2. **Nodes Page & Overview Dashboard Visibility:**
   - Displays per-node firmware badges (**Update → `<latest>`** with direct link to the OpenWRT Firmware Selector pre-filled with version & target, **Firmware Current**, or **Snapshot**) and a **Check Firmware** button on `/nodes`.
   - Surfaces a compact firmware update count chip and per-node **`FW → <latest>`** badges directly inside the **Node Health** tile on the Overview Dashboard (`/`).
3. **Built-In Alert Rule (`builtin-node-firmware-update`):**
   - Automatically fires an alert (`OpenWRT Firmware Update Available`, 24h cooldown, recovery enabled) via configured Discord/Pushover/ntfy/Webhook channels whenever any OpenWRT node has a newer stable firmware release available, and resolves it once the node is upgraded.

## 2. REST API

- `GET /api/v1/firmware/status` (Read) — Returns `latest_stable`, `checked_at`, `last_error`, `updates_count`, and per-node `NodeFirmwareStatus` entries (including `download_url`).
- `POST /api/v1/firmware/check` (Admin) — Immediately refreshes the OpenWRT release manifest, evaluates all nodes, and triggers firmware update alert evaluation.

## 3. Verification Criteria

- [x] `CompareOpenWRTVersion` and `EvaluateNodeFirmware` unit tests verify semantic version ordering (including `-rc` and `SNAPSHOT` handling) and Firmware Selector URL generation.
- [x] Built-in alert rule `builtin-node-firmware-update` (`trigger: "node_firmware_update"`) fires when a node is behind the latest stable release and resolves when upgraded.
- [x] `/nodes` displays per-node firmware chips and a **Check Firmware** button, and the Overview **Node Health** tile highlights available updates.
