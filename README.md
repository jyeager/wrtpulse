# wrtpulse

Self-hosted OpenWRT network monitoring dashboard, topology visualizer, syslog explorer, and multi-channel alerting web application running in a **single Linux Docker container**.

## Key Features

- **Environment Discovery & 3-Level Topology (`PRD 0001`):** Auto-discovers OpenWRT nodes, DSA VLANs, DHCP servers/pools, wireless networks, and inter-node links (FDB/LLDP/mesh) with unmanaged/"dumb" infrastructure devices and drag-and-drop layout persistence.
- **Connected Devices & WAN Path (`PRD 0002`):** Multi-MAC/IP device tracking, offline MAC OUI lookup, on-demand live traffic, and full device-to-WAN path highlighting (including intermediate unmanaged devices).
- **System Metrics, Telemetry & External Connections Map (`PRD 0003`):** Unified synced 12h WAN Throughput & External Latency charts with `24h | 12h | 6h | 1h` zoom presets, per-node CPU/RAM/interface metrics, and an offline Natural Earth vector World Map with local `.mmdb` GeoIP.
- **Syslog Explorer & Unified Alerting (`PRD 0004`):** Optional direct UDP/TCP listener + external Linux SSH log tailing, SQLite FTS5 search, query-to-rule builder, and Discord/Pushover/ntfy/Webhook notifications with provider-specific downloadable channel icons.
- **Zero-Trust Auth & OpenWRT Reverse Proxy (`PRD 0005`):** OIDC & GitHub OAuth allowlists, internal-only Argon2id Break-Glass Admin, Kiosk mode, and guided OpenWRT `nginx-ssl` + Let's Encrypt + DDNS deployment.
- **Isolated Docker Secret Keys & Portable Backup/Restore (`PRD 0006`):** Master AES-256-GCM key isolated from SQLite via Docker secrets, encrypted portable `.wrtpulse-backup.enc` export, and dry-run cross-key host migration.
- **Turnkey Linux Installer & GitHub Updater (`PRD 0007`):** Restore-first Docker installer, `systemd` boot auto-start, and one-command GitHub updates with pre-update snapshots and automatic rollback.
- **Per-Device Historical Bandwidth & `nlbwmon` (`PRD 0008`):** Router-native `nlbwmon` integration with one-click OpenWRT install, automatic fallback, and unified historical + live per-device traffic graphs.
- **Interactive Traffic Analysis Explorer (`PRD 0009`):** Brush-to-zoom time-window traffic explorer (`/traffic`) with 7 cross-filterable breakdowns (Devices, Destinations, Organizations/ASN, VLANs, Apps & Ports, Countries, Wi-Fi/Wired).
- **Wi-Fi Health, RF Spectrum, Joint Channel Optimizer & 802.11r Roaming (`PRD 0010`):** 60s RF survey telemetry, interactive 2.4/5 GHz neighbor spectrum graph, Own-AP RF Visibility matrix, joint whole-network 2.4/5 GHz channel optimizer (with 802.11s mesh lockstep), per-SSID one-click 802.11r/k/v roaming setup, `hostapd`-verified `802.11r FT` roam log, and customizable Wi-Fi Airtime dashboard tile.
- **DNS Query Visibility & Connection Map Enrichment (`PRD 0011`):** Real-time `dnsmasq` query/outcome analytics (`/dns`), one-click OpenWRT `logqueries` setup, top queried/blocked domains, client lookup volume, cache hit rate, Top DNS Domains dashboard tile, and forward DNS domain enrichment on the Live Connections Map.
- **OpenWRT Firmware Update Tracker & Alerting (`PRD 0012`):** Periodic + on-demand comparison against official OpenWRT stable releases with Firmware Selector links on `/nodes` and the Overview Node Health tile, plus built-in multi-channel firmware update alerts.
- **Scheduled & On-Demand WAN Speed Tests (`PRD 0013`):** Zero-dependency native Go multi-stream WAN download/upload/ping/jitter benchmarks (`/speedtest`), configurable periodic schedule, 90-day history charts, and a customizable WAN Speed Test dashboard widget.
- **Watched Devices & Offline Alerting (`PRD 0014`):** Mark critical hosts directly on `/devices` or in the Device Drawer, get smart watch suggestions for servers/hubs/wired devices, monitor live status in the Watched Devices dashboard tile, and receive automatic offline/recovery alerts.
- **LAN-Only OpenWRT Nginx Manager (`PRD 0015`):** Manage `/etc/nginx/conf.d/*` reverse proxy sites over SSH with `nginx -t` validation & auto-rollback, view recent error logs, and link out to an external 3rd-party UI like `0xJacky/nginx-ui` — strictly restricted to the internal network.

## Quick Install (Linux Docker)

### Option 1: Clone & Run (Recommended)
```bash
git clone https://github.com/jyeager/wrtpulse.git /opt/wrtpulse
cd /opt/wrtpulse
./deploy/install.sh
```

### Option 2: Standalone Bootstrap Script
Download and run `deploy/install.sh` directly — it will prompt for an install directory (default `/opt/wrtpulse`) and clone the repository automatically:

```bash
curl -fsSL https://raw.githubusercontent.com/jyeager/wrtpulse/main/deploy/install.sh -o /tmp/wrtpulse-install.sh
bash /tmp/wrtpulse-install.sh
```

The installer will:
1. Check `git`, `docker`, and `docker compose` (offering to install Docker Engine if absent).
2. **Ask for an optional restore file first** (`.wrtpulse-backup.enc` or `.db` snapshot) and automatically skip setup prompts already answered by your backup.
3. Ask for or generate a 256-bit **Master Encryption Key** stored as an isolated Docker secret (`deploy/secrets/wrtpulse_master_key`, mode `0600`).
4. Configure host port, timezone, and optional syslog/proxy settings in `deploy/.env`.
5. Restore any provided backup before starting the web server, build & start the container, verify `/api/v1/health`, and optionally install & enable `wrtpulse.service` (`systemd`) to **start automatically on machine boot**.

## Updating from GitHub

- **From the Web UI (One-Click):** Open **Settings → Backup & Restore → Version & GitHub Updates**, click **Check for Updates**, and click **Update Now** (automatically wired via `wrtpulse-updater.path` on `systemd` hosts installed with `deploy/install.sh` — without exposing `/var/run/docker.sock` to the container).
- **From the Linux Host CLI:**

```bash
wrtpulse-update
# or directly:
/opt/wrtpulse/deploy/update.sh
```

The updater automatically:
1. Fetches the latest commits from GitHub (`main` by default, or pass `--ref <tag|branch>`).
2. Creates a pre-update SQLite safety snapshot (`VACUUM INTO`) in `/data/backups/`.
3. Rebuilds and restarts the container without touching `/data` or your Docker secret key.
4. Verifies `/api/v1/health` — and **automatically rolls back** to the previous commit if anything fails.

## Documentation

- **[Architecture Plan](docs/architecture.md)**
- **[PRDs (`0001`–`0015`)](docs/prd/README.md)**

## License

MIT License — see [LICENSE](LICENSE).
