# PRD 0010: Wi-Fi Health, RF Advisor & 802.11r Roaming Analytics

- **Status:** Implemented
- **Author:** wrtpulse
- **Created:** 2026-12-17
- **Updated:** 2026-12-17
- **Dependencies:** PRD 0001 (OpenWRT Node & Wireless Discovery), PRD 0002 (Connected Devices), PRD 0003 (Metrics & Time-Series)

## 1. Overview & Goals

Multi-AP OpenWRT networks frequently suffer from hidden RF issues: overlapping channels between APs, overly high 2.4 GHz transmit power causing sticky clients, high airtime utilization, external neighbor interference, and misconfigured 802.11r/k/v fast-roaming parameters (such as mismatched `mobility_domain` values or missing `ft_psk_generate_local`).

PRD 0010 adds a dedicated **Wi-Fi Health, RF Advisor & Roaming Analytics** suite to `wrtpulse` that:
1. Continuously tracks per-radio RF telemetry (**channel utilization %**, **noise floor dBm**, **live channel/width**, **live TX power dBm**, **hardware-supported channels**, **802.11s mesh role**, **client count**, **average client RSSI**, and **weak client count**).
2. Records a **client roaming log** whenever a wireless device moves between APs or BSSIDs on the same SSID, capturing before/after AP, band, channel, and signal strength.
3. Provides on-demand **Neighbor Spectrum Scanning & Own-AP RF Visibility** (`iw dev` + `iwinfo <if> scan`), separating your own OpenWRT APs (by live wireless BSSID) from external neighboring APs to build an **Inter-AP Signal Strength Matrix** and an interactive **RF Channel Spectrum & Neighbor Overlap** chart.
4. Provides a **Joint Whole-Network RF & Roaming Advisor** covering:
   - **Joint 2.4 GHz & 5 GHz Channel Optimization:** Solves all active radios on each band together (exact search with coordinate-descent + pairwise-swap fallback for large fleets) to emit at most one unified, conflict-free channel plan per band. Respects hardware-supported channels (e.g., 5 GHz Low-only vs High-only tri-band radios), keeps 802.11s mesh peers in lockstep, weights own-AP co-channel overlap by measured inter-AP RSSI, incorporates per-room external neighbor interference and airtime utilization, prefers non-DFS blocks when tied, and applies change hysteresis to prevent ping-ponging. Also flags 40 MHz width on 2.4 GHz and provides an inline **Run Neighbor Scan** button when high-utilization radios lack neighbor scan data.
   - **Transmit Power Tuning:** Evaluates multi-AP TX power levels, 2.4 GHz vs. 5 GHz power delta (recommending 2.4 GHz 6–9 dBm lower than 5 GHz), sticky/weak client patterns, and excessive measured inter-AP cell overlap (`≥ -58 dBm`).
   - **802.11r / 802.11k / 802.11v Audit:** Audits every multi-AP SSID for consistent `ieee80211r` enablement, matching `mobility_domain`, `ft_psk_generate_local=1` (for PSK networks), `ft_over_ds=0` (FT-over-Air compatibility), `ieee80211k` / `bss_transition` support, and IoT compatibility cautions—complete with copyable OpenWRT `uci` commands.
   - **Persistent Recommendation Silencing:** Allows admins to silence any recommendation with a required reason (e.g., intentional separate-SSID channel plan) and review or restore silenced items in a bottom section.

## 2. Data Collection & Schema (Migrations v12, v13 & v14)

### 2.1 Extended `wireless_vifs` Metadata (v12)
Extend `wireless_vifs` (populated via `ubus call network.wireless status` / UCI) with:
- `mobility_domain TEXT NOT NULL DEFAULT ''`
- `ft_over_ds INTEGER NOT NULL DEFAULT 0`
- `ft_psk_generate_local INTEGER NOT NULL DEFAULT 0`
- `ieee80211k INTEGER NOT NULL DEFAULT 0`
- `ieee80211v INTEGER NOT NULL DEFAULT 0`

### 2.2 `wifi_radio_metrics` (Time-Series, 7-Day Retention, v12)
Collected periodically (every 60s via a single batched read-only SSH command per AP using `iw dev <if> info`, `iw dev <if> survey dump`, and `iw phy <phy> channels` / `iwinfo <if> freqlist`):
- `node_id`, `radio_name`, `ifname`, `band`, `channel`, `channel_width`
- `tx_power_dbm` (live effective TX power), `noise_dbm` (noise floor)
- `busy_pct`, `rx_busy_pct`, `tx_busy_pct` (airtime utilization computed from survey counters)
- `client_count`, `avg_signal_dbm`, `weak_client_count` (clients with RSSI < -75 dBm)
- `bucket_ts` (RFC 3339 UTC)

### 2.3 `wifi_roaming_events` (30-Day Retention, v12 + v14)
Automatically recorded during device sync whenever an online wireless interface changes `(node_id, bssid)` on the same SSID, and correlated against `hostapd` syslog entries (`auth_alg=ft` / FT handshake markers vs `auth_alg=open`/`sae` 4-way handshake) to classify whether the roam used 802.11r Fast Transition:
- `id`, `device_id`, `mac`, `display_name`, `ssid`
- `from_node_id`, `from_node_name`, `from_bssid`, `from_band`, `from_channel`, `from_signal_dbm`
- `to_node_id`, `to_node_name`, `to_bssid`, `to_band`, `to_channel`, `to_signal_dbm`
- `roam_type` (`"ft_80211r"`, `"standard"`, or `""`, added in v14)
- `roamed_at`

### 2.4 `wifi_silenced_recommendations` (v13)
Persists user-silenced advisor recommendations with their rationale:
- `rec_id TEXT PRIMARY KEY`
- `title TEXT NOT NULL`
- `category TEXT NOT NULL`
- `reason TEXT NOT NULL`
- `silenced_at TEXT NOT NULL`

## 3. REST API

- `GET /api/v1/wifi/health?range=24h` — Returns latest per-radio RF health summaries (including `is_mesh`, `mesh_id`, `supported_channels`), time-series history (`busy_pct`, `noise_dbm`, `avg_signal_dbm`), recent roaming events, `own_ap_signals` (inter-AP RSSI matrix), `neighbors` (external neighboring APs), `last_scan_at`, and structured recommendations grouped by `channel`, `txpower`, and `roaming_80211r` (annotated with `action`, `silenced`, `silenced_reason`, `silenced_at`).
- `POST /api/v1/wifi/poll` (Admin) — Immediately polls RF survey, live radio info, and supported channels across all SSH-connected APs.
- `POST /api/v1/wifi/scan` (Admin) — On-demand two-pass neighbor Wi-Fi scan (`iw dev` live BSSID discovery + `iwinfo <if> scan`) across all AP and mesh radios, populating both `own_ap_signals` and external `neighbors` and feeding the joint RF optimizer.
- `POST /api/v1/wifi/recommendations/silence` (Admin) — Silences a recommendation ID with a required `reason`.
- `DELETE /api/v1/wifi/recommendations/silence/{id}` (Admin) — Restores a previously silenced recommendation.
- `POST /api/v1/wifi/roaming/setup` (Admin) — Configures consistent `ieee80211r='1'`, shared 4-hex `mobility_domain`, `ft_over_ds='0'`, `ft_psk_generate_local='1'` (for PSK networks), `ieee80211k='1'`, and `bss_transition='1'` via SSH across all OpenWRT APs broadcasting the selected SSID and reloads wireless.

## 4. UI / UX (`/wireless`)

Upgrade the **Wireless** page into three clear tabs:
1. **SSIDs & Radios:** Existing SSID clusters and per-node radio/VIF inventory (enhanced with 802.11r/k/v and Mobility Domain badges), shown first by default.
2. **Wi-Fi Health & RF Advisor:**
   - Radio RF health summary table (with `Mesh` chips for 802.11s backhaul radios), time-series channel utilization & noise/signal charts, and **Poll RF Now** / **Scan Neighbors** actions.
   - Categorized **Channel Selection**, **Transmit Power**, and **802.11r / k / v Roaming** recommendation cards with severity badges, inline **Run Neighbor Scan** action buttons when needed, copy-pasteable OpenWRT `uci` snippets, per-card **Silence** dialog (with required reason), and a bottom **Silenced Recommendations** review/restore section.
   - Interactive **RF Channel Spectrum & Neighbor Overlap** SVG chart (`2.4 GHz` & `5 GHz` toggle, Observer AP filter, solid domes for own APs, dashed domes for external neighbors, hover inspector bar).
   - **Own-AP RF Visibility (Inter-AP Signal Strength)** matrix table with cell-overlap badges (`Strong overlap`, `Healthy overlap`, `Well isolated`), followed by the **Detected Neighboring APs** table.
3. **Roaming Log:** Per-SSID **Fast Roaming Status (802.11r / k / v)** table with one-click setup where multi-AP roaming makes sense (preserving IoT compatibility guidance), plus a filterable timeline of client AP-to-AP roaming transitions showing before/after AP, band, channel, `802.11r FT` vs `Standard` **Roam Type** badge, signal delta, and click-through to the Device Detail Drawer.
4. **Overview Dashboard Tile:** Configurable **Wi-Fi Airtime Utilization** widget (`wifi_airtime`) displaying live per-radio busy % bars, band/channel/Mesh chips, noise floor, client count, and click-through to `/wireless`.

## 5. Verification Criteria

- [x] Migrations v12 & v13 cleanly extend `wireless_vifs` and create `wifi_radio_metrics`, `wifi_roaming_events`, and `wifi_silenced_recommendations`.
- [x] `ParseWirelessStatus` parses `mobility_domain`, `ft_over_ds`, `ft_psk_generate_local`, `ieee80211k`, and `bss_transition`/`ieee80211v`.
- [x] `ParseIWSurveyDump`, `ParseIWDevInfo`, `ParseIWInfoFreqList`, and `ParseIWDevAddrs` accurately extract noise floor, airtime utilization %, live channel/width, TX power, supported channels, and live wireless BSSIDs (unit tested).
- [x] Joint 2.4 GHz & 5 GHz RF optimizer unit tests verify conflict-free coordinated swaps, hardware-supported channel enforcement, 802.11s mesh lockstep, neighbor-driven recommendations, and 4-AP 2.4 GHz stability without ping-ponging.
- [x] Roaming events are persisted when a wireless client transitions between APs on the same SSID.
- [x] Recommendations can be silenced with a reason and restored, persisting across restarts.
- [x] `/wireless` renders Health & Advisor, RF Spectrum Chart, Own-AP RF Visibility, Roaming Log, and SSIDs & Radios tabs cleanly in light/dark mode and narrow viewports.
