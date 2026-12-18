# PRD 0015: LAN-Only OpenWRT Nginx Manager & External Nginx UI Link

- **Status:** Implemented
- **Author:** wrtpulse
- **Created:** 2026-12-18
- **Dependencies:** PRD 0001 (OpenWRT Node Discovery), PRD 0005 (Zone-Based Auth & Reverse Proxy)

## 1. Overview & Goals

Managing OpenWRT reverse proxy sites (`/etc/nginx/conf.d/*.conf`) shouldn't require SSHing in for everyday changes, nor should it expose nginx administration to the public internet.

PRD 0015 adds a **strictly internal LAN-only** **OpenWRT Nginx Manager** (`/nginx`) with an optional quick-launch link to an external 3rd-party instance such as [`0xJacky/nginx-ui`](https://github.com/0xJacky/nginx-ui):
1. **Strict LAN-Only Enforcement:** New `RequireInternal` / `RequireInternalAdmin` HTTP middlewares reject any non-internal request (`zone !== 'internal'`) with `403 Forbidden`, and the **Nginx** sidebar entry is hidden when accessed externally. Mutating actions additionally require Admin authentication.
2. **Simplified Built-In OpenWRT Nginx Manager (`/nginx`):**
   - Inspects `nginx` install/running status, version, stream support (`nginx-mod-stream` + `/etc/nginx/stream.d` include), syslog forwarding status (`error_log syslog:`), `/etc/nginx/conf.d/*.conf` and `/etc/nginx/stream.d/*.conf` sites (plus `*.conf.disabled`), and recent `/var/log/nginx/error.log` entries over `wrtpulse`'s existing SSH connection.
   - **One-Click Installers:** If `nginx` is not installed on the selected router, `/nginx` presents an **Install Nginx** card (`nginx-ssl` via `apk`/`opkg` with syslog forwarding enabled by default). When adding a stream site, if `nginx-mod-stream` or `/etc/nginx/stream.d` is missing, the wizard offers one-click **Install Stream Support**.
   - **Syslog Forwarding Toggle:** Toggle nginx `error_log syslog:server=unix:/dev/log,tag=nginx warn;` on or off directly from `/nginx` (enabled by default when installing nginx or deploying the reverse proxy template) so warnings/errors flow into the **Syslog** review tab automatically.
   - **Add Nginx Site** wizard requiring a config filename (saved to `/etc/nginx/conf.d/<name>.conf` or `/etc/nginx/stream.d/<name>.conf`), supporting both:
     - **HTTP / HTTPS Reverse Proxy** (`server_name`, listen port, `proxy_pass`, optional SSL cert/key paths).
     - **Game Stream / L4 Proxy (TCP / UDP)** (individual `server { ... }` blocks in `/etc/nginx/stream.d/`) with a **Game / Stream Preset** selector covering **Custom TCP / UDP**, **Moonlight / Sunshine**, **Minecraft (Java & Bedrock)**, **Factorio**, **Astroneer**, **Valheim**, **Terraria**, **Satisfactory**, and **Palworld**. Presets that support custom public ports expose a **Public Port** (or **Public Port (base)** for multi-port presets) override that maps the chosen public port(s) to the game's default internal port(s).
   - **Raw Config Editor**, **Enable/Disable** toggle (`.conf` ↔ `.conf.disabled`), **Delete**, **Test Config (`nginx -t`)**, and **Reload**.
   - Every write/toggle/delete automatically backs up the previous file, validates with `nginx -t`, **rolls back immediately if validation fails**, and reloads nginx only on success.
3. **Optional 3rd-Party Nginx UI Link:** Configurable `external_ui_url` and `external_ui_label` (persisted in `nginx_manager_settings`, Migration v20) surfaced as a quick-launch **"Open {label} ↗"** button on `/nginx` when accessed from the internal LAN.

## 2. REST API (All LAN-Only)

- `GET /api/v1/nginx/status?node_id=...` (`RequireInternal`)
- `GET /api/v1/nginx/site?node_id=...&scope=...&name=...` (`RequireInternal`)
- `PUT /api/v1/nginx/site` (`RequireInternalAdmin`)
- `POST /api/v1/nginx/site/toggle` (`RequireInternalAdmin`)
- `DELETE /api/v1/nginx/site?node_id=...&scope=...&name=...` (`RequireInternalAdmin`)
- `POST /api/v1/nginx/reload` (`RequireInternalAdmin`)
- `POST /api/v1/nginx/install` (`RequireInternalAdmin`)
- `POST /api/v1/nginx/syslog` (`RequireInternalAdmin`)
- `POST /api/v1/nginx/stream/install` (`RequireInternalAdmin`)
- `PUT /api/v1/nginx/settings` (`RequireInternalAdmin`)

## 3. Verification Criteria

- [x] `ValidateSiteFilename` rejects path traversal and non-`.conf` filenames; `ResolveSiteDir` restricts scopes to `conf.d` and `stream.d`.
- [x] `ParseSiteSummary` extracts `server_name`, `listen`, `proxy_pass`, `kind` (`http`/`stream`), `scope`, and TLS status accurately.
- [x] `RequireInternal` / `RequireInternalAdmin` enforce LAN-only access on all `/api/v1/nginx/*` routes.
- [x] `/nginx` hides from sidebar externally and supports site CRUD, `nginx -t` validation with auto-rollback, one-click `nginx-ssl` and `nginx-mod-stream` installers, syslog forwarding toggle (enabled by default), required config filename, game/stream presets with public port overrides, error log tailing, and external 3rd-party Nginx UI link configuration.
