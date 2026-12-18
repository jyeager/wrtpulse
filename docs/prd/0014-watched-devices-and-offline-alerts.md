# PRD 0014: Watched Devices, Suggestions & Offline Alerting

- **Status:** Implemented
- **Author:** wrtpulse
- **Created:** 2026-12-18
- **Dependencies:** PRD 0002 (Connected Devices), PRD 0004 (Unified Multi-Channel Alerting)

## 1. Overview & Goals

Home and lab networks contain critical always-on hosts (NAS, servers, cameras, smart-home hubs, printers) mixed among transient phones and laptops.

PRD 0014 adds **Watched Devices** across the Devices inventory, Overview dashboard, and Alerting engine:
1. **Direct Watch Controls:** Mark or unmark any device as **Watched** (`devices.watched`, Migration v17) directly from a one-click eye button on each row in `/devices`, or via the **Watch Device** toggle in the Device Detail Drawer. Watched devices are automatically exempt from stale-device auto-archiving and filterable via the **Watched** chip (`/devices?watched=1`).
2. **Smart Watch Suggestions (`GET /api/v1/devices/watch-suggestions`):** Automatically scores non-watched, non-dismissed devices based on infrastructure category (`server`, `network`, `camera`, `printer`), configured Management/Login URL, wired Ethernet attachment, static DHCP lease, configurable keywords (matched against name, hostname, notes, and OUI vendor, including `simplisafe` by default; editable in **Settings → Devices**), and consistent uptime.
   - Displayed alongside **Suggested Merges** in a consistent, collapsible **2-column row** at the top of `/devices` (open/collapsed state persisted in `localStorage`), with each card clearly showing the reason(s) why it is suggested and a **Configure** link to `/settings?tab=devices`.
   - Clicking a watch suggestion opens the **Device Detail Drawer** to inspect details, **Watch**, or **Dismiss** (with an inline `Suggested because: ...` note next to the Watch toggle and quick `×` decline on cards for Admins).
   - **Merge Suggestions** include a **Review Devices** button that populates the Search & Filter bar with a removable `Merge Review` chip to inspect the exact two devices before merging.
3. **Built-In Offline Alerting (`builtin-watched-device-offline`):** Enabled by default (`offline_minutes: 5`, 30m cooldown, auto-recovery) — alerts via configured notification channels whenever any watched device stays offline past the threshold, and resolves automatically when it returns online.
4. **Overview Dashboard Widget (`watched_devices`):** Customizable **Watched Devices** tile showing live `online/total` status, pinning any offline watched device to the top with offline duration, click-through to device inspection, and a compact **Suggested to Watch** section showing visible reason notes and clicking through to `/devices?device=<id>`.

## 2. Data Model & API

- **Migrations v17–v19:** `ALTER TABLE devices ADD COLUMN watched INTEGER NOT NULL DEFAULT 0;` + `idx_devices_watched(watched, status)`, `ALTER TABLE devices ADD COLUMN watch_suggestion_dismissed INTEGER NOT NULL DEFAULT 0;` (persists declined suggestions), and `ALTER TABLE device_settings ADD COLUMN watch_keywords TEXT NOT NULL DEFAULT '';` (configurable suggestion keywords, including `simplisafe` by default, editable under Settings → Devices).
- `GET /api/v1/devices?watched=1` (Read) — Filters to watched devices.
- `PATCH /api/v1/devices/{id}` (Admin) — Accepts `{ watched?: boolean, watch_suggestion_dismissed?: boolean }`.
- `GET /api/v1/devices/watch-suggestions?limit=8` (Read) — Returns ranked `WatchedDeviceSuggestion` list with human-readable reasons.

## 3. Verification Criteria

- [x] Migration v17 adds `devices.watched` cleanly and exempts watched devices from auto-archiving.
- [x] `builtin-watched-device-offline` fires when a watched device is offline for `>= offline_minutes` and resolves when online.
- [x] Devices can be watched/unwatched directly from `/devices`, the Device Detail Drawer, and the Overview **Watched Devices** tile.
- [x] Watch suggestions surface relevant always-on / infrastructure devices with reasons and one-click watch buttons.
