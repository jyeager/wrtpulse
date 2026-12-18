# Product Requirements Documents (PRDs)

This directory contains the PRDs that define features, architecture decisions, and milestones for `wrtpulse`.

## Naming Convention

Use zero-padded sequential numbers with kebab-case slugs:

```text
docs/prd/0001-environment-discovery-and-topology.md
docs/prd/0002-syslog-ingestion.md
docs/prd/0003-alerting-engine.md
```

Copy [`TEMPLATE.md`](TEMPLATE.md) when starting a new PRD.

## Status Lifecycle

- **Draft** — Initial exploration and open questions
- **In Review** — Ready for design feedback and alignment
- **Approved** — Ready to implement
- **Implemented** — Shipped in the codebase

## PRD Index

| ID | Title | Status |
| --- | --- | --- |
| `0001` | [Environment Discovery, Inventory & Network Topology (Epic)](0001-environment-discovery-and-topology.md) | Implemented |
| `0002` | [Connected Devices Inventory & Network Path to WAN (Epic)](0002-connected-devices-and-network-path.md) | Implemented |
| `0003` | [Overall System Metrics, Per-Node Telemetry & External Connections Map (Epic)](0003-system-and-node-metrics.md) | Implemented |
| `0004` | [Syslog Ingestion, Log Explorer & Unified Multi-Channel Alerting (Epic)](0004-syslog-ingestion-and-alerting.md) | Implemented |
| `0005` | [Authentication, External Access & OpenWRT Reverse Proxy Deployment (Epic)](0005-auth-and-reverse-proxy.md) | Implemented |
| `0006` | [Secret Key Isolation, Portable Backup/Export & Seamless Host Migration (Epic)](0006-backup-export-and-restore.md) | Implemented |
| `0007` | [Linux Docker Installer, Boot Auto-Start & GitHub Updater (Epic)](0007-linux-installer-and-github-updater.md) | Implemented |
| `0008` | [Per-Device Historical Bandwidth Tracking & Router `nlbwmon` Integration (Epic)](0008-per-device-usage-tracking.md) | Implemented |
| `0009` | [Interactive Traffic Analysis & Time-Window Explorer (Epic)](0009-traffic-analysis-explorer.md) | Implemented |
| `0010` | [Wi-Fi Health, RF Advisor & 802.11r Roaming Analytics (Epic)](0010-wifi-health-rf-advisor-and-roaming.md) | Implemented |
| `0011` | [DNS Query Visibility, Traffic & Top Domains (Epic)](0011-dns-query-visibility-and-analytics.md) | Implemented |
| `0012` | [OpenWRT Firmware Update Tracker & Alerting](0012-openwrt-firmware-update-tracker.md) | Implemented |
| `0013` | [Scheduled & On-Demand WAN Speed Tests](0013-wan-speed-tests.md) | Implemented |
| `0014` | [Watched Devices, Suggestions & Offline Alerting](0014-watched-devices-and-offline-alerts.md) | Implemented |
| `0015` | [LAN-Only OpenWRT Nginx Manager & External Nginx UI Link](0015-openwrt-nginx-manager.md) | Implemented |

## Recommended Implementation Order

To avoid retrofitting auth/zone middleware across dozens of routes while respecting data dependencies (PRD 0005 relies on PRD 0001's discovered VLAN CIDRs and gateway SSH transport):

1. **Phase 1 — Foundation + Auth Middleware Skeleton (`PRD 0001 M1` + `PRD 0005 M1`):** Go + React/TS (Material Design 3, mobile-responsive, Dark Mode) Linux Docker skeleton, SQLite migrations & AES-256-GCM secret storage in `/data`, seed config loader, `LoadEnvironment` hydration, Node CRUD, and the zone/auth HTTP middleware contract (`TrustedProxy` → `ZoneClassifier` → `RequireRead`/`RequireAdmin` + `/api/v1/auth/me`).
2. **Phase 2 — Complete PRD 0001 (Environment Discovery & Progressive Topology):** SSH & `ubus` transports, node/VLAN/DHCP/Wi-Fi discovery, unmanaged/"dumb" topology devices, and the 3-level Simplified → Expanded → Zoomed-In Topology UI.
3. **Phase 3 — Complete PRD 0005 (OAuth/OIDC, Break-Glass Admin, Kiosk & OpenWRT Reverse Proxy):** OIDC + GitHub OAuth allowlist, internal-only break-glass admin, Kiosk display mode, and primary WAN OpenWRT `nginx-ssl` + Let's Encrypt + `ddns-scripts` deployment.
4. **Phase 4 — PRD 0002 (Connected Devices & WAN Path):** Multi-MAC/IP devices, bundled & updatable offline MAC manufacturer DB, 5-minute sync + activity hooks, age-based archiving, multi-criteria search, on-demand live traffic, and on-demand WAN path highlighting.
5. **Phase 5 — PRD 0003 (System & Node Metrics + External Connections Map):** 30s batched polling, multi-target WAN latency (`1.1.1.1`/`8.8.8.8`), tiered SQLite retention, per-node metrics, and on-demand External Connections List + minimal offline World Map (`.mmdb` GeoIP + 2-minute gray fade).
6. **Phase 6 — PRD 0004 (Syslog Ingestion & Unified Alerting):** Direct UDP/TCP listener (off by default), external per-node SSH log tailing, SQLite FTS5 Log Explorer + Warnings/Errors surfacing, query-to-rule builder, and Discord/Pushover/ntfy/Webhook alerting (wiring PRD 0005 cert/DDNS alerts into the unified alert bus).
7. **Phase 7 — PRD 0006 (Secret Key Isolation, Backup/Export & Host Migration):** Docker secret master key separation + interactive installer + Admin key backup retrieval, encrypted portable config/topology/inventory export, dry-run inspection, cross-key re-encryption restore, and atomic hot-reload for seamless device migration.
8. **Phase 8 — PRD 0007 (Linux Docker Installer, Boot Auto-Start & GitHub Updater):** Headless `wrtpulse backup` CLI, complete Linux Docker installer with encryption key + optional backup restore + `systemd` start-on-boot setup, GitHub pull updater with pre-update snapshots and health-checked rollback, and in-app version/update checker.
9. **Phase 9 — PRD 0008 (Per-Device Historical Bandwidth Tracking & `nlbwmon` Integration):** Router-native `nlbwmon` detection & confirmed one-click OpenWRT install with automatic `iw`/`nf_conntrack` fallback, 30s background tiered per-device usage rollups, and unified historical + live device inspection graphs.
10. **Phase 10 — PRD 0009 (Interactive Traffic Analysis & Time-Window Explorer):** Tiered historical flow rollups (`traffic_flow_metrics`), brush-to-zoom time-window explorer (`/traffic`), 7 cross-filterable top-level breakdowns (Devices, Destinations, Organizations/ASN, VLANs, Apps & Ports, Countries, Wi-Fi/Wired), and inline nested drill-downs.
11. **Phase 11 — PRD 0010 (Wi-Fi Health, RF Advisor & 802.11r Roaming Analytics):** 60s batched RF telemetry (`wifi_radio_metrics`) & hardware channel discovery, automatic AP-to-AP roaming log (`wifi_roaming_events`) with `hostapd` syslog-correlated `802.11r FT` vs `Standard` roam detection, per-SSID 802.11r/k/v status & one-click SSH roaming setup, two-pass `iw dev` + `iwinfo scan` neighbor & Own-AP RF Visibility matrix, interactive 2.4/5 GHz RF Channel Spectrum chart, joint whole-network 2.4/5 GHz channel optimizer (with 802.11s mesh lockstep & inter-AP RSSI weighting), TX power & 802.11r/k/v advisor, and persistent recommendation silencing (`wifi_silenced_recommendations`).
12. **Phase 12 — PRD 0011 (DNS Query Visibility, Traffic & Top Domains):** Real-time `dnsmasq` syslog query/outcome parser (`dns_queries`, 7d retention), one-click OpenWRT `logqueries` enable/disable over SSH, and `/dns` visibility dashboard with KPIs, DNS traffic chart, cross-filterable top domains/clients/blocked domains, query types/upstreams, and live searchable query log.
13. **Phase 13 — PRD 0012 (OpenWRT Firmware Update Tracker & Alerting):** Automatic 12h + on-demand OpenWRT stable release checks (`sysupgrade.openwrt.org`), per-node Firmware Selector badges on `/nodes` and the Overview Node Health tile, and built-in `OpenWRT Firmware Update Available` alerting with auto-recovery.
14. **Phase 14 — PRD 0013 (Scheduled & On-Demand WAN Speed Tests):** Zero-dependency native Go multi-stream WAN download/upload/ping/jitter benchmarks (`wan_speed_tests`, 90d retention), configurable schedule (`1h`–`24h`), `/speedtest` history & charts page, and customizable **WAN Speed Test** Overview dashboard tile.
15. **Phase 15 — PRD 0014 (Watched Devices, Suggestions & Offline Alerting):** Per-device `watched` flag (`devices.watched`, auto-archive exempt), one-click watch controls on `/devices` and the Device Detail Drawer, ranked infrastructure watch suggestions (`/api/v1/devices/watch-suggestions`), built-in `Watched Device Offline` alerting with auto-recovery, and customizable **Watched Devices** Overview dashboard tile.
16. **Phase 16 — PRD 0015 (LAN-Only OpenWRT Nginx Manager & External Nginx UI Link):** Strictly internal-LAN `/nginx` manager over SSH (`/etc/nginx/conf.d/*` wizard, raw editor, enable/disable, delete, `nginx -t` with auto-rollback, error log tail) plus configurable quick-launch link to a 3rd-party instance such as `0xJacky/nginx-ui`.
