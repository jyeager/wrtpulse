# PRD 0003: Overall System Metrics, Per-Node Telemetry & External Connections Map (Epic)

- **Status:** Implemented
- **Author:** @jyeager
- **Created:** 2026-12-01
- **Updated:** 2026-12-11
- **Depends On:**
  - [PRD 0001: Environment Discovery, Inventory & Network Topology](0001-environment-discovery-and-topology.md)
  - [PRD 0002: Connected Devices Inventory & Network Path to WAN](0002-connected-devices-and-network-path.md)

## 1. Problem Statement

With OpenWRT infrastructure mapped (PRD 0001) and client devices tracked (PRD 0002), users need an at-a-glance operational dashboard showing **how the entire network and each individual OpenWRT node are performing right now and over time**—from WAN connectivity, throughput, and external latency down to per-VLAN, per-SSID, wired, and per-interface traffic, node load, direct client counts, and a live drill-in showing **which external IPs/hosts the network is communicating with** in both list and world-map views.

Collecting this cleanly across a multi-node OpenWRT network requires avoiding traffic double-counting across inter-node trunks, keeping OpenWRT router CPU usage gentle, keeping SQLite storage bounded over weeks of history, and preserving privacy by performing GeoIP lookups offline without leaking browsing destinations to third-party APIs.

## 2. Goals

- Deliver an **Overall System Metrics** dashboard displaying:
  - **WAN connection IP(s) and status** (link up/down, IPv4/IPv6, uptime, multi-WAN aware).
  - **WAN inbound and outbound traffic** (live throughput rates and historical totals/charts).
  - **WAN external latency & packet loss** using configurable multi-target anycast probes (default: **`1.1.1.1`** Cloudflare + **`8.8.8.8`** Google), tracking RTT, jitter, and packet loss.
  - **Total inbound/outbound traffic per VLAN**, **per Wi-Fi network (SSID)**, and **for the wired network** (with trunk-aware aggregation to prevent double-counting across OpenWRT nodes).
  - **Total connected client count** (wired vs. wireless breakdown and trend, reusing PRD 0002).
- Deliver an on-demand **External Connections Drill-In (List + World Map)** showing external public IPs/hosts the network is talking to, enriched via offline local GeoIP/ASN + reverse DNS and linked to internal PRD 0002 devices, where **connections smoothly gray out and fade as they die off** in both the list and the map.
- Deliver **Per-OpenWRT Node Metrics** views displaying for each registered router/AP:
  - Inbound/outbound traffic **per interface**, **per VLAN**, and **per Wi-Fi network (SSID/VIF)**.
  - **Node load & system health** (CPU load 1m/5m/15m, CPU %, RAM usage, uptime, and temperature where exposed).
  - **Directly connected client count** on that node, broken down into **Wi-Fi** vs. **Wired**.
- Maintain low router overhead and bounded disk growth using a **30-second background poll (configurable)** with **tiered SQLite retention** (`raw 24h` → `5m rollups 7d` → `1h rollups 30d`), faster live refresh while viewing dashboards, and strictly **on-demand** sampling for the External Connections drill-in.

## 3. Non-Goals

- Alerting rules and outbound notifications (e.g., "alert if WAN latency > 100ms or WAN is down")—this epic records the underlying metrics and WAN/node health states so the future Alerting Epic can evaluate rules directly against them.
- Deep Packet Inspection (DPI), TLS SNI inspection, or full packet capture (`tcpdump`).
- Always-on historical logging of every external IP ever visited (External Connections is strictly **on-demand live + fade-out** while the drill-in is open; long-term firewall/DNS log analytics belong in the Syslog epic).
- Sending user destination IPs to external cloud GeoIP APIs.

## 4. User Stories

- As a home network admin, I want a main Overview dashboard showing my WAN IP and status, live WAN inbound/outbound bandwidth, external ping latency/packet loss to `1.1.1.1` and `8.8.8.8`, total clients, and traffic split across VLANs, Wi-Fi SSIDs, and wired Ethernet.
- As a multi-AP OpenWRT user, I want to click into any individual OpenWRT node and inspect its CPU load, memory, per-interface traffic, per-VLAN traffic, per-SSID traffic, and how many Wi-Fi and wired clients are directly attached to that specific node.
- As a network troubleshooter, I want to open the External Connections drill-in to see what public IPs and hosts my network is currently talking to—both in a filterable list and plotted on a world map—and watch dying/closed connections fade to gray instead of blinking away before I can read them.
- As a homelab self-hoster, I want weeks of network traffic and latency trends stored cleanly in my mounted `/data` volume without SQLite growing unboundedly or overloading my routers.

## 5. Functional Requirements

### 5.1 Overall / Network-Wide System Metrics
1. **WAN Connection IP & Status:**
   - Displays each gateway WAN interface's operational status (`up`, `down`, `degraded`), active public IPv4 and IPv6 addresses, protocol (`dhcp`, `pppoe`, `static`, etc.), upstream gateway IP, and connection uptime (sourced from the gateway OpenWRT node identified in PRD 0001; supports multiple WAN interfaces if configured).
2. **WAN Inbound & Outbound Traffic:**
   - Displays current inbound (RX / download) and outbound (TX / upload) throughput (`bps` / `Kbps` / `Mbps`), peak rate, and cumulative transfer volume over the selected time range (`1h`, `6h`, `24h`, `7d`, `30d`).
   - Correctly handles 32-bit/64-bit interface byte counter wraps and router reboots without generating negative rates or artificial spikes.
3. **WAN External Latency & Packet Loss Validation:**
   - Continuously probes configurable external targets (default: **`1.1.1.1`** Cloudflare DNS and **`8.8.8.8`** Google DNS—two independent global anycast networks so a single provider blip is not mistaken for a WAN outage).
   - Users can add, edit, enable/disable, or remove probe targets (any IPv4/IPv6 or hostname, e.g., `9.9.9.9` or ISP gateway) in Settings.
   - Records and graphs per-target **RTT (current, avg, min, max)**, **jitter**, and **packet loss %**, and computes an overall WAN reachability status (`healthy` when targets respond normally, `degraded` on high loss/latency or single-target failure, `down` when all targets fail).
   - Runs lightweight probes directly from the Linux Docker host by default (zero OpenWRT router load, measuring real LAN→Gateway→WAN path), with ICMP ping primary and clean TCP-connect fallback if raw ICMP permissions are unavailable.
4. **Network-Wide Traffic Breakdown (Trunk-Aware, No Double-Counting):**
   - **Per VLAN:** Inbound/outbound throughput and historical totals for every discovered VLAN (from PRD 0001), collected from the gateway/routed L3 VLAN interfaces (e.g., `br-lan.10`, `eth0.20`) so traffic traversing multiple OpenWRT bridges is counted accurately once.
   - **Per Wi-Fi Network (SSID):** Inbound/outbound throughput and historical totals aggregated across all OpenWRT AP VIFs broadcasting each SSID (mapped via PRD 0001's `wireless_vifs`), with expandable breakdown by AP node and band.
   - **Wired Network Total:** Inbound/outbound throughput and historical totals across wired client access ports across registered OpenWRT nodes—explicitly excluding known inter-node trunk/uplink ports (from PRD 0001's topology) and excluding wireless interfaces so AP backhaul traffic is not double-counted as wired traffic. Displays a clear note if an unmanaged switch prevents exact port-level separation on a given node.
5. **Network-Wide Client Count:**
   - Displays total currently `online` devices across the network plus **Wired vs. Wireless** counts (sourced from PRD 0002) and graphs historical client count over the selected time window (`24h`, `7d`, `30d`).

### 5.2 External Connections Drill-In (List & World Map with Gray Fade-Out)
6. **On-Demand Live External Connection Tracking:**
   - Activated **only** when a user opens the **External Connections** drill-in view (polled from the gateway OpenWRT node's conntrack table every **2–5 seconds** while open, streamed via WebSocket/SSE, multiplexed across tabs, and stopped immediately when closed).
   - Filters out private/local traffic (RFC 1918, loopback, link-local, multicast, ULA, local subnets) to isolate external public destination IPs/hosts.
   - Enriches each external endpoint locally (zero third-party API calls):
     - **Reverse DNS (PTR)** with bounded local cache and non-blocking timeout (plus future hook for local `dnsmasq` DNS query correlation from the Syslog epic).
     - **Offline GeoIP & ASN lookup** using standard `.mmdb` databases stored in `/data/geoip/` (compatible with free DB-IP City/ASN Lite and MaxMind GeoLite2) to resolve Country, City, Latitude/Longitude, and ASN/Organization with zero per-IP external API calls.
     - **Missing `.mmdb` Guided Setup (Opt-In Download or Upload):** If no `.mmdb` file is found in `/data/geoip/`, the List view remains fully usable while the UI prompts the user with two choices:
       1. **Download Free Database (Explicit Opt-In):** After user confirmation (never fetched silently), downloads the free, account-less DB-IP City Lite (and optional ASN Lite) `.mmdb` into `/data/geoip/`, validates the file, and hot-reloads the GeoIP reader without restarting the container.
       2. **Upload `.mmdb` File:** Allows uploading an existing `.mmdb` file (e.g., MaxMind GeoLite2 or DB-IP) directly in the Web UI (or dropping it into the mounted `/data/geoip/` volume), validated and hot-reloaded immediately.
     - **Internal Client Correlation:** Maps source LAN IP(s) to PRD 0002 logical device names/IDs so the user sees *which* local devices are talking to each external host.
     - **Flow Traffic (when `nf_conntrack_acct=1`):** Shows live RX/TX bytes and rate per external host/connection; degrades gracefully to connection count + state when byte accounting is disabled (reusing PRD 0001's one-click SSH enablement banner).
7. **Dying-Off Gray Fade Lifecycle (Synced Between List & Map):**
   - Each external host/flow entry tracks a lifecycle state:
     - **`active`:** Present in the latest gateway conntrack poll (rendered in full color/emphasis).
     - **`fading` (dying off):** No longer present in conntrack (or TCP state `TIME_WAIT`/`CLOSE`), held in the view for a configurable decay window (default **`120 seconds`**, configurable `30s–10m`). As it ages toward expiry, its visual presentation transitions smoothly to **gray** (desaturated/dimmed with a *"closed Xs ago"* badge) before dropping off the view.
   - If a `fading` external host receives a new connection before expiry, it immediately returns to `active` full color.
8. **Synchronized List View & Interactive World Map:**
   - **List View:** Sortable, filterable table showing Status (`Active` vs. graying `Fading`), External Host/IP, Country/City & ASN, Protocol/Port(s), Internal Source Device(s) (clickable to PRD 0002 detail), Active Flows count, Live Traffic (if accounting enabled), and Last Activity / Closed-Ago timer.
   - **World Map View:** Lightweight, minimal-detail **offline vector world map** (bundled Natural Earth TopoJSON/SVG—zero external map tile servers or API keys) with zoom/pan, plotting a home origin marker (configurable approximate city/coords—never auto-transmitted) with arcs/nodes to each external destination's offline GeoIP coordinates. Active connections glow in accent color (sized by flow count or traffic); dying connections **fade smoothly to gray** over the 2-minute default decay window in lockstep with the list.
   - Selecting a row in the List highlights/focuses its marker on the Map, and clicking a Map marker filters/highlights the corresponding List entries.
   - If no offline GeoIP `.mmdb` file is present in `/data/geoip/` yet, the **List View** still functions fully and the **Map View** presents the guided setup card to either **download the free DB-IP Lite `.mmdb`** (with confirmation) or **upload a local `.mmdb` file**.

### 5.3 Per-OpenWRT Node Metrics
9. **Node Detail Metrics View (for Every Registered OpenWRT Node):**
   - **Per-Interface Traffic:** Inbound/outbound throughput and period totals for every physical and logical interface on the node (`wan`, `lan1..lan4`, `eth0`, `br-lan`, `wlan*`, etc.), showing link status, speed/duplex (where reported), and error/drop counters.
   - **Per-VLAN Traffic (Node Scope):** Inbound/outbound throughput and totals for each VLAN configured on that node (`br-lan.<vid>`, `eth0.<vid>`, or DSA VLAN counters).
   - **Per-Wi-Fi Network Traffic (Node Scope):** Inbound/outbound throughput and totals for each wireless SSID/VIF hosted on that node, grouped by SSID and radio band (`2.4 GHz` / `5 GHz` / `6 GHz`).
   - **Node Load & Health:**
     - System load averages (`1m`, `5m`, `15m`) and CPU utilization `%` (user/system/iowait/idle deltas)
     - Memory utilization (used / buffers / cached / free / total MB and `%`)
     - Node uptime and hardware temperature sensor(s) (when exposed under `/sys/class/thermal/` or `hwmon`).
   - **Directly Connected Clients (Wi-Fi & Wired):**
     - Displays the count of `online` clients directly attached to **this node**, broken down into **Wi-Fi** and **Wired** (sourced from PRD 0002's trunk-excluded edge attachment data, plus historical per-node client count chart), with a one-click link to open the Devices view pre-filtered to that node.

### 5.4 Polling Cadence, Live Refresh & Tiered Storage Retention
10. **Background Metrics Polling & Dashboard Live Boost:**
    - Background collector polls all reachable OpenWRT nodes and runs external WAN latency probes every **30 seconds** (configurable, e.g., `15s–120s`) with bounded concurrency and per-node timeouts.
    - While a user actively views the Overview or a Node Metrics page, the UI subscribes to a WebSocket/SSE stream that delivers fresh updates smoothly (with optional configurable live boost, e.g., `10s` while viewing, reverting to the `30s` background interval when closed).
11. **Tiered SQLite Retention & Automatic Downsampling:**
    - Stores metrics in `/data/wrtpulse.db` with automated rollups and pruning:
      - **Raw tier (30s granularity):** Retained for **24 hours**
      - **Medium tier (5-minute rollups: avg, min, max, total bytes):** Retained for **7 days**
      - **Long tier (1-hour rollups: avg, min, max, total bytes):** Retained for **30 days**
    - Startup immediately serves persisted historical charts from SQLite even before the first post-restart poll completes.

## 6. Technical & Architecture Notes

### Reuse of PRD 0001 & PRD 0002 Metadata
- Reads PRD 0001's hydrated `EnvironmentSnapshot` to know every node's SSH/`ubus` transport, gateway WAN interface(s), VLAN interfaces, SSID-to-VIF mappings, and inter-node trunk ports (critical for accurate wired-network traffic aggregation).
- Reads PRD 0002's device/interface attachments to obtain network-wide client counts, per-node direct Wi-Fi/wired client counts, and LAN-IP-to-Device enrichment for the External Connections drill-in.

### OpenWRT Metrics Collection Commands (Read-Only)
- **Single batched read per node per 30s poll** (minimizing SSH/HTTP round-trips):
  - **SSH:** Combined read of `/proc/net/dev` (all interface RX/TX bytes, packets, errors, drops), `/proc/loadavg`, `/proc/stat`, `/proc/meminfo`, `/proc/uptime`, `/sys/class/thermal/thermal_zone*/temp` (if present), plus `ubus call network.interface dump` (on gateway for WAN IP/status/uptime, cached/refreshed cleanly).
  - **`ubus` HTTP/HTTPS:** `system info`, `network.device status` (interface stats), and `network.interface dump`.
- **WAN Latency Prober (Linux Docker Host):**
  - Lightweight Go prober sending periodic ICMP echo probes (using unprivileged UDP-ICMP sockets when supported on Linux or `CAP_NET_RAW`, falling back cleanly to TCP connect timing on port `53`/`443` if ICMP is blocked by container security policy) to configured targets (`1.1.1.1`, `8.8.8.8`, etc.).
- **On-Demand External Connections Sampler (Gateway Node):**
  - Reads `/proc/net/nf_conntrack` (SSH) on the gateway node every `2–5s` *only* while an External Connections client is subscribed, aggregates by external destination IP + protocol/port + internal source IP, tracks `active` vs. `fading` state in memory with configurable decay TTL (`120s` default), enriches via forward DNS domain names captured in `dns_queries` (PRD 0011) with cached local PTR fallback + offline `.mmdb` reader (`oschwald/maxminddb-golang`), and streams diffs/snapshots over WebSocket/SSE.
  - Note: Does **not** persist high-churn conntrack snapshots to SQLite to avoid unnecessary disk wear.

### Storage Schema Additions (SQLite in `/data/wrtpulse.db`)
- **Counter baseline state (for accurate delta/wrap handling across restarts):**
  - `interface_counter_state` (`node_id`, `ifname`, `rx_bytes`, `tx_bytes`, `rx_packets`, `tx_packets`, `rx_errors`, `tx_errors`, `sampled_at`)
- **Tiered time-series tables** (each tagged with `tier` = `raw` | `5m` | `1h` and indexed on `(tier, entity_key, bucket_ts)`):
  - `node_health_metrics` (`node_id`, `tier`, `bucket_ts`, `load_1m`, `load_5m`, `load_15m`, `cpu_pct`, `mem_used_bytes`, `mem_total_bytes`, `temp_c`, `clients_wifi`, `clients_wired`)
  - `interface_traffic_metrics` (`node_id`, `ifname`, `kind` [`wan`|`vlan`|`wifi`|`wired`|`trunk`|`other`], `vlan_id`, `ssid`, `tier`, `bucket_ts`, `rx_bps_avg`, `tx_bps_avg`, `rx_bps_max`, `tx_bps_max`, `rx_bytes_sum`, `tx_bytes_sum`)
  - `wan_status_snapshots` (`node_id`, `wan_ifname`, `status`, `ipv4`, `ipv6`, `gateway_ip`, `uptime_sec`, `updated_at`)
  - `wan_latency_metrics` (`target`, `tier`, `bucket_ts`, `rtt_avg_ms`, `rtt_min_ms`, `rtt_max_ms`, `jitter_ms`, `packet_loss_pct`, `samples`)
- Periodic background compactor runs every 5 minutes / hourly to compute `5m` and `1h` rollups and prune expired rows cleanly (`raw > 24h`, `5m > 7d`, `1h > 30d`).

### API Surface
- `GET /api/v1/metrics/overview?range=24h` — WAN IP/status, WAN traffic series, WAN latency series per target, per-VLAN traffic, per-SSID traffic, wired traffic total, and network-wide client counts
- `GET /api/v1/metrics/nodes/{id}?range=24h` — Per-node load/CPU/memory/temp series, per-interface traffic, per-VLAN traffic, per-SSID traffic, and direct Wi-Fi/wired client counts
- `GET /api/v1/metrics/stream` — WebSocket/SSE live metric ticks for active Overview / Node dashboard viewers
- `GET /api/v1/connections/external/stream` — On-demand WebSocket/SSE stream of active + fading external IPs/hosts (with GeoIP, ASN, PTR, source PRD 0002 devices, and fade state)
- `GET /api/v1/geoip/status` — Reports loaded `.mmdb` database status (city/ASN presence, build date, file size)
- `POST /api/v1/geoip/download-free` — Explicit user-confirmed download of the free DB-IP Lite `.mmdb` archive into `/data/geoip/` with validation and hot-reload
- `POST /api/v1/geoip/upload` — Multipart upload of a user-provided `.mmdb` file into `/data/geoip/` with header validation, size limit, and hot-reload
- `GET/PUT /api/v1/settings/metrics` — Configure polling interval, WAN latency targets (`1.1.1.1`, `8.8.8.8`, custom), retention windows, external-connection fade TTL (`120s` default), and optional home map origin coordinates

### Security & Privacy Notes
- Zero outbound per-IP GeoIP API calls: GeoIP/ASN lookups run strictly against local offline `.mmdb` files mounted or saved in `/data/geoip/`. The optional free DB-IP Lite download only runs when explicitly triggered by the user, validates the `.mmdb` format, and enforces a safe maximum file size on both downloads and UI uploads.
- Home map coordinates are user-entered approximate location (optional) and never queried from external geolocation services.
- All unit test fixtures for `/proc/net/dev`, `/proc/stat`, `/proc/net/nf_conntrack`, and GeoIP mapping must use anonymized/documentation IPs (RFC 5737 `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`).

## 7. Epic Breakdown (Suggested Delivery Milestones)

1. **Milestone 1 — Tiered Metrics Schema, Rollup Compactor & Counter Delta Engine:** SQLite time-series migrations, wrap/reboot-safe byte delta calculator, `raw` → `5m` → `1h` rollup & pruning jobs, and metrics settings API.
2. **Milestone 2 — Node & Network Metrics Collector + WAN Latency Prober:** Batched SSH/`ubus` node collector (`/proc/net/dev`, CPU/load/RAM/temp, WAN status), trunk-aware VLAN/SSID/wired rollups, PRD 0002 client count integration, and multi-target WAN latency prober (`1.1.1.1`, `8.8.8.8`).
3. **Milestone 3 — On-Demand External Connections Collector, Offline GeoIP & Fade Engine:** Targeted gateway conntrack sampler, public-IP filter, async cached PTR lookup, offline `.mmdb` GeoIP/ASN reader, PRD 0002 device attribution, and `active` → `fading` (gray decay) WebSocket/SSE stream.
4. **Milestone 4 — Overview & Per-Node Metrics Dashboard UI:** Overview page (WAN card, unified synced WAN traffic & latency charts with `12h` default and `24h`/`12h`/`6h`/`1h` zoom presets, VLAN/Wi-Fi/Wired traffic breakdowns, client counts) and Per-Node detail page (node load/CPU/RAM, per-interface, per-VLAN, per-SSID, direct Wi-Fi/wired clients) with range selector (`1h`/`6h`/`12h`/`24h`/`7d`/`30d`).
5. **Milestone 5 — External Connections Drill-In UI (Synced List + Interactive World Map):** Filterable external hosts list + interactive world map with smooth gray fade-out animations for dying connections, cross-highlighting between list and map, GeoIP DB status helper, and configurable **Live Connection Map** (`connection_map`) & **Top External Connections** (`top_connections`) Overview dashboard tiles.

## 8. Acceptance Criteria

- [x] Overall dashboard displays current WAN IP(s) & up/down status, WAN inbound/outbound traffic charts, external WAN latency/jitter/packet loss against `1.1.1.1` and `8.8.8.8` (user-configurable), total client counts (wired/wireless), and inbound/outbound traffic totals per VLAN, per Wi-Fi SSID, and for the wired network without trunk double-counting.
- [x] Per-OpenWRT node view displays inbound/outbound traffic for every interface, per VLAN, and per Wi-Fi SSID on that node, plus CPU load (`1m`/`5m`/`15m`), CPU/memory usage, and directly connected Wi-Fi and wired client counts.
- [x] Background polling defaults to 10s (configurable 5–300s) and tiered SQLite retention (`raw 24h`, `5m 7d`, `1h 30d`) compacts and prunes automatically while hydrating historical charts immediately on container startup.
- [x] Counter wraps and router reboots do not produce negative throughput values or false multi-Gbps spikes.
- [x] Opening the External Connections drill-in starts on-demand gateway sampling and displays external public IPs/hosts with source internal devices, offline GeoIP/ASN location, and reverse DNS in both a synchronized **List** and **World Map**, stopping router polling immediately when closed.
- [x] Closing/dying external connections transition smoothly to **gray** across both the List and World Map for the configured fade window before disappearing, and return to full color if traffic resumes.
- [x] If no local GeoIP `.mmdb` file is installed yet, the External Connections List view still works completely and the Map prompts the user to either download the free DB-IP Lite `.mmdb` (opt-in) or upload their own `.mmdb` file via the Web UI, hot-reloading immediately without a container restart.
- [x] The World Map renders using a bundled minimal-detail offline vector map (no external tile servers or API keys required).
- [x] Unit tests cover `/proc/net/dev` & `/proc/stat` parsing, wrap/reboot-safe delta math, trunk-excluded wired/VLAN/SSID aggregation, tiered SQLite rollups/pruning, conntrack public-IP filtering, and `active` → `fading` → `expired` state transitions using anonymized fixtures.

## 9. Open Questions

*All initial open questions resolved:*
- **GeoIP format & onboarding:** Standard `.mmdb` in `/data/geoip/`, with guided UI prompt when missing to either download the free DB-IP Lite `.mmdb` (opt-in) or upload a `.mmdb` file directly.
- **Fade-out timeout window:** Default `120 seconds` (2 minutes), configurable in Settings.
- **World Map rendering:** Bundled lightweight, minimal-detail offline vector map (Natural Earth 110m SVG, 176 countries, zero external tile servers).

## 10. Implementation Notes & Refinements

- **Pure-Go Offline `.mmdb` Reader:** Implemented MaxMind DB v2 parsing natively in Go (`internal/geoip/mmdb.go`) with zero new external dependencies.
- **Interactive Natural Earth World Map:** Bundled Natural Earth 110m country paths (`worldMapPaths.ts`), location-clustered markers with count badges, click-to-inspect detail panel directly below the map, zoom up to `5x`, and 1:1 `getScreenCTM()` grab-and-drag panning when zoomed in.
- **Full-Width Interactive Charts (`TimeSeriesChart.tsx`):** Responsive `ResizeObserver`-backed SVG charts with time (X) and volume/metric (Y) axes, horizontal gridlines, pixel-accurate `getScreenCTM()` hover/scrub crosshair + floating tooltips, click-and-drag brush zoom, and clean polyline gap splitting across offline intervals.
- **Unified Synced WAN Panel & Customizable Overview Layout:** Combined **WAN Throughput** and **External Latency & Packet Loss** into a single full-width panel defaulting to a true anchored **`12h`** time window, with **`24h` | `12h` | `6h` | `1h`** quick zoom presets, synced **Zoom In** (anchored to the live edge and stopping at the last 5 samples) / **Zoom Out** / **Reset** controls, synced hover crosshair across both charts, compact single-line inventory strip, compact single-line-per-node **Node Health** summary (status, load `1m/5m/15m`, CPU %, RAM %, temperature, client counts, uptime, clicking through to the Node Metrics drawer), two-line Download/Upload WAN status with latest updated timestamp, side-by-side sortable VLAN & Wi-Fi/Wired traffic tables, 10s default polling cadence (5–300s configurable), SSE immediate header flush + 15s keepalive + 10s fallback poll, a **collapsible icon-rail desktop sidebar** (`AppShell.tsx`), and a **Customize Dashboard** mode (`DashboardLayoutControls.tsx`) allowing drag-and-drop tile reordering, `⅓ / ½ / ⅔ / Full` width resizing to share rows, tile removal/restoration, and `localStorage` persistence.
- **Expandable Live Connection Map, Animated Flows & Dashboard Tile (`ExternalConnectionsPage.tsx`, `ConnectionMapTile.tsx`):** Added a full-screen expandable map view (`Esc` to exit), an opt-in **Animate Flows** toggle (`localStorage`-persisted) rendering curved directional flow lines, animated dashed streams, glowing `<animateMotion>` packet orbs (cyan/blue Inbound `Dest → Home`, emerald/green Outbound `Home → Dest`, scaled by throughput), and pulsing origin/cluster rings; automatic offline gateway origin resolution from `/proc/net/nf_conntrack` reply WAN IPs + local `.mmdb` when manual Home coordinates aren't set; an opt-in **Live Connection Map** dashboard tile (`connection_map`, hidden by default so live SSE polling only runs when added via **Customize Dashboard**); and opt-in periodic GeoIP/ASN `.mmdb` auto-updates (`auto_update_geoip`, `geoip_update_days` — Weekly / 14d / Monthly, Migration v10) in **Settings → Metrics & GeoIP**.
