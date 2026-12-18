# PRD 0013: Scheduled & On-Demand WAN Speed Tests

- **Status:** Implemented
- **Author:** wrtpulse
- **Created:** 2026-12-18
- **Dependencies:** PRD 0003 (System Metrics & Overview Dashboard)

## 1. Overview & Goals

Distinguishing ISP throttling or slowdowns from normal LAN congestion requires periodic and on-demand WAN throughput benchmarks plotted over time.

PRD 0013 adds a zero-dependency native Go **WAN Speed Test** suite (`/speedtest`) and a configurable **WAN Speed Test** Overview dashboard widget (`wan_speedtest`):
1. **Native Go Speed Test Engine:** Runs multi-stream HTTP/TLS download (`4 × 10 MB`), adaptive chunked upload (`512 KB` chunks across 2 streams over a 5s window), and kept-alive RTT latency/jitter probes against Cloudflare's global edge (`speed.cloudflare.com`), recording the edge colo (`CF-RAY`) with zero third-party CLI dependencies in Docker/Linux.
2. **On-Demand & Configurable Schedule:** Admins can run an immediate benchmark from either `/speedtest` or the Overview dashboard tile, or enable an automatic periodic schedule (`1h`, `3h`, `6h`, `12h`, or `24h`, persisted in `app_settings`).
3. **90-Day History & Dashboard Widget:** Persists results in `wan_speed_tests` (Migration v16, 90-day retention) with throughput and latency/jitter time-series charts, summary averages/peaks, and a compact **WAN Speed Test** tile on the Overview dashboard.

## 2. Data Model (Migration v16)

### `wan_speed_tests` (90-Day Retention)
- `id INTEGER PRIMARY KEY AUTOINCREMENT`
- `tested_at TEXT NOT NULL` (RFC 3339 UTC, indexed)
- `trigger` (`"manual"` or `"scheduled"`)
- `download_mbps`, `upload_mbps`, `ping_ms`, `jitter_ms`
- `server_name`, `status` (`"ok"` / `"error"`), `error_message`, `duration_ms`

## 3. REST API

- `GET /api/v1/speedtest/history?range=7d` (Read) — Returns `latest`, `summary`, `history`, `running`, and `schedule` (`enabled`, `interval_hours`, `next_run_at`).
- `POST /api/v1/speedtest/run` (Admin) — Executes an immediate WAN speed test (returns `409 Conflict` if one is already running).
- `PUT /api/v1/speedtest/schedule` (Admin) — Updates `{ enabled, interval_hours }`.

## 4. Verification Criteria

- [x] Migration v16 creates `wan_speed_tests` cleanly.
- [x] `TestRunSpeedTestAndSchedule` verifies multi-stream download/upload/ping measurement, colo detection, persistence, and schedule updates against a local mock server.
- [x] `/speedtest` and the Overview **WAN Speed Test** dashboard tile render cleanly and support one-click **Run Now** and schedule configuration.
