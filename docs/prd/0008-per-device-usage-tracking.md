# PRD 0008: Per-Device Historical Bandwidth Tracking & Router `nlbwmon` Integration (Epic)

- **Status:** Implemented
- **Author:** @jyeager
- **Created:** 2026-12-13
- **Updated:** 2026-12-13

## 1. Problem Statement

Currently, `wrtpulse` only streams live RX/TX traffic for a single device while its Device Detail drawer is open (PRD 0002), and discards those samples once the drawer closes. Furthermore, wired/WAN accounting via `/proc/net/nf_conntrack` can miss short-lived connections that expire between polls.

OpenWRT provides an official, lightweight Netlink bandwidth monitor package (`nlbwmon`) that counts every packet per MAC/IP in kernel memory with negligible router CPU overhead. Users want `wrtpulse` to:
1. Detect whether `nlbwmon` is installed on the gateway router and use it automatically for packet-exact per-device usage tracking (both background historical rollups and live inspection).
2. Fall back seamlessly to the existing `iw station dump` + `/proc/net/nf_conntrack` method whenever `nlbwmon` is not installed, while offering a guided, user-confirmed one-click option to install `nlbwmon` onto the OpenWRT gateway.
3. Surface historical per-device bandwidth graphs (`1h | 6h | 12h | 24h | 7d | 30d`) and live streaming together inside the Device Detail inspection drawer.

## 2. Goals

- **Router-Native `nlbwmon` Support:** Detect `nlbwmon` on the primary OpenWRT gateway, parse `nlbw -c json`, and correlate MAC/IP counters to PRD 0002 logical devices (aggregating multi-MAC devices cleanly).
- **One-Click Confirmed Router Package Installation:** Provide an Admin-only, explicitly confirmed action that installs, enables, and starts `nlbwmon` on the gateway router over SSH (supporting both `opkg` and OpenWRT 24.10+/25.x `apk`), verifying `nlbw -c json` output before switching collection over.
- **Seamless Automatic Fallback:** When `nlbwmon` is absent or unavailable, automatically fall back to `iw station dump` (Wi-Fi) and `/proc/net/nf_conntrack` (wired/WAN) without breaking background rollups or live inspection.
- **Tiered Historical Per-Device Storage:** Persist per-device RX/TX byte deltas and throughput in SQLite (`device_traffic_metrics`) using tiered retention (`raw 24h`, `5m 7d`, `1h 30d`) with wrap/reboot-safe delta math (`device_counter_state`).
- **Unified Historical + Live Device Inspection UI:** Upgrade `DeviceDetailDrawer` so opening any device immediately displays its historical usage graph (`Live | 1h | 6h | 12h | 24h | 7d | 30d`), total downloaded/uploaded bytes for the selected window, active collection method badge (`nlbwmon` vs fallback), zoom controls, and an inline prompt to install `nlbwmon` when not yet installed.

## 3. Non-Goals

- Installing router packages silently without explicit Admin confirmation.
- Deep packet inspection (DPI) or per-application/L7 classification on the router.

## 4. Functional Requirements

1. **Gateway `nlbwmon` Detection & Parser (`internal/devices`):**
   - Check gateway node for `nlbw` binary and running `nlbwmon` daemon.
   - Parse `nlbw -c json` (`columns` + `data` rows: `mac`, `ip`, `conns`, `rx_bytes`, `rx_pkts`, `tx_bytes`, `tx_pkts`), aggregating across all MACs/IPs belonging to each logical PRD 0002 device.
2. **Confirmed One-Click `nlbwmon` Installation:**
   - `GET /api/v1/devices/usage-tracker/status` reports gateway node info, `nlbwmon_installed`, `nlbwmon_running`, `active_source` (`nlbwmon` | `fallback`), and `can_install`.
   - `POST /api/v1/devices/usage-tracker/install` (`RequireAdmin`, `confirm: true`) installs `nlbwmon` (`opkg update && opkg install nlbwmon` or `apk add nlbwmon`), runs `/etc/init.d/nlbwmon enable && /etc/init.d/nlbwmon start`, verifies `nlbw -c json`, logs an `nlbwmon_installed` audit event, and immediately triggers a usage collection tick.
3. **Background Per-Device Usage Poller & Tiered Rollups:**
   - Runs every 30 seconds in the background (reusing persistent pooled SSH connections).
   - Computes wrap/reboot-safe byte deltas against `device_counter_state` and writes `raw` buckets to `device_traffic_metrics`.
   - Compacts `raw` → `5m` → `1h` and prunes expired buckets automatically (`raw 24h`, `5m 7d`, `1h 30d`).
4. **Live Inspection Stream Upgraded to Prefer `nlbwmon`:**
   - `GET /api/v1/devices/{id}/traffic/stream` checks `nlbwmon` first (when active on the gateway) and falls back cleanly to `iw station get` / `nf_conntrack` if unavailable.
5. **Historical Device Usage API & UI:**
   - `GET /api/v1/devices/{id}/traffic/history?range=12h` returns bucketed RX/TX bps & bytes, total RX/TX bytes, peak RX/TX bps, and the active collection source.
   - `DeviceDetailDrawer.tsx` supports switching between **`Live`** (pre-seeded with recent historical samples + live SSE appending) and historical ranges (**`1h | 6h | 12h | 24h | 7d | 30d`**), with full X/Y scales, hover tooltips, Zoom In/Out/Reset, brush zoom, and an inline **"Install `nlbwmon` on Router"** button when running in fallback mode.

## 5. Acceptance Criteria

- [x] `nlbw -c json` parser accurately extracts and aggregates per-MAC and per-IP RX/TX bytes & packets (covered by unit tests with anonymized fixtures).
- [x] Background usage poller records tiered per-device RX/TX history in SQLite (`device_traffic_metrics`), automatically preferring `nlbwmon` when installed on the gateway and falling back cleanly to `iw`/`nf_conntrack` otherwise.
- [x] Admins can view `nlbwmon` status and trigger a confirmed one-click install onto the OpenWRT gateway via SSH (supporting both `opkg` and `apk`).
- [x] Opening a device in **Devices** displays historical usage data across `Live | 1h | 6h | 12h | 24h | 7d | 30d`, appends live samples using the active method (`nlbwmon` when installed), and shows total bytes transferred + zoom controls.
- [x] `device_traffic_metrics` is included in PRD 0006's optional `metrics_history` backup category and compacts/prunes automatically to keep SQLite size bounded.
- [x] Overview dashboard displays side-by-side **Top Devices · Inbound (Download)** and **Top Devices · Outbound (Upload)** cards for the selected time range with proportional usage bars, peak rates, and one-click navigation directly into each device's inspection drawer (`/devices?device=<id>`).
