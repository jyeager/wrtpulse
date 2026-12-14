# PRD 0004: Syslog Ingestion, Log Explorer & Unified Multi-Channel Alerting (Epic)

- **Status:** Implemented
- **Author:** @jyeager
- **Created:** 2026-12-01
- **Updated:** 2026-12-11
- **Depends On:**
  - [PRD 0001: Environment Discovery, Inventory & Network Topology](0001-environment-discovery-and-topology.md)
  - [PRD 0002: Connected Devices Inventory & Network Path to WAN](0002-connected-devices-and-network-path.md)
  - [PRD 0003: Overall System Metrics, Per-Node Telemetry & External Connections Map](0003-system-and-node-metrics.md)

## 1. Problem Statement

OpenWRT routers emit rich operational logs via `logd` (`dnsmasq-dhcp`, `hostapd`, `netifd`, `dropbear`, `kernel`, firewall), yet OpenWRT's default in-memory ring buffer is tiny, vanishes on reboot, and is scattered across every router and AP. Worse, critical problems—WAN drops, repeated SSH login failures, kernel/Wi-Fi driver crashes, rogue DHCP servers, high router load, or unknown devices joining a VLAN—go unnoticed unless an admin happens to be staring at the dashboard.

`wrtpulse` needs a flexible **Syslog Ingestion & Log Explorer** that works either standalone (receiving remote syslog directly from OpenWRT) or by pulling from an existing external Linux syslog server, clearly tags which OpenWRT node produced every log, makes **warnings and errors immediately visible**, feeds real-time events into PRD 0002's device tracker, and powers a **Unified Alerting Engine** dispatching notifications to **Discord, Pushover, ntfy, and generic webhooks**.

## 2. Goals

- Support **dual-mode syslog ingestion** (usable individually or simultaneously):
  - **Direct Listener Mode:** Built-in UDP and TCP (with optional TLS) syslog server inside the `wrtpulse` Docker container receiving OpenWRT `logd` remote logs or forwarded streams.
  - **External Syslog Server Pull Mode:** Connect over SSH to an external Linux `rsyslog`/`syslog-ng` server to tail/sync OpenWRT log files with rotation-safe inode + byte-offset checkpointing, behind an extensible `SyslogConsumer` interface ready for future Loki/HTTP API adapters.
- Automatically parse RFC 3164 & RFC 5424 syslog messages, attribute every log to its **PRD 0001 OpenWRT node**, and feed real-time `dnsmasq-dhcp` and `hostapd` events directly into **PRD 0002's `DeviceActivityIngestor`**.
- Provide a fast, searchable **Log Explorer** (backed by SQLite FTS5 with configurable 14-day + max-row retention):
  - **Global Logs View** across all OpenWRT nodes showing which node generated each entry, with full-text & multi-criteria search and live tailing.
  - **Per-Node Logs View** embedded on every OpenWRT node detail page.
  - **Prominent Warnings & Errors Surfacing** via one-click severity filters, severity counter strips, row highlighting, Overview "Recent Warnings & Errors" feed, and per-node warning/error badges.
- Deliver a **Unified Alerting Engine** that evaluates rules across **Syslog** plus **PRDs 0001–0003** (WAN status/latency, node offline/load, rogue DHCP, new/watched devices) and sends structured notifications via **Discord**, **Pushover**, **ntfy**, and **Generic Webhooks** with anti-spam cooldowns, recovery notifications, test-send diagnostics, and alert history.

## 3. Non-Goals

- Replacing enterprise SIEM platforms (Elasticsearch/OpenSearch/Splunk) or indexing multi-terabyte multi-year raw log archives.
- Executing automated remediation actions on OpenWRT routers when an alert fires (alerting is notify-and-surface only).
- Building custom SMTP/SMS gateways in v1 (webhook-based providers—Discord, Pushover, ntfy, and generic HTTP webhooks—cover push, chat, and automation bridges cleanly; email/SMTP can be added as a future channel).

## 4. User Stories

- As a home network admin, I want to point my OpenWRT routers' built-in remote syslog directly at `wrtpulse` (or point `wrtpulse` at my existing Linux `rsyslog` server) and immediately browse all logs in one place knowing exactly which OpenWRT node emitted each line.
- As a network troubleshooter, I want to search across all logs by keyword, node, daemon, or time range—or open a single AP's page to see just that node's logs—and toggle "Errors & Warnings" with one click to spot failures instantly.
- As an admin who doesn't stare at dashboards all day, I want `wrtpulse` to notify me on **Discord**, **Pushover**, or **ntfy** (or a custom webhook) when my WAN goes down, a router logs critical errors, a rogue DHCP server appears, or a new unknown device joins my LAN—without flooding my phone during a transient blip.
- As a `wrtpulse` user running PRD 0002, I want incoming `dnsmasq` and `hostapd` syslog events to automatically update connected device presence and exact DHCP lease start times in real time between 5-minute syncs.

## 5. Functional Requirements

### 5.1 Dual-Mode Syslog Ingestion
1. **Mode A — Direct Built-In Syslog Listener (Off by Default):**
   - Built-in UDP and TCP (with optional TLS) syslog listener inside the `wrtpulse` Docker container—**disabled by default** so no syslog socket binds until the user explicitly enables it in Settings (or via environment/config).
   - Uses default container port `5514` with `deploy/docker-compose.yml` documenting the standard host mapping `514:5514/udp` and `514:5514/tcp` (plus a note for `5514:5514` on rootless Docker).
   - When enabled, accepts remote syslog directly from OpenWRT `logd` (zero extra router packages) or forwarded streams from `rsyslog`/`syslog-ng`.
   - Includes a read-only **OpenWRT Setup Helper** snippet in Settings showing the exact UCI / LuCI remote syslog configuration for pointing routers at `wrtpulse`.
   - Protects container stability with bounded ingestion queues and configurable per-source rate limiting (dropping/summarizing extreme log floods cleanly with an internal warning rather than exhausting RAM or SQLite).
2. **Mode B — External Linux Syslog Server Pull (Per-Node Files via SSH):**
   - Configures an external Linux syslog server (`host`, `port`, SSH key or password encrypted at rest, and a base log directory / filename convention such as `/var/log/openwrt/`).
   - Expects **one syslog file per OpenWRT node** and automatically attempts to locate a matching log file on the external server for every registered PRD 0001 OpenWRT node (matching by node hostname, management IP, or configured pattern such as `<hostname>.log` / `<ip>.log`).
   - **Missing File Prompt:** If a matching log file cannot be automatically found for a registered OpenWRT node, `wrtpulse` surfaces a clear **"Syslog file not found — specify path"** prompt for that node in the UI (allowing the user to type the exact remote path, pick from a directory listing of files found under the configured log directory, or explicitly mark that node as excluded from external syslog pull).
   - Polls/streams appended log lines per node file cleanly using **inode + byte-offset checkpoints** persisted in SQLite so container restarts and Linux `logrotate` rotations (truncate/rename) neither lose entries nor duplicate previously ingested lines.
   - Built behind a clean Go `SyslogConsumer` interface so future external adapters (e.g., Grafana Loki / Graylog HTTP API) can be added without modifying parsing, storage, UI, or alerting.

### 5.2 Parsing, Node Attribution & PRD 0002 Real-Time Enrichment
3. **Syslog Parsing & OpenWRT Node Mapping:**
   - Parses **RFC 3164** (BSD syslog, OpenWRT `logd` default) and **RFC 5424** messages, normalizing: `received_at`, `event_timestamp`, `facility`, `severity` (`0` Emergency → `7` Debug), `source_ip`, `source_host`, `app_name` (daemon/tag such as `dnsmasq-dhcp`, `hostapd`, `netifd`, `dropbear`, `kernel`, `odhcpd`, `firewall`), `pid`, and `message`.
   - Automatically matches each entry to a **PRD 0001 OpenWRT Node (`node_id`)** using registered node management IPs, discovered interface IPs, discovered hostnames, and optional user-defined syslog host aliases.
   - Logs from unrecognized hosts are still stored with `node_id = NULL` (`Unassigned`) and a one-click UI helper to map that source IP/hostname to a registered OpenWRT node.
4. **Structured OpenWRT Event Extraction & PRD 0002 Integration:**
   - Lightweight pattern extractors parse high-value OpenWRT events on ingest:
     - **`dnsmasq-dhcp`:** `DHCPACK` / `DHCPREQUEST` / `DHCPNAK` (MAC, IP, hostname, interface) → immediately calls **PRD 0002's `DeviceActivityIngestor`** to mark the device `online`, update `last_seen_at`, and record an exact `lease_start_at`!
     - **`hostapd`:** `AP-STA-CONNECTED`, `AP-STA-DISCONNECTED`, `WPA` handshake/auth failures (MAC, radio interface) → feeds PRD 0002 for instant Wi-Fi join/roam/disconnect updates!
     - **`netifd` / `pppd`:** Interface/WAN link up/down and IP change events.
     - **`dropbear`:** SSH authentication successes/failures (source IP, username).
     - **`kernel` / `firewall`:** OOM kills, Wi-Fi driver resets, and logged firewall drops.
   - Stores optional extracted `device_id` (linked to PRD 0002) and structured event type on the log entry for fast filtering and alert context.

### 5.3 Log Explorer (Global & Per-Node) & Surfacing Warnings/Errors
5. **Global Log Explorer:**
   - Displays all ingested logs across all OpenWRT nodes in a fast, paginated / virtualized reverse-chronological table with a **Live Tail** (WebSocket/SSE) pause/resume toggle.
   - Every row clearly shows: Severity badge & color indicator, Timestamp, **OpenWRT Node badge** (clickable to node detail), Daemon/Tag, Message, and linked **Client Device chip** (when associated with a PRD 0002 device).
   - Clicking a row expands full structured details (raw syslog line, facility, source IP, parsed fields, quick actions like *"Filter by this Node"*, *"Filter by this Daemon"*, or *"Create Alert Rule from this Pattern"*).
6. **Multi-Criteria & Full-Text Search (with Direct Rule Creation):**
   - Fast full-text keyword search backed by **SQLite FTS5** (plus optional regex matching) combined simultaneously with structured filters:
     - OpenWRT Node(s) (multi-select, plus `Unassigned`)
     - Severity level(s) (`Emergency`, `Alert`, `Critical`, `Error`, `Warning`, `Notice`, `Info`, `Debug`)
     - Daemon / App Tag(s) (`dnsmasq-dhcp`, `hostapd`, `netifd`, `dropbear`, `kernel`, etc.)
     - Time range (`15m`, `1h`, `6h`, `24h`, `7d`, `14d`, custom start/end)
     - Optional linked PRD 0002 Device filter and exclude keyword/pattern terms
   - **Create Alert Rule from Current Query:** A prominent **"Create Alert Rule"** button in the Log Explorer toolbar (available in both the Global Logs view and any Per-Node Logs tab) converts the active syslog search & filter query directly into a pre-filled Alert Rule draft.
7. **Per-Node Log View:**
   - Embedded as a dedicated **Logs** tab on each OpenWRT node's detail page (pre-scoped to `node_id=<this_node>`), offering the same severity pills, search bar, daemon filter, live tail, and **"Create Alert Rule"** shortcut scoped to that node.
8. **Prominent Surfacing of Warnings & Errors:**
   - **One-Click "Warnings & Errors" Toggle:** Top-level filter pill in both the Global Log Explorer and Per-Node Log tab (`Severity <= Warning`) alongside live counts per severity bucket (`Errors/Crit`, `Warnings`, `All`).
   - **Overview Dashboard Widget:** A prominent **"Recent Warnings & Errors"** panel on the main Overview dashboard surfacing the latest warning/error entries across all OpenWRT nodes (grouped or chronological, with node badge and click-through to full context).
   - **Per-Node Warning/Error Indicators:** Each OpenWRT node card/row displays a subtle badge when that node has recent `Error`/`Critical` or `Warning` logs (e.g., last 24h), linking straight to that node's filtered Warnings & Errors log view.

### 5.4 Bounded Log Storage & Retention
9. **Batched SQLite + FTS5 Storage & Automatic Pruning:**
   - Writes incoming logs in short micro-batches (e.g., flushing every `250ms–1s` or `100` entries inside a single SQLite WAL transaction) to sustain burst traffic while minimizing disk I/O.
   - Configurable retention defaults to **14 days** AND a configurable **maximum row / size cap** (e.g., default `500,000` rows, adjustable in Settings).
   - Automated hourly pruning job deletes expired or over-cap rows (keeping the FTS5 index synchronized cleanly) so disk usage in `/data` stays strictly bounded.

### 5.5 Unified Alerting Engine & Webhook Providers
10. **Notification Providers (Channels):**
    - Users can configure one or more named notification channels (encrypted secrets at rest using PRD 0001's AES-256-GCM master key):
      - **Discord:** Incoming Webhook URL, rich embed formatting (color-coded by severity: red/amber/blue/green-recovery, fields for OpenWRT Node, Device/VLAN, Trigger Summary, Timestamp), optional custom bot display name.
      - **Pushover:** App API Token + User/Group Key, automatic severity-to-priority mapping (e.g., `Critical` → High `1`, `Warning` → Normal `0`, `Info` → Low `-1`, configurable), optional sound and target device name.
      - **ntfy:** Server URL (supports both self-hosted `ntfy` instances and `https://ntfy.sh`) + Topic, optional Bearer token or Basic auth, automatic severity-to-priority (`1–5`) and emoji tag mapping, optional click-through link back to `wrtpulse`.
      - **Generic Webhook:** Configurable HTTP(S) URL (`POST`/`PUT`), custom headers (with secret masking/encryption), and customizable Go-template JSON body (for Slack, Home Assistant, Gotify, etc.).
    - Every channel supports an enabled toggle, minimum severity filter, and a **"Send Test Notification"** button returning real-time HTTP status and error diagnostics.
11. **Unified Alert Rules (Syslog + PRDs 0001–0003):**
    - Users can enable, customize, or create alert rules across all `wrtpulse` domains, assigning each rule a severity (`info`, `warning`, `critical`), cooldown period, and one or more target notification channels:
      - **Syslog Rules (Query-Driven):**
        - Uses the **same structured query schema as the Log Explorer** (text/FTS query, optional regex, OpenWRT node scope, severity levels, daemon/app tags, optional device filter, and exclude patterns) so any syslog search can be turned directly into an alert rule with identical matching semantics.
        - Supports both **instant match** (fire whenever a matching log arrives, subject to cooldown) and **rate/burst thresholds** (e.g., `>= N` matching logs within `M` minutes, such as repeated `dropbear` SSH auth failures or firewall drop spikes).
        - **Create Rule from Logs + Historical Preview:** Clicking **"Create Alert Rule"** from the Log Explorer opens the rule builder pre-populated with the active query and displays a live **24-hour historical backtest preview** (total matching log count + sample matching lines from SQLite/FTS5) so users can fine-tune filters, exclusions, thresholds, and cooldown before enabling the rule.
      - **WAN & Latency Rules (PRD 0003):** WAN interface down, WAN public IP changed, WAN latency > threshold ms or packet loss > threshold % sustained for N minutes.
      - **OpenWRT Node Health Rules (PRD 0001 & 0003):** Node unreachable/offline, sustained high CPU load / memory / temperature.
      - **Environment & DHCP Rules (PRD 0001):** Unexpected / rogue DHCP server detected on a VLAN, environment config drift detected.
      - **Device Rules (PRD 0002):** New unknown device first seen on network (with optional VLAN include/exclude filter, e.g., ignore Guest VLAN), watched/pinned device went offline or came online.
    - Ships with a curated set of **built-in starter rule templates** (e.g., *WAN Down*, *OpenWRT Node Offline*, *Critical/Error Syslog*, *Repeated SSH Auth Failures*, *Rogue DHCP Server Detected*, *New Device Joined LAN*) **pre-created in a disabled state**. When the user configures a notification channel (or visits the Alert Rules page with no enabled rules), the UI offers a **"Suggested Starter Rules"** card allowing them to review and enable recommended rules with one click.
12. **Anti-Spam Cooldowns, Recovery & Alert History:**
    - **Deduplication & Cooldown:** Tracks active alert instances by `(rule_id, scope_key)` (e.g., per node, per VLAN, or per device) and enforces a configurable per-rule cooldown (default `15 minutes`) so a noisy router or log burst cannot spam notification channels.
    - **Recovery Notifications (Optional per Rule):** Stateful rules (WAN down, node offline, high load, watched device offline) can optionally dispatch a green **Resolved / Recovered** notification once healthy again.
    - **Optional Quiet Hours:** Configurable local-time quiet window suppressing `info`/`warning` dispatches while optionally allowing `critical` alerts through (all alerts are still recorded in Alert History).
    - **Async Delivery Queue & Alert History UI:** Non-blocking dispatch worker with bounded retries (up to 3 attempts with exponential backoff) and a full **Alerts & History** page displaying active alerts, acknowledge/resolve actions, trigger details (linking straight to the offending log, node, or device), and per-channel delivery receipts (`sent` / `failed` + error details).

## 6. Technical & Architecture Notes

### Ingestion & Pipeline Architecture (`internal/collector/syslog/` & `internal/alert/`)
- **Direct Listener (`direct.go`):** Concurrent UDP packet reader + TCP/TLS framed line reader (supporting both newline-delimited and RFC 6587 octet-counting framing) writing into a bounded in-memory channel before batched SQLite insertion and real-time fan-out to:
  1. Live Tail WebSocket/SSE subscribers,
  2. Structured OpenWRT parsers → PRD 0002 `DeviceActivityIngestor`, and
  3. Unified Alerting Engine (`internal/alert/`).
- **External SSH Pull Consumer (`ssh_tail.go`):** Reuses PRD 0001's SSH client/TOFU host-key verification and AES-256-GCM credential encryption; queries file `stat` (inode + size) and reads newly appended byte ranges cleanly on a configurable short interval (e.g., `5–15s`), detecting rotation when `inode` changes or `size < last_offset` and updating SQLite checkpoints atomically with the ingested log batch.
- **Unified Alert Bus (`internal/alert/`):** Receives typed internal events from:
  - Syslog pipeline (parsed entries & burst windows),
  - PRD 0001 discovery (rogue DHCP, drift),
  - PRD 0002 device tracker (new device, watched device offline/online), and
  - PRD 0003 metrics/WAN collector (WAN status/IP/latency, node offline/load/temp).

### Storage Schema Additions (SQLite in `/data/wrtpulse.db`)
- `syslog_sources` (configuration for direct listener settings [disabled by default] + external SSH syslog servers with encrypted credentials, base directory/pattern, enabled state, and last error)
- `syslog_node_files` (`source_id`, `node_id` FK → `nodes.id`, `file_path`, `status` [`matched`|`needs_path`|`excluded`], `updated_at`)
- `syslog_checkpoints` (`source_id`, `node_id`, `file_path`, `inode`, `byte_offset`, `updated_at`)
- `syslog_host_aliases` (`pattern`, `node_id` FK → `nodes.id`)
- `syslog_entries` (`id`, `received_at`, `event_ts`, `node_id` FK → `nodes.id`, `device_id` FK → `devices.id`, `source_ip`, `source_host`, `facility`, `severity`, `app_name`, `pid`, `event_type`, `message`, `raw_line`)
- `syslog_entries_fts` (`FTS5` virtual table indexing `message`, `app_name`, `source_host` synced via SQLite triggers / batched inserts)
- `alert_channels` (`id`, `name`, `provider` [`discord`|`pushover`|`ntfy`|`webhook`], `config_encrypted`, `min_severity`, `enabled`, `created_at`, `updated_at`)
- `alert_rules` (`id`, `name`, `category` [`syslog`|`wan`|`node`|`dhcp`|`device`], `severity`, `condition_json`, `channel_ids_json`, `cooldown_sec`, `notify_recovery`, `enabled`, `is_builtin`, `created_at`, `updated_at`)
- `alert_events` (`id`, `rule_id`, `scope_key`, `status` [`firing`|`acknowledged`|`resolved`], `severity`, `title`, `summary`, `context_json`, `fired_at`, `last_triggered_at`, `acknowledged_at`, `resolved_at`)
- `alert_deliveries` (`id`, `alert_event_id`, `channel_id`, `status` [`pending`|`sent`|`failed`], `attempts`, `http_status`, `error_message`, `sent_at`)

### API Surface
- **Syslog Ingestion & Sources:**
  - `GET/PUT /api/v1/syslog/listener` (off by default; enable/disable direct UDP/TCP listener, port, rate limits, OpenWRT setup snippet)
  - `GET/POST /api/v1/syslog/sources`, `PUT/DELETE /api/v1/syslog/sources/{id}`, `POST /api/v1/syslog/sources/{id}/test`, `POST /api/v1/syslog/sources/{id}/discover-files` (auto-match per-node log files and list available files in base directory), `PUT /api/v1/syslog/sources/{id}/nodes/{node_id}/file` (set or exclude a node's remote log file path)
  - `GET/POST/DELETE /api/v1/syslog/aliases` (map unrecognized source IP/host to a PRD 0001 node)
- **Log Explorer:**
  - `GET /api/v1/logs` (FTS5 query `q`, `node_id`, `severity_max`, `severities`, `app_name`, `device_id`, `from`, `to`, cursor pagination)
  - `GET /api/v1/logs/summary` (24h warning/error counts globally and per OpenWRT node)
  - `GET /api/v1/logs/stream` (WebSocket/SSE live log tail honoring active node/severity/search filters)
- **Alerting & Providers:**
  - `GET/POST /api/v1/alerts/channels`, `PUT/DELETE /api/v1/alerts/channels/{id}`, `POST /api/v1/alerts/channels/{id}/test`
  - `GET/POST /api/v1/alerts/rules`, `PUT/DELETE /api/v1/alerts/rules/{id}`, `POST /api/v1/alerts/rules/preview` (backtests a draft syslog query rule against stored SQLite/FTS5 logs and returns recent match count + sample entries)
  - `GET /api/v1/alerts/events` (filter by status/severity/rule/node), `POST /api/v1/alerts/events/{id}/ack`, `POST /api/v1/alerts/events/{id}/resolve`
  - `GET/PUT /api/v1/settings/syslog` (retention days default `14`, max rows default `500000`, quiet hours)

### Security & Operational Notes
- All provider secrets (Discord webhook URLs, Pushover API tokens/user keys, ntfy auth tokens, generic webhook auth headers) and external syslog server SSH credentials are encrypted at rest with AES-256-GCM, masked in API responses, and never logged.
- Outbound webhook dispatches enforce request timeouts (e.g., `10s`) and prevent unbounded retry backlogs.
- All parser and alerting unit tests use anonymized syslog lines, hostnames, MACs, and RFC 5737 documentation IPs.

## 7. Epic Breakdown (Suggested Delivery Milestones)

1. **Milestone 1 — Syslog Storage (FTS5), Retention Pruner & Parser Core:** SQLite migrations (`syslog_entries`, `syslog_entries_fts`, `syslog_sources`, `syslog_checkpoints`), batched WAL writer, hourly age/row pruner, RFC 3164/5424 parser, PRD 0001 node attribution, and structured OpenWRT extractors wired into PRD 0002's `DeviceActivityIngestor`.
2. **Milestone 2 — Dual-Mode Ingestion (Direct UDP/TCP Listener + External SSH Pull):** Built-in UDP/TCP (optional TLS) receiver with rate limiting, plus external Linux `rsyslog`/`syslog-ng` SSH tailer with rotation-safe inode/offset checkpointing and source test endpoint.
3. **Milestone 3 — Global & Per-Node Log Explorer UI + Warnings/Errors Surfacing:** Global Log Explorer (FTS5 search, multi-criteria filters, live tail, node badges, one-click Warnings & Errors toggle), Per-Node Logs tab, Overview "Recent Warnings & Errors" card, and per-node warning/error badges.
4. **Milestone 4 — Unified Alerting Engine & Webhook Providers:** Alert rule evaluator subscribing to Syslog + PRDs 0001–0003 events, cooldown/dedup/recovery/quiet-hours logic, async delivery queue with retries, and **Discord**, **Pushover**, **ntfy**, and **Generic Webhook** dispatchers + Test Notification endpoint.
5. **Milestone 5 — Alerts Management, Query-to-Rule Builder & History UI:** Notification Channels setup UI (with Test button), Alert Rules builder + starter templates, **"Create Alert Rule from Query"** workflow inside the Log Explorer with 24h backtest preview, and Alert History / Acknowledge / Delivery Receipts UI.

## 8. Acceptance Criteria

- [x] The built-in direct UDP/TCP syslog listener remains **off by default** and starts listening only when explicitly enabled (with `514:5514` documented as the default Docker port mapping).
- [x] External Linux syslog server pull maps **one log file per OpenWRT node**, automatically discovers matching node files, prompts the user for the file path whenever a node's log file cannot be found, and tails lines without duplicates or loss across container restarts and log rotations.
- [x] Every ingested log entry is parsed (RFC 3164/5424) and mapped to its source OpenWRT node from PRD 0001 (or labeled `Unassigned` with easy alias mapping).
- [x] Parsed `dnsmasq-dhcp` (`DHCPACK`) and `hostapd` (`AP-STA-CONNECTED`/`DISCONNECTED`) logs feed PRD 0002's `DeviceActivityIngestor` in real time.
- [x] Users can view all logs globally (clearly showing which OpenWRT node produced each line), run fast full-text + multi-criteria searches (node, severity, daemon, time range), live-tail incoming logs, and view logs scoped to any individual OpenWRT node.
- [x] Warnings and errors are surfaced prominently via one-click severity filters, color-coded severity badges, an Overview "Recent Warnings & Errors" panel, and per-node warning/error count indicators.
- [x] Log storage stays bounded via batched writes and automatic pruning (default 14 days + configurable max-row cap) with synchronized FTS5 search.
- [x] Users can configure and test **Discord**, **Pushover**, **ntfy**, and **Generic Webhook** channels (secrets encrypted at rest) and receive formatted alerts for both syslog rules and unified PRD 0001–0003 rules (WAN down/latency, node offline/load, rogue DHCP, new/watched devices).
- [x] Users can create a new syslog alert rule directly from an active Global or Per-Node Log Explorer query (pre-filling text/regex, node scope, severity, daemon, and exclude filters), preview how many stored logs matched over the past 24h, configure instant or burst thresholds, and save it in one flow.
- [x] Built-in starter alert rules are pre-created **disabled**, with guided UI suggestions to enable recommended rules once a notification channel is added.
- [x] Per-rule cooldowns and deduplication prevent notification storms, optional recovery notifications fire when stateful issues clear, and all fired alerts and delivery receipts are visible in Alert History.
- [x] Unit tests cover RFC 3164/5424 & OpenWRT daemon parsers, SSH log-rotation checkpointing, FTS5 search & retention pruning, alert cooldown/dedup/recovery state machine, and payload formatting for Discord, Pushover, ntfy, and generic webhooks using anonymized fixtures.

## 9. Open Questions

*All initial open questions resolved:*
- **Direct Syslog Listener Default:** Disabled by default (only listens when explicitly enabled), with `514:5514/udp` (+ TCP) documented as the standard Docker port mapping (and `5514:5514` noted for rootless Docker).
- **Starter Alert Rules:** Pre-created **disabled** with guided UI suggestions to enable recommended rules once a channel is configured.
- **External Syslog Server Layout:** One log file per OpenWRT node; auto-discovered per PRD 0001 node, prompting the user for the path (or picking from the directory listing) whenever a node's file cannot be found automatically.

## 10. Implementation Notes & Refinements

- **Persistent SSH Connection Pooling & Noise Suppression:** Added per-host persistent SSH client pooling in `SSHAdapter.RunCommand` so 10s metrics polls no longer spam OpenWRT `dropbear` connect/auth/exit syslog entries, plus a **Hide wrtpulse SSH** toggle (ON by default) in the Log Explorer that suppresses historical polling chatter from `wrtpulse`'s own host IP while always keeping SSH auth failures visible.
- **Compact Paginated Log Explorer:** Defaults to a dense single-line row layout (`MM/DD HH:MM:SS`, compact severity badge, node, daemon, truncated message) with a **Compact / Detailed** toggle, click-to-expand full row details, **Clear Filters**, cursor-based pagination (`25`/`50`/`100`/`200` rows per page), and `event_ts`-based time-range filtering with request sequence guards.
- **External Syslog Server Management:** Supports adding, editing (preserving encrypted secrets when left blank), SSH connectivity testing, and per-node file discovery/picking/exclusion in **Settings → Syslog & Retention**.
- **In-App Alert Visibility & UX:** Fired alerts are always persisted and surfaced in Alert History even with zero external notification channels, with live red firing-count badges on the sidebar **Alerts** icon and top bar bell, stable alphabetical alert rule ordering when toggling, a clear Read-Only sign-in banner when not authenticated as Admin, a built-in **OpenWRT Node High Utilization** starter rule (CPU %, RAM %, and 1-minute load average thresholds with automatic recovery), and the `wrtpulse` source host (`WRTPULSE_HOST_NAME` / `os.Hostname()`) included in all outbound Discord, Pushover, ntfy, and Generic Webhook notifications.
- **Provider-Specific Notification Channel Icons:** Bundled ready-to-upload channel icons in `assets/brand/channels/` and `web/public/brand/` tailored per provider (round 512×512 PNG for Discord, 72×72 PNG for Pushover, 256×256 PNG + SVG for ntfy and Generic Webhooks) with live previews and direct download buttons inside the Add/Edit Channel modal.
