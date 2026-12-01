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
| `0001` | [Environment Discovery, Inventory & Network Topology (Epic)](0001-environment-discovery-and-topology.md) | Approved |
| `0002` | [Connected Devices Inventory & Network Path to WAN (Epic)](0002-connected-devices-and-network-path.md) | Approved |
| `0003` | [Overall System Metrics, Per-Node Telemetry & External Connections Map (Epic)](0003-system-and-node-metrics.md) | Approved |
| `0004` | [Syslog Ingestion, Log Explorer & Unified Multi-Channel Alerting (Epic)](0004-syslog-ingestion-and-alerting.md) | Approved |
| `0005` | [Authentication, External Access & OpenWRT Reverse Proxy Deployment (Epic)](0005-auth-and-reverse-proxy.md) | Approved |
