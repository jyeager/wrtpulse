# wrtpulse Architecture Plan

> **Living Document:** This document captures the initial high-level architecture for `wrtpulse`. Specific protocols, schemas, and feature scopes will be defined and refined in individual [PRDs](prd/README.md) before implementation.

## Deployment Target

`wrtpulse` is a self-hosted **web application** designed to run inside a **single Docker container on Linux** (via Docker / Docker Compose). Users access the monitoring dashboard and alerting controls through a browser, while the container ingests data from one or more OpenWRT routers over the LAN/network—either via a built-in **syslog listener** or by **connecting to and consuming from an external syslog server**—and persists state to a mounted Linux host volume.

## Design Principles

1. **Docker-First Linux Web App:** Ship as a single container built via a multi-stage `Dockerfile` (Linux target, `amd64`/`arm64`), serving the React/TypeScript website and backend API over HTTP, optionally exposing a syslog listener port, and persisting data/config to a mounted volume.
2. **Lightweight & Self-Contained:** The Go backend serves the compiled frontend assets directly alongside the API, collectors (syslog ingestion and metrics), storage, and alerting engine—no external database or multi-service stack required out of the box.
3. **Flexible Syslog Ingestion:** Works standalone by receiving OpenWRT's native remote syslog (`logd`) directly with zero extra router packages, *or* integrates with an existing external syslog server on another host by connecting to and consuming OpenWRT logs from it.
4. **Router-Friendly (Runs Off-Router):** Because `wrtpulse` runs on a Linux Docker host rather than on the router itself, CPU, RAM, and flash overhead on OpenWRT stays minimal.
5. **PRD-Driven Iteration:** Build incrementally around clear, scoped PRDs rather than locking in premature abstractions.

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
| `web/` | React + TypeScript web dashboard |
| `deploy/` | Multi-stage `Dockerfile`, `docker-compose.yml` (web UI + optional syslog port mappings), and Linux deployment docs/examples |

## Decisions Settled by Approved PRDs

- **Environment Discovery & Reusable Metadata ([PRD 0001](prd/0001-environment-discovery-and-topology.md)):** Per-node selectable **SSH** and **`ubus` HTTP/HTTPS** transports discover OpenWRT nodes (including telemetry capability flags like `nf_conntrack_acct` and `flow_offloading`, plus an opt-in user-confirmed SSH helper to enable conntrack accounting), VLANs, DHCP servers/pools, Wi-Fi networks, and multi-signal inter-node topology (with manual UI overrides). Persisted in **embedded SQLite** (`/data/wrtpulse.db`, encrypted credentials at rest via AES-256-GCM) and hydrated immediately on startup for reuse across all future epics.
- **Connected Devices, On-Demand Live Traffic & WAN Path ([PRD 0002](prd/0002-connected-devices-and-network-path.md)):** Multi-MAC/multi-IP logical device model (`devices` → `device_interfaces` → `device_addresses`) with a bundled & updatable offline MAC manufacturer DB (24/28/36-bit OUI/MA-M/MA-S in `/data/oui/`), hybrid 5-minute reconciliation sync + activity-driven updates (`DeviceActivityIngestor`), 3-state `online`/`offline`/`archived` lifecycle with configurable age thresholds and UI toggle, multi-criteria search, on-demand selected-device live RX/TX traffic streaming (zero idle router overhead), and on-demand hop-by-hop WAN path highlighting overlaid on the main Topology graph.
- **Overall System Metrics, Per-Node Telemetry & External Connections Map ([PRD 0003](prd/0003-system-and-node-metrics.md)):** 30s background batched polling via PRD 0001 transports + multi-target WAN latency prober (`1.1.1.1`, `8.8.8.8`, configurable) with tiered SQLite retention (`raw 24h`, `5m 7d`, `1h 30d`), trunk-aware per-VLAN/SSID/wired and per-node interface/load/client metrics, and an on-demand External Connections drill-in (synced List + bundled minimal offline vector World Map using standard `.mmdb` GeoIP in `/data/geoip/` with opt-in free download or UI upload, and a 2-minute gray fade-out for dying flows).

## Key Decisions Deferred to Future PRDs

The following areas remain open for upcoming PRDs:

1. **Syslog Ingestion & Log Retention (Dual Mode):**
   - *Direct receiver mode:* Built-in UDP/TCP (and optional TLS) listener accepting remote syslog straight from OpenWRT `logd` or forwarded from an upstream syslog server (`rsyslog`/`syslog-ng`).
   - *External syslog server consumer mode:* Connecting to and consuming OpenWRT logs from an existing syslog server on another host (exact connector protocol—stream/relay, API, SSH/file tail, etc.—plus hostname/tag filtering and checkpointing).
   - *Parsing, correlation & retention:* RFC 3164 / RFC 5424 handling, router identification against PRD 0001 nodes, feeding live events into PRD 0002's `DeviceActivityIngestor`, structured OpenWRT log parsers (`dnsmasq`, `hostapd`, `netifd`, `dropbear`, firewall), live syslog stream viewer, and log retention/pruning policies.
2. **Alerting Model:** Metric threshold rules (WAN down/latency, node load), device/environment rules (new device, rogue DHCP server, link drop), syslog event/pattern rules (repeated auth failures, firewall spikes), flapping/cooldown handling, and notification channel integrations.
3. **Authentication & Reverse-Proxy Networking:** Dashboard login, reverse-proxy compatibility (Caddy/Traefik/Nginx), Docker networking and optional syslog port mapping (`514` vs. non-privileged host ports), and external syslog server credentials/TLS.
