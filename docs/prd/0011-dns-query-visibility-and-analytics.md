# PRD 0011: DNS Query Visibility, Traffic & Top Domains

- **Status:** Implemented
- **Author:** wrtpulse
- **Created:** 2026-12-18
- **Dependencies:** PRD 0001 (OpenWRT Node & DHCP Discovery), PRD 0002 (Connected Devices), PRD 0004 (Syslog Ingestion)

## 1. Overview & Goals

OpenWRT routers run `dnsmasq` for local DNS resolution, caching, and ad/domain blocking, but `dnsmasq` query logging is disabled by default (`logqueries=0`) and raw syslog lines don't provide aggregated traffic or top-domain visibility.

PRD 0011 adds **DNS Query Visibility** (`/dns`) to `wrtpulse`:
1. **Real-Time `dnsmasq` Query Ingestion:** Hooks directly into the syslog ingestion pipeline (`internal/syslog` → `internal/dns`) to parse `query[<type>]`, `forwarded`, `cached`, `reply`, `config` (blocked/override), and `/etc/hosts` lines in real time, correlating each query with its outcome (`forwarded`, `cached`, `blocked`, `nxdomain`, `local`), upstream resolver, answer, and resolved Connected Device name.
2. **One-Click OpenWRT `logqueries` Setup:** Detects `dhcp.@dnsmasq[0].logqueries` on SSH-connected OpenWRT DNS/DHCP routers and lets admins enable or disable `dnsmasq` query logging with a single confirmation dialog (`uci set dhcp.@dnsmasq[0].logqueries='1' && uci commit dhcp && /etc/init.d/dnsmasq reload`).
3. **DNS Traffic & Top-Domain Analytics:** Provides KPIs (Total Queries, Unique Domains, Active Clients, Cache Hit Rate %, Blocked/NXDOMAIN %), a time-series DNS traffic chart, cross-filterable Top Domains, Top Client Devices, Top Blocked/NXDOMAIN Domains, Query Types, Upstream Resolvers, and a searchable live DNS query log.

## 2. Data Model (Migration v15)

### `dns_queries` (7-Day Retention)
- `id INTEGER PRIMARY KEY AUTOINCREMENT`
- `queried_at TEXT NOT NULL` (RFC 3339 UTC, indexed)
- `node_id`, `node_name`
- `client_ip`, `device_id`, `device_name` (resolved via in-memory device IP cache)
- `domain`, `query_type` (`A`, `AAAA`, `HTTPS`, `PTR`, `SRV`, `TXT`, etc.)
- `action` (`forwarded`, `cached`, `blocked`, `nxdomain`, `local`, `unknown`)
- `upstream`, `answer`
- Indexes on `(queried_at)`, `(domain, queried_at)`, `(client_ip, queried_at)`, and `(action, queried_at)` with hourly pruning beyond 7 days.

## 3. REST API

- `GET /api/v1/dns/analytics?range=24h&q=...&domain=...&client_ip=...&qtype=...&action=...&limit=150` (Read) — Returns summary KPIs, time-series buckets, top domains, top blocked/NXDOMAIN domains, top client devices, query type & upstream breakdowns, recent matching queries, and per-node OpenWRT `logqueries` status.
- `POST /api/v1/dns/logging` (Admin) — Body `{ node_id, enabled }` — Enables or disables `dhcp.@dnsmasq[0].logqueries` via SSH and reloads `dnsmasq`.

## 4. UI / UX (`/dns`)

- Sidebar navigation entry **DNS** (`TravelExploreOutlinedIcon`) right next to **DHCP**.
- OpenWRT `dnsmasq` logging status banner with one-click Enable/Disable confirmation dialog.
- 5 summary KPI cards, interactive `TimeSeriesChart` (Total, Forwarded, Cached, Blocked/NXDOMAIN), cross-filterable Top Domains, Top Querying Client Devices (with click-through to `/devices`), Top Blocked/NXDOMAIN Domains, Query Types & Upstream chips, and a searchable/filterable Recent DNS Queries table with 15s auto-refresh.
- Configurable **Top DNS Domains** widget (`top_dns`) on the Overview Dashboard showing top queried domains, client counts, total query & cache hit % summary, and click-through to `/dns`.
- **Connection Map DNS Enrichment:** External Connections (`/connections` and the Live Connection Map dashboard tile) prefer exact forward DNS domain names observed in `dns_queries` (last 24h) over reverse PTR lookups, displaying the queried domain name prominently in map pin details, tables, and search.

## 5. Verification Criteria

- [x] Migration v15 creates `dns_queries` and indexes cleanly.
- [x] `ParseDnsmasqLine` unit tests verify parsing of `query[...]`, `forwarded`, `cached`, `reply`, `config` (blocked), `/etc/hosts`, and ignoring `dnsmasq-dhcp`.
- [x] `syslog.Service` invokes `dns.Service.IngestSyslogBatch` for live syslog batches.
- [x] `GET /api/v1/dns/analytics` and `POST /api/v1/dns/logging` work cleanly with RBAC (`RequireRead` / `RequireAdmin`).
- [x] `/dns` renders cleanly in light/dark mode and narrow viewports.
