# PRD 0009: Interactive Traffic Analysis & Time-Window Explorer (Epic)

- **Status:** Implemented
- **Author:** @jyeager
- **Created:** 2026-12-14
- **Updated:** 2026-12-14

## 1. Problem Statement

When a bandwidth spike or unusual traffic pattern occurs on the network (e.g., at 2:15 AM or during a work call), operators currently see aggregate WAN throughput and per-device totals, but cannot dig into a specific historical time slice to answer: *"Which devices, VLANs, external destinations, organizations (ASNs), applications/ports, or countries drove traffic during that exact window?"*

Users need an interactive **Traffic Analysis Explorer** where they can brush-select any time window on a timeline, inspect top-level breakdowns across multiple dimensions, cross-filter freely across dimensions, and drill down into nested breakdowns inside any item.

## 2. Goals

- **Interactive Time-Window Selection:** Select preset windows (`1h | 6h | 12h | 24h | 7d | 30d`) or **click & drag across any spike** on the timeline chart to focus all breakdowns onto that exact start/end timestamp window.
- **7 Top-Level Breakdown Dimensions:**
  1. **Devices** (logical PRD 0002 devices with click-through to Device Detail)
  2. **Destinations** (external IP / hostname + ASN + country)
  3. **Organizations / ASN** (powered by offline GeoIP ASN `.mmdb`, e.g., Cloudflare, Netflix, Steam, Google)
  4. **VLANs** (consistent cross-screen VLAN colors)
  5. **Applications & Ports** (protocol + port + well-known service classification, e.g., `HTTPS (443)`, `QUIC (UDP/443)`, `DNS (53)`, `WireGuard (51820)`, `SSH (22)`)
  6. **Countries** (powered by offline GeoIP City `.mmdb`)
  7. **Wi-Fi SSID & Wired Access** (connection type & SSID breakdown)
- **Cross-Filtering & Nested Drill-Downs:**
  - Clicking **Filter** on any breakdown row adds an active filter chip (combining multiple dimensions simultaneously, e.g., `VLAN 20 + Inbound + Country: US`) and updates both the timeline and every breakdown tab.
  - Clicking **Drill Down** on any row expands an inline nested breakdown sliced by any other dimension (e.g., `VLAN` → `Devices` → `Organizations` → `Destinations` / `Apps & Ports`).
  - **Direction Toggle:** Switch between **Total**, **Inbound (Download)**, and **Outbound (Upload)** volume sorting & shares.
- **Lightweight Bounded Historical Flow Storage:** Collect aggregated 60-second gateway flow deltas into tiered SQLite `traffic_flow_metrics` (`5m` buckets for 48h, `1h` rollups for 30d) using router-side `awk` aggregation and zero outbound GeoIP API calls.

## 3. Non-Goals

- Full packet capture (pcap) or deep packet payload inspection.
- Sending destination IPs to external GeoIP/threat-intelligence web APIs (strictly offline `.mmdb`).

## 4. Functional Requirements

1. **Tiered Flow Persistence (`Migration v9` — `traffic_flow_metrics`):**
   - Stores `(tier, bucket_ts, device_id, vlan_id, ssid, connection_type, node_id, dst_ip, dst_host, asn_org, country_code, country_name, proto, dst_port, app_label, rx_bytes, tx_bytes)`.
   - Automatically compacts `5m` → `1h` and prunes `5m > 48h` and `1h > 30d`.
   - Included in PRD 0006's optional `metrics_history` backup category.
2. **60-Second Gateway Flow Rollup Collector (`internal/metrics/flow_collector.go`):**
   - Runs a compact router-side `awk` aggregation over `/proc/net/nf_conntrack` on the primary gateway over persistent SSH, computing monotonic per-flow byte deltas, attributing internal IPs to PRD 0002 devices/VLANs/SSIDs, enriching external IPs via offline GeoIP/ASN `.mmdb`, classifying well-known ports/protocols, and accumulating into the current `5m` bucket.
3. **Multi-Dimensional Analysis API (`GET /api/v1/traffic/analysis`):**
   - Supports `range` or explicit `start` & `end` RFC3339 timestamps, `group_by` (`device|destination|asn|vlan|app|country|network`), `direction` (`total|inbound|outbound`), search `q`, and combinable filters (`device_id`, `dst_ip`, `asn_org`, `vlan_id`, `app_label`, `country_code`, `ssid`, `connection_type`, `proto`, `dst_port`).
   - Returns filtered `timeline` series, ranked `breakdown` rows with `share_pct`, and total RX/TX/combined volume.
4. **Interactive Traffic Analysis UI (`/traffic` — `TrafficAnalysisPage.tsx`):**
   - Accessible from the left sidebar (**Traffic**).
   - Interactive brush-to-zoom timeline chart, removable cross-filter chips, 7 top-level breakdown tabs, inline nested drill-downs into any other dimension, direction selector, search input, and direct click-through to Device Detail (`/devices?device=<id>`).

## 5. Acceptance Criteria

- [x] SQLite Migration v9 creates `traffic_flow_metrics` with automatic `5m` (48h) → `1h` (30d) compaction/pruning and PRD 0006 backup integration.
- [x] Gateway flow collector parses router-side aggregated conntrack flows, computes wrap-safe deltas, attributes devices/VLANs/SSIDs, classifies common ports/protocols, and enriches offline GeoIP/ASN cleanly (covered by unit tests with anonymized RFC 5737 fixtures).
- [x] `GET /api/v1/traffic/analysis` accurately filters by time window and any combination of dimensions and returns both filtered timeline buckets and ranked breakdowns.
- [x] Users can brush-select a specific time window on `/traffic`, switch between all 7 top-level breakdowns, add/remove cross-filters, expand inline nested breakdowns, and click through to Devices.
