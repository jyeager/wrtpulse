# wrtpulse Architecture Plan

> **Living Document:** This document captures the initial high-level architecture for `wrtpulse`. Specific protocols, schemas, and feature scopes will be defined and refined in individual [PRDs](prd/README.md) before implementation.

## Deployment Target

`wrtpulse` is a self-hosted **web application** designed to run inside a **single Docker container on Linux** (via Docker / Docker Compose). Users access the monitoring dashboard and alerting controls through a browser, while the container ingests data from one or more OpenWRT routers over the LAN/network—either via a built-in **syslog listener** or by **connecting to and consuming from an external syslog server**—and persists state to a mounted Linux host volume.

## Design Principles

1. **Docker-First Linux Web App:** Ship as a single container built via a multi-stage `Dockerfile` (Linux target, `amd64`/`arm64`), serving the React/TypeScript website and backend API over HTTP, optionally exposing a syslog listener port, and persisting data/config to a mounted volume.
2. **Lightweight & Self-Contained:** The Go backend serves the compiled frontend assets directly alongside the API, collectors (syslog ingestion and metrics), storage, and alerting engine—no external database or multi-service stack required out of the box.
3. **Flexible Syslog Ingestion:** Works standalone by receiving OpenWRT's native remote syslog (`logd`) directly with zero extra router packages, *or* integrates with an existing external syslog server on another host by connecting to and consuming OpenWRT logs from it.
4. **Router-Friendly (Runs Off-Router):** Because `wrtpulse` runs on a Linux Docker host rather than on the router itself, CPU, RAM, and flash overhead on OpenWRT stays minimal.
5. **Mobile-Friendly Material Design 3 & Dark Mode:** Deliver a responsive, touch-friendly Google Material Design 3 web UI with first-class Light and Dark themes across phones, tablets, desktops, and always-on wallboards.
6. **PRD-Driven Iteration:** Build incrementally around clear, scoped PRDs rather than locking in premature abstractions.

## High-Level System Overview

```mermaid
flowchart LR
    Browser["Web Browser<br/>(Dashboard UI)"]

    subgraph LinuxHost["Linux Host (Docker)"]
        subgraph Container["wrtpulse Container"]
            WEB["Go HTTP Server<br/>(React + TS Website & REST/WS API)"]
            SYS["Syslog Collector<br/>(Direct Listener & External Consumer)"]
            COL["Metrics Collector<br/>(Adapters TBD in PRD)"]
            STO["Storage Layer"]
            ALT["Alerting Engine"]
        end
        VOL[("Mounted Volume<br/>(Config & Persistent Data)")]
    end

    subgraph Routers["OpenWRT Router(s)"]
        OW["OpenWRT System<br/>(logd / ubus / interfaces / DHCP / Wi-Fi)"]
    end

    EXT["External Syslog Server<br/>(Optional, on Another Host)"]

    subgraph Destinations["Notification Channels"]
        NOTIF["Webhooks / Chat / Email / Push"]
    end

    Browser <-->|"HTTP (or via Reverse Proxy)"| WEB
    WEB <--> STO
    SYS --> STO
    SYS --> ALT
    COL --> STO
    COL --> ALT
    STO <--> VOL
    OW -->|"Direct Remote Syslog (UDP/TCP)"| SYS
    OW -.->|"Remote Syslog"| EXT
    EXT -.->|"Connect & Consume (Protocol TBD in PRD)"| SYS
    OW <-->|"Metrics transport (TBD in PRD)"| COL
    ALT --> NOTIF
```

## Planned Module Layout

| Path | Responsibility |
| --- | --- |
| `cmd/wrtpulse/` | Go server entrypoint, config/env flags, graceful container shutdown (`SIGTERM`) |
| `internal/config/` | Configuration loading (mounted config file + environment variables) |
| `internal/collector/` | Data ingestion: environment discovery adapters (SSH & `ubus` HTTP/HTTPS for nodes, VLANs, DHCP, Wi-Fi, topology), OpenWRT syslog collector (direct receiver + external consumer), and future metrics adapters |
| `internal/store/` | Embedded SQLite (`/data/wrtpulse.db`, WAL mode) persisting reusable environment metadata (nodes, VLANs, DHCP, Wi-Fi, topology), metrics, and parsed syslog events on the mounted Docker volume |
| `internal/alert/` | Rule evaluation for metric thresholds and syslog events, deduplication/cooldowns, and notification dispatchers |
| `internal/api/` | REST/WebSocket endpoints and static serving for the React/TS website |
| `web/` | React + TypeScript web dashboard (Google Material Design 3, mobile-first responsive layout, Light/Dark themes) |
| `deploy/` | Multi-stage `Dockerfile`, `docker-compose.yml` (web UI + optional syslog port mappings), and Linux deployment docs/examples |

## Frontend UI & Visual Design Standards

- **Design System (Google Material Design 3 / M3):**
  - Follow Material Design 3 guidelines across layout, spacing, typography, elevation/tonal surfaces, Material Symbols iconography, and standard Material React components (Top App Bar, Navigation Bar/Rail/Drawer, Cards, Filter Chips, Data Tables, Dialogs, Bottom Sheets, Snackbars).
  - Use semantic M3 color roles (`surface`, `surface-container`, `primary`, `secondary`, `on-surface`, plus accessible `error`, `warning`, and `success` tones for WAN/node health, syslog severities, and alert badges).
- **Mobile-Friendly Responsive Design:**
  - **Adaptive Navigation:** Bottom Navigation Bar (for top-level sections like Overview, Devices, Topology, Logs) + slide-out Navigation Drawer on compact/mobile viewports; Navigation Rail on tablets; collapsible Sidebar on desktop; minimal-chrome Kiosk mode (`?kiosk=1`) for always-on displays.
  - **Mobile-Adapted Data Views:** Dense multi-column tables (Devices, VLANs, Syslog Explorer, External Connections, Alert History) automatically switch to touch-friendly stacked Material Cards or condensed priority columns on small screens; detail side drawers adapt into full-screen modal sheets on mobile.
  - **Touch & Mobile Polish:** Minimum `48×48px` touch targets for interactive controls, pinch-to-zoom and drag-to-pan support on the Topology graph and Offline World Map, responsive charts, and mobile-friendly meta tags (`viewport`, dynamic `theme-color`, add-to-home-screen manifest support).
- **Dark Mode (First-Class):**
  - Support **`System`** (follows `prefers-color-scheme`), **`Light`**, and **`Dark`** modes with an easily accessible theme toggle in the Top App Bar and Settings, persisted locally and applied before first paint to prevent light-mode flash.
  - All data visualizations—time-series traffic/latency charts, Topology graph, Offline World Map (including fading-to-gray external connections), and severity-highlighted Log Explorer rows—must consume M3 theme tokens so Dark Mode remains high-contrast and comfortable on both phones and always-on monitors.

## Decisions Settled by Approved PRDs

- **Environment Discovery & Reusable Metadata ([PRD 0001](prd/0001-environment-discovery-and-topology.md)):** Per-node selectable **SSH** and **`ubus` HTTP/HTTPS** transports discover OpenWRT nodes (including telemetry capability flags like `nf_conntrack_acct` and `flow_offloading`, plus an opt-in user-confirmed SSH helper to enable conntrack accounting), VLANs, DHCP servers/pools, Wi-Fi networks, and multi-signal inter-node topology with progressive detail levels (defaulting to a clean **Simplified View** of OpenWRT nodes and primary links, an **Expanded View** revealing user-added unmanaged/"dumb" devices such as MoCA adapters/switches/modems, per-link supported VLAN labels, port/speed details, and alternate wireless mesh gateway paths, plus a further **Zoomed-In / Wired Devices** layer for placing wired devices at their exact physical port or switch/MoCA location). Persisted in **embedded SQLite** (`/data/wrtpulse.db`, encrypted credentials at rest via AES-256-GCM) and hydrated immediately on startup for reuse across all future epics.
- **Connected Devices, On-Demand Live Traffic & WAN Path ([PRD 0002](prd/0002-connected-devices-and-network-path.md)):** Multi-MAC/multi-IP logical device model (`devices` → `device_interfaces` → `device_addresses`) with a bundled & updatable offline MAC manufacturer DB (24/28/36-bit OUI/MA-M/MA-S in `/data/oui/`), hybrid 5-minute reconciliation sync + activity-driven updates (`DeviceActivityIngestor`), 3-state `online`/`offline`/`archived` lifecycle with configurable age thresholds and UI toggle, multi-criteria search, on-demand selected-device live RX/TX traffic streaming (zero idle router overhead), and on-demand hop-by-hop WAN path highlighting overlaid on the main Topology graph.
- **Overall System Metrics, Per-Node Telemetry & External Connections Map ([PRD 0003](prd/0003-system-and-node-metrics.md)):** 30s background batched polling via PRD 0001 transports + multi-target WAN latency prober (`1.1.1.1`, `8.8.8.8`, configurable) with tiered SQLite retention (`raw 24h`, `5m 7d`, `1h 30d`), trunk-aware per-VLAN/SSID/wired and per-node interface/load/client metrics, and an on-demand External Connections drill-in (synced List + bundled minimal offline vector World Map using standard `.mmdb` GeoIP in `/data/geoip/` with opt-in free download or UI upload, and a 2-minute gray fade-out for dying flows).
- **Syslog Ingestion, Log Explorer & Unified Multi-Channel Alerting ([PRD 0004](prd/0004-syslog-ingestion-and-alerting.md)):** Dual-mode syslog ingestion—direct UDP/TCP listener (off by default, `514:5514` documented) and external Linux `rsyslog`/`syslog-ng` SSH pull expecting one log file per OpenWRT node (with missing-file path prompts and rotation-safe inode/offset checkpointing)—backed by batched SQLite + FTS5 storage (default 14d / 500k rows), real-time enrichment into PRD 0002's `DeviceActivityIngestor`, Global & Per-Node Log Explorers surfacing Warnings/Errors prominently, direct query-to-rule creation with 24h backtest preview, and a unified Alerting Engine dispatching to **Discord**, **Pushover**, **ntfy**, and **Generic Webhooks** (pre-created disabled starter rules with guided suggestions).
- **Authentication, External Access & OpenWRT Reverse Proxy Deployment ([PRD 0005](prd/0005-auth-and-reverse-proxy.md)):** Zone-aware access control using anti-spoofing `trusted_proxies` and PRD 0001 per-VLAN trust toggles: external traffic requires **Standard OIDC** or **GitHub OAuth** matching a fail-closed allowlist (defaulting to `viewer` with promotion to `admin`); trusted internal VLANs allow always-on read-only / Kiosk dashboard mode while gating all edits behind Admin auth (plus an optional internal-only Argon2id break-glass admin for WAN outages). External HTTPS access deploys **`nginx-ssl`** + free automated **Let's Encrypt** (ACME DNS-01, or custom PEM) + optional OpenWRT **`ddns-scripts`** + a single-port WAN firewall rule on a non-standard port (default `8443`; `80`/`443` hard-blocked so LuCI stays strictly internal and untouched) via explicit user-confirmed SSH setup or manual config export.

## Future Roadmap / Post-v1 Scope

All five core v1 architecture epics ([PRD 0001](prd/0001-environment-discovery-and-topology.md) through [PRD 0005](prd/0005-auth-and-reverse-proxy.md)) are now approved and ready for phased implementation. Additional post-v1 enhancements (e.g., Grafana Loki log-consumer adapter, long-term per-device historical bandwidth analytics, SMTP/email alert channel, or multi-router backup/config snapshots) will be captured as subsequent PRDs (`0006+`).
