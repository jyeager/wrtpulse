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
| `internal/collector/` | Data ingestion: OpenWRT syslog collector (direct UDP/TCP receiver + external syslog server consumers + `logd`/`dnsmasq`/`hostapd`/`netifd`/firewall parsers) and metrics collection adapters |
| `internal/store/` | Persistent metrics, parsed syslog events, and state storage backed by the mounted Docker volume |
| `internal/alert/` | Rule evaluation for metric thresholds and syslog events, deduplication/cooldowns, and notification dispatchers |
| `internal/api/` | REST/WebSocket endpoints and static serving for the React/TS website |
| `web/` | React + TypeScript web dashboard |
| `deploy/` | Multi-stage `Dockerfile`, `docker-compose.yml` (web UI + optional syslog port mappings), and Linux deployment docs/examples |

## Key Decisions Deferred to PRDs

The following areas are intentionally left open until dedicated PRDs are written:

1. **Data Sources & Collection Protocols:**
   - **Syslog Data Source (Confirmed — Dual Mode):**
     - *Direct receiver mode:* Built-in UDP/TCP (and optional TLS) listener accepting remote syslog straight from OpenWRT `logd` or forwarded from an upstream syslog server (`rsyslog`/`syslog-ng`).
     - *External syslog server consumer mode:* Connecting to and consuming OpenWRT logs from an existing syslog server on another host (exact integration options—e.g., syslog stream/relay, log-server query/tail API, SSH/file tail, or database/collector protocol—plus hostname/tag filtering and checkpointing/cursoring to avoid re-reading duplicates).
     - *Parsing & normalization:* RFC 3164 / RFC 5424 handling, router identification, rate limiting, and structured OpenWRT log parsers (`dnsmasq` DHCP leases, `hostapd` Wi-Fi events, `netifd` WAN/interface changes, `dropbear` SSH auth, firewall drops).
   - **Metrics Collection:** Complementary agentless polling from the Docker container (e.g., `ubus` JSON-RPC over HTTP/HTTPS, SSH, SNMP) vs. an optional lightweight exporter on OpenWRT vs. hybrid.
2. **Data Model & Retention:** Embedded SQLite vs. other embedded storage inside the mounted volume for both time-series metrics and indexed syslog events, including downsampling and log retention/pruning policies.
3. **Core Metrics & Dashboard UX:** Interface bandwidth, WAN health/latency, DHCP/connected clients, wireless stations, router CPU/memory/temperature, live syslog/event stream viewer, and real-time refresh (WebSockets/SSE vs. polling).
4. **Alerting Model:** Metric threshold rules, syslog event/pattern rules (e.g., WAN down, new DHCP device, repeated auth failures, firewall spikes), flapping/cooldown handling, and initial notification integrations.
5. **Authentication, Networking & Multi-Router Support:** Dashboard login, reverse-proxy compatibility (Caddy/Traefik/Nginx), Docker networking and optional syslog port mapping (`514` vs. non-privileged host ports), and secret/TLS management for router and external syslog server credentials.
