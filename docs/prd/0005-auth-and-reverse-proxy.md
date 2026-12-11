# PRD 0005: Authentication, External Access & OpenWRT Reverse Proxy Deployment (Epic)

- **Status:** Implemented
- **Author:** @jyeager
- **Created:** 2026-12-01
- **Updated:** 2026-12-11
- **Depends On:**
  - [PRD 0001: Environment Discovery, Inventory & Network Topology](0001-environment-discovery-and-topology.md)
  - [PRD 0004: Syslog Ingestion, Log Explorer & Unified Multi-Channel Alerting](0004-syslog-ingestion-and-alerting.md) *(for optional TLS cert expiry & failed-login alerts)*

## 1. Problem Statement

Homelab and OpenWRT administrators need two very different access experiences at the same time:
1. **Frictionless always-on visibility inside the home network**—for example, a wallboard or browser tab running continuously on a trusted internal machine without session timeouts—while still protecting any configuration changes or router actions behind authentication.
2. **Secure remote access from outside the network** via a custom DNS entry without exposing OpenWRT's built-in LuCI web interface to the public internet or forcing the user to hand-craft complex Nginx/firewall/WebSocket proxy configs from scratch.

`wrtpulse` should deploy a lightweight HTTPS reverse proxy on the primary (WAN-facing) OpenWRT node using a **non-standard WAN port** (leaving LuCI untouched on standard internal LAN ports), enforce **OAuth 2.0 / OIDC authentication** with a strict allowlist for all external traffic and all edit actions, and support an **internal read-only / kiosk dashboard mode** with an optional internal-only break-glass admin fallback when the WAN is down.

## 2. Goals

- Enable external HTTPS access to `wrtpulse` via a user-supplied **DNS hostname** and a **non-standard external port** (default `8443`, e.g., `https://wrtpulse.example.com:8443`) served by **Nginx (`nginx-ssl`) on the primary WAN-facing OpenWRT node**, leaving OpenWRT's **LuCI (`uhttpd`) strictly untouched and internal-only on standard ports `80`/`443`**.
- Provide an **explicit, user-confirmed SSH deployment workflow** (with pre-flight flash/port safety checks and a **manual config/script export fallback**) to install/configure Nginx, free automated **Let's Encrypt** TLS certificates (via ACME DNS-01, or custom PEM upload), optional OpenWRT **Dynamic DNS (`ddns-scripts`)** for free/paid DNS providers (including free DuckDNS / FreeDNS), WebSocket proxying, and the single-port WAN firewall rule on the primary OpenWRT node.
- Implement **zone-aware access control** leveraging PRD 0001's discovered internal VLAN subnets (with per-VLAN trust controls so e.g. Guest/IoT VLANs can be excluded from internal read-only access):
  - **External users (outside trusted internal VLANs):** Must authenticate via **OAuth 2.0 / OIDC** (with an explicit user allowlist) before accessing any page, API, or WebSocket stream.
  - **Internal users (on trusted internal VLANs):** Default to **unauthenticated read-only dashboard mode** (plus an optional **Kiosk Display Mode** with minimal chrome and auto-reconnecting live streams for always-on browsers), while **all edit, write, and sensitive operations require authenticated Admin login**.
- Support **standard OIDC** (Google, Authentik, Authelia, Pocket ID, Keycloak, Microsoft, etc.) and **GitHub OAuth** with PKCE, fail-closed user/group allowlisting, and role assignment (`admin` / `viewer`).
- Provide an optional **internal-only local break-glass Admin login** so an admin on the LAN can still make edits if the WAN or external OAuth provider is unreachable.

## 3. Non-Goals

- Exposing OpenWRT's LuCI interface, SSH port, or `ubus` RPC endpoint to the public WAN (LuCI remains strictly internal on standard ports `80`/`443`).
- Purchasing domains or managing full DNS zone records beyond Dynamic DNS A/AAAA updates for the configured `wrtpulse` hostname (OpenWRT `ddns-scripts` handles keeping the hostname pointed at a dynamic WAN IP).
- Multi-tenant RBAC with complex per-VLAN or per-device permission matrices (two clear roles—`admin` and `viewer`—plus internal read-only mode cover homelab needs cleanly).
- Replacing external reverse proxies (if a user already runs Caddy/Traefik/Nginx on Linux, `wrtpulse` still works behind it by registering that proxy's IP in `trusted_proxies` without deploying Nginx on OpenWRT).

## 4. User Stories

- As a home network admin away from home, I want to open `https://wrtpulse.example.com:8443`, sign in with my Google, GitHub, or self-hosted OIDC account, and inspect my OpenWRT network, logs, and alerts securely.
- As an OpenWRT admin, I want `wrtpulse` to deploy the external reverse proxy on my primary WAN-facing router on a non-standard port while guaranteeing LuCI stays untouched and reachable only internally on ports `80`/`443`.
- As a homelab owner with an always-on wallboard monitor, I want a browser on my trusted LAN VLAN to display the `wrtpulse` dashboard continuously in read-only / kiosk mode without constantly getting logged out, while blocking anyone from changing settings, adding nodes, or modifying rules without authenticating as Admin.
- As a security-conscious user, I want untrusted VLANs (such as my Guest or IoT VLAN) to be treated like external traffic so devices on those VLANs cannot view my dashboard without OAuth login.
- As a network admin troubleshooting an internet outage, I want an optional internal-only local break-glass admin password so I can still edit settings on my LAN even when my WAN—and therefore Google/GitHub OAuth—is offline.

## 5. Functional Requirements

### 5.1 Zone-Aware Access Policy (External vs. Internal VLANs)
1. **Trusted Proxy & Anti-Spoofing Client IP Resolution:**
   - Maintains an explicit `trusted_proxies` IP/CIDR list (automatically seeded with the primary WAN OpenWRT node's LAN IP from PRD 0001 and editable in Settings for external proxies like Caddy/Traefik).
   - `X-Forwarded-For` / `X-Real-IP` headers are honored **only** when the direct TCP remote address belongs to `trusted_proxies` (resolving right-to-left across trusted hops). Any spoofed `X-Forwarded-For` header from an untrusted peer is ignored.
2. **Trusted Internal VLAN Classification:**
   - Automatically imports discovered internal VLAN CIDRs from **PRD 0001** (plus optional user-entered additional internal CIDRs).
   - Allows the admin to **toggle trust per discovered VLAN** (e.g., trust `LAN` and `Management` VLANs for internal read-only access, while marking `Guest` and `IoT` VLANs as untrusted so they require full OAuth login just like external WAN users).
3. **Access Control Enforcement Matrix:**

   | Client Zone | Read-Only UI, `GET` APIs & Live Read Streams | Edit / Mutating Actions (`POST`/`PUT`/`PATCH`/`DELETE`) & Sensitive Config |
   | --- | --- | --- |
   | **External** (WAN / Untrusted VLAN) | **OAuth Required** (`viewer` or `admin` in allowlist) | **OAuth Admin Required** (`admin` role in allowlist) |
   | **Internal** (Trusted Internal VLAN) | **Allowed (Read-Only Dashboard / Kiosk Mode)** — no login required | **Admin Auth Required** (OAuth `admin` OR optional internal-only Break-Glass Local Admin) |

   - Only `/login`, `/auth/*` OAuth endpoints, and a minimal `/api/v1/health` (returning `{"status":"ok"}` with zero host/node/version leakage) are reachable unauthenticated externally.
   - Read-only UI helpers such as log-rule backtest preview (`POST /api/v1/alerts/rules/preview`) require at least `viewer` (or internal read-only), whereas every state-changing endpoint (node CRUD, SSH `sysctl` capability helper, device merge/split/edit/archive/delete, alert rules/channels, GeoIP/OUI download/upload, reverse proxy deployment, settings) strictly requires an authenticated **`admin`** session.

### 5.2 Always-On Internal Read-Only & Kiosk Dashboard Mode
4. **Always-On Read-Only Experience:**
   - On trusted internal VLANs, unauthenticated browsers load the full monitoring dashboard (Overview, Nodes, VLANs, DHCP, Wi-Fi, Topology, Devices, Logs, Alert History) in clean **read-only mode**:
     - Edit, delete, merge, rescan-config, and settings mutation controls show a clear lock/sign-in affordance ("Sign in as Admin to edit") rather than failing cryptically.
     - Read-only WebSocket/SSE live streams (metrics, live logs, on-demand external map/device traffic) stay connected indefinitely with automatic backoff reconnect after container restarts—zero session expiry interruptions.
   - **Kiosk Display Mode:** Optional toggle (or URL parameter `?kiosk=1` / `?kiosk=overview`) hides sidebar chrome, edit buttons, and auth banners for wallboards and always-on dashboard displays.

### 5.3 OAuth 2.0 / OIDC & GitHub Authentication + Break-Glass Admin
5. **OAuth / OIDC Providers:**
   - **Standard OIDC:** Configured via `Issuer URL`, `Client ID`, `Client Secret` (encrypted at rest), optional extra scopes, and automatic `.well-known/openid-configuration` discovery with PKCE (`S256`), `state`, and `nonce`. Works seamlessly with Google, Authentik, Authelia, Pocket ID, Keycloak, and Microsoft Entra ID.
   - **GitHub OAuth:** Configured via `Client ID` and `Client Secret` (encrypted at rest), verifying the user's GitHub login and verified primary email.
   - Displays the exact copyable **OAuth Redirect URI(s)** (`https://<dns>:<port>/auth/callback` and optional internal URL) in the Auth Settings UI.
6. **Fail-Closed User Allowlist & Roles (Least-Privilege Default):**
   - External authentication is **deny-by-default**: authenticating with a configured provider grants access **only** if the user matches an explicit allowlist rule (verified email address, OIDC `sub`, GitHub username, or OIDC group claim) mapped to either **`viewer`** or **`admin`**.
   - Newly added allowlist entries **default to `viewer`** (read-only) with an explicit option to **promote to `admin`** (the first bootstrapped owner entry may be created as `admin` so initial setup cannot lock itself out).
   - Unmatched external logins receive a clean "Access Denied" page without disclosing allowlist details and log an audit entry (which can optionally trigger a PRD 0004 alert).
7. **Session Management & CSRF Protection:**
   - Server-side sessions stored in SQLite (`/data/wrtpulse.db`) with cryptographically random 256-bit tokens, `HttpOnly`, `SameSite=Lax`, and `Secure` cookies (when accessed over HTTPS / trusted HTTPS reverse proxy).
   - Configurable idle and absolute session lifetimes (e.g., 7 days idle / 30 days max), active session list with "Sign Out All Sessions" button, CSRF protection on all mutating endpoints, and login rate limiting.
8. **Optional Internal-Only Local Break-Glass Admin:**
   - Disabled by default; optionally enabled by setting a local admin username and password (hashed with **Argon2id**).
   - **Strictly blocked on external requests** (only accepted when the resolved client IP is on a trusted internal VLAN) so an admin can still log in and edit `wrtpulse` if the WAN or external OAuth provider is down—without ever exposing a password login surface to the public internet.

### 5.4 Primary WAN OpenWRT Node Reverse Proxy Deployment (`nginx-ssl`)
9. **Reverse Proxy Configuration Inputs:**
   - Selects the **primary WAN-facing OpenWRT node** (auto-suggested from PRD 0001's `gateway` node).
   - User provides:
     - **External DNS Hostname** (e.g., `wrtpulse.example.com`)
     - **Non-Standard External HTTPS Port** (default `8443`, configurable `1024–65535`; ports `80` and `443` are explicitly disallowed to protect LuCI)
     - **Upstream `wrtpulse` Address** (LAN IP & HTTP port of the Linux Docker host running `wrtpulse`)
     - **TLS Certificate Provider & Mode:**
       1. **Let's Encrypt (Recommended — Free & Automated via OpenWRT `acme` / `acme.sh` DNS-01):** Issues and auto-renews free trusted TLS certificates directly on the primary WAN OpenWRT node without ever opening port `80` on WAN. Pairs cleanly with supported DNS API providers (`acme-acmesh-dnsapi` — including free options like **DuckDNS** and **FreeDNS**, as well as Cloudflare, Route53, Porkbun, No-IP, etc.), reusing the configured DNS provider token when applicable and offering a Let's Encrypt Staging test toggle to avoid rate limits during initial setup.
       2. **Custom Certificate & Key Upload:** PEM cert/fullchain + private key (e.g., wildcard cert from user's own CA/ACME tooling), pushed securely to `/etc/nginx/ssl/wrtpulse.{crt,key}` with `0600` permissions.
10. **Strict LuCI Preservation & Proxy Behavior:**
    - Never alters OpenWRT's `uhttpd` LuCI configuration or its standard internal ports (`80`/`443`).
    - Pre-flight check inspects the primary OpenWRT node via SSH before making any changes: verifies free flash space (`/overlay`), detects package manager (`opkg` on OpenWRT ≤ 24.10 or `apk` on newer snapshots/25.x), confirms `uhttpd` is bound to `80`/`443` and **not** conflicting with the chosen non-standard port, and checks whether `nginx-ssl` is already installed.
    - Generates a hardened, self-contained Nginx server block (`/etc/nginx/conf.d/wrtpulse.conf`) that:
      - Listens **only** on the configured non-standard HTTPS port (TLS 1.2/1.3, modern ciphers, HTTP/2).
      - Proxies all HTTP and **WebSocket upgrade** traffic (`Upgrade`, `Connection "upgrade"`, extended read timeouts for live metrics/logs/traffic streams) to the upstream Linux Docker `wrtpulse` host.
      - Sets authoritative `X-Forwarded-For $remote_addr`, `X-Real-IP $remote_addr`, `X-Forwarded-Proto https`, and `X-Forwarded-Host $http_host` (preventing external client header injection at the edge!).
    - Adds a single targeted OpenWRT UCI firewall rule (`wrtpulse_proxy_wan`) permitting inbound TCP on the chosen non-standard port from the `wan` zone to the router (`target='ACCEPT'`), without exposing any other ports.
11. **Dynamic DNS (DDNS) Detection, Optional OpenWRT Installation & Verification:**
    - During pre-flight on the primary WAN OpenWRT node, checks whether OpenWRT **`ddns-scripts`** is already installed and whether an existing `/etc/config/ddns` service already updates the configured external DNS hostname.
    - If DDNS is already configured for that hostname, `wrtpulse` surfaces its live status without modifying or duplicating it.
    - If DDNS is not yet configured and the user selects a supported DNS provider (e.g., Cloudflare, DuckDNS, Route53, No-IP, Porkbun, FreeDNS, or custom update URL), `wrtpulse` offers an explicit user-confirmed SSH setup (plus manual UCI config export fallback) to install `ddns-scripts` + the matching provider package (using `opkg` or `apk`) and configure a dedicated `/etc/config/ddns` section for the `wrtpulse` hostname.
    - Periodically verifies that the configured DNS hostname resolves to the gateway's current WAN IP (from PRD 0003) and surfaces a status indicator (with an optional PRD 0004 alert hook if DNS and WAN IP drift out of sync).
12. **Explicit User-Confirmed SSH Deployment, Manual Fallback & Lifecycle:**
    - **Never modifies the OpenWRT node silently:** Displays a clear deployment preview (packages to install if missing—including `nginx-ssl`, optional `acme` / `ddns-scripts`, exact `/etc/nginx/conf.d/wrtpulse.conf`, exact UCI firewall and DDNS rules, and rollback commands) requiring explicit Admin confirmation before executing over SSH.
    - **Manual Export Fallback:** For `ubus`-only gateways or admins who prefer manual changes, provides downloadable/copyable Nginx config, firewall UCI commands, DDNS UCI commands, and uninstall commands.
    - **Verification, Teardown & Cert Monitoring:**
      - Post-deploy health check verifies Nginx is listening on the non-standard port, LuCI is still reachable internally on `80`/`443`, DNS resolves to the current WAN IP, and `https://<dns>:<port>/api/v1/health` responds cleanly.
      - One-click **Disable / Remove Reverse Proxy** cleanly removes `/etc/nginx/conf.d/wrtpulse.conf`, deletes the `wrtpulse_proxy_wan` firewall rule, optionally removes the `wrtpulse`-managed DDNS entry, and reloads Nginx + firewall without disturbing LuCI.
      - Periodically checks the deployed TLS certificate's expiration date, displays days-remaining in Settings, and emits an event to **PRD 0004's Alerting Engine** if the certificate is expiring soon (e.g., `< 14 days`).

## 6. Technical & Architecture Notes

### Middleware & Auth Enforcement (`internal/auth/` & `internal/api/`)
- Central Go HTTP middleware stack applied to every route:
  1. `TrustedProxyMiddleware`: resolves real `ClientIP` from `RemoteAddr` + right-to-left `X-Forwarded-For` *only* if `RemoteAddr` is in `trusted_proxies`.
  2. `ZoneClassifierMiddleware`: tags request context with `ZoneInternal` (if `ClientIP` falls inside a trusted PRD 0001 VLAN CIDR or configured internal CIDR) vs. `ZoneExternal`.
  3. `SessionMiddleware`: validates session cookie against SQLite (with short in-memory cache invalidated on logout/revocation) and attaches `User{ID, Role, Provider, Email}` if present.
  4. `AccessPolicyMiddleware`: enforces the zone matrix (external requires authenticated `viewer` or `admin`; internal allows unauthenticated read-only on safe read endpoints; all mutating/sensitive endpoints require `admin` + CSRF check).
- WebSocket/SSE endpoints enforce the exact same middleware **before** upgrading the connection, and close active external sessions gracefully if revoked.

### Storage Schema Additions (SQLite in `/data/wrtpulse.db`)
- `auth_settings` (trusted proxy CIDRs, per-VLAN internal trust overrides, OAuth provider configs with AES-256-GCM encrypted client secrets, external URL `https://<dns>:<port>`, session TTLs, optional Argon2id break-glass admin hash)
- `auth_allowlist` (`id`, `provider`, `match_type` [`email`|`subject`|`username`|`group`], `match_value`, `role` [`admin`|`viewer`], `created_at`)
- `auth_sessions` (`token_hash`, `user_email`, `user_name`, `provider`, `role`, `created_ip`, `user_agent`, `created_at`, `last_seen_at`, `expires_at`)
- `auth_audit_log` (`id`, `ts`, `event_type` [`login_ok`|`login_denied`|`logout`|`breakglass_login`|`proxy_deploy`|`proxy_remove`], `client_ip`, `zone`, `actor`, `details`)
- `reverse_proxy_config` (`node_id` FK → `nodes.id`, `dns_hostname`, `external_port`, `upstream_url`, `tls_mode` [`letsencrypt_dns01`|`custom`], `acme_staging`, `tls_cert_expires_at`, `ddns_enabled`, `ddns_provider`, `ddns_service_name`, `ddns_config_encrypted`, `deploy_status`, `last_deployed_at`, `last_checked_at`, `last_error`)

### API Surface
- **Authentication & Sessions:**
  - `GET /api/v1/auth/me` (returns current zone `internal`/`external`, authenticated user/role, whether read-only mode is active, and configured login providers—never returns secrets)
  - `GET /auth/login/{provider}`, `GET /auth/callback/{provider}`, `POST /api/v1/auth/logout`
  - `POST /api/v1/auth/breakglass` (strictly internal-zone only; returns `403` on external requests)
  - `GET /api/v1/auth/sessions`, `DELETE /api/v1/auth/sessions` (revoke all)
  - `GET/PUT /api/v1/settings/auth` (Admin only: OAuth provider config, allowlist CRUD, per-VLAN trust toggles, trusted proxies, break-glass admin toggle)
  - `GET /api/v1/auth/audit` (Admin only: recent auth & proxy deployment audit log)
- **OpenWRT Reverse Proxy & DDNS Deployment:**
  - `GET/PUT /api/v1/reverse-proxy/config` (Admin only: target primary WAN node, DNS hostname, non-standard port [default `8443`], upstream URL, TLS mode, optional DDNS provider config)
  - `POST /api/v1/reverse-proxy/preflight` (Admin only: read-only SSH check of flash space, package manager, port availability, LuCI safety, and existing `ddns-scripts` / DDNS service status)
  - `GET /api/v1/reverse-proxy/preview` (Admin only: renders exact Nginx config, UCI firewall + DDNS commands, and manual export bundle)
  - `POST /api/v1/reverse-proxy/deploy` (Admin only: explicit user-confirmed SSH deployment of Nginx + firewall + optional DDNS, plus post-deploy verification)
  - `POST /api/v1/reverse-proxy/remove` (Admin only: cleanly removes Nginx vhost, WAN firewall rule, and optionally `wrtpulse`-managed DDNS entry)
  - `POST /api/v1/reverse-proxy/verify` (Admin only: tests DNS-to-WAN-IP match, external HTTPS URL reachability, and TLS cert expiry)

### Security & Hardening Notes
- **Never trust client headers blindly:** OpenWRT Nginx sets `proxy_set_header X-Forwarded-For $remote_addr;` (replacing—not appending—any spoofed header sent by an external caller), and `wrtpulse` validates `RemoteAddr ∈ trusted_proxies`.
- **No external password brute-force surface:** Break-glass local login returns `403 Forbidden` for any external request; OAuth handles all external authentication.
- **Port safety:** Hard-block `80` and `443` in backend validation for `external_port` so the reverse proxy deployment can never collide with or expose LuCI.
- **First-Time Bootstrap Safety:** Before any OAuth provider or break-glass admin is configured, `wrtpulse` allows initial setup **only from trusted internal LAN IPs** (blocking external requests completely until OAuth + allowlist are configured).

## 7. Epic Breakdown (Suggested Delivery Milestones)

1. **Milestone 1 — Trusted Proxy, Zone Classifier & Access Middleware:** `trusted_proxies` IP resolution (anti-spoofing), PRD 0001 per-VLAN trust classification, session store, CSRF protection, read-only internal enforcement, and external deny-by-default gating.
2. **Milestone 2 — OIDC & GitHub OAuth + Allowlist + Internal Break-Glass Login:** OIDC discovery + PKCE, GitHub OAuth, fail-closed allowlist & `admin`/`viewer` roles, Argon2id internal-only break-glass admin, `/login` UI, and auth audit log.
3. **Milestone 3 — Internal Read-Only UX & Kiosk Display Mode:** Read-only UI polish (sign-in-to-edit prompts, locked mutation controls), `?kiosk=1` wallboard view mode, and resilient auto-reconnecting live streams.
4. **Milestone 4 — OpenWRT Reverse Proxy, Let's Encrypt & DDNS Generator, Pre-Flight & SSH Deployer:** Pre-flight SSH safety checks (flash, `opkg`/`apk`, LuCI `80`/`443` safety, existing DDNS/ACME detection), Nginx (`nginx-ssl`) WebSocket proxy template, UCI single-port WAN firewall rule, free **Let's Encrypt** ACME DNS-01 (`acme` / `acme-acmesh-dnsapi`) + custom PEM upload, optional `ddns-scripts` + provider setup, explicit user-confirmed SSH deploy/remove, and manual config export fallback.
5. **Milestone 5 — Auth & Reverse Proxy Settings UI + Cert Expiry Monitoring:** Setup wizard for DNS/port/TLS/OAuth redirect URI, deployment preview & verification status, and TLS certificate expiry alerts wired into PRD 0004.

## 8. Acceptance Criteria

- [x] Requests from outside trusted internal VLANs (including through the WAN reverse proxy) are denied access to all dashboard routes, APIs, and WebSockets until authenticated via a configured OIDC or GitHub OAuth account matching the explicit allowlist (with new allowlist entries defaulting to `viewer` and promotable to `admin`).
- [x] Spoofing `X-Forwarded-For` from an untrusted source cannot bypass external OAuth enforcement.
- [x] Requests from trusted internal VLANs (excluding any VLAN explicitly marked untrusted, e.g., Guest/IoT) load the full dashboard in always-on read-only mode (and optional Kiosk mode) without login, while every edit/write/sensitive endpoint requires authenticated Admin login.
- [x] An optional local break-glass Admin password works **only** from trusted internal VLANs (rejected externally with `403`) so edits remain possible if the WAN/OAuth provider is offline.
- [x] The OpenWRT reverse proxy workflow pre-flight checks the primary WAN node (including existing `ddns-scripts` status), defaults to port `8443` while rejecting `80`/`443`, deploys `nginx-ssl` + WebSocket proxying + a single-port WAN firewall rule + optional provider DDNS setup only after explicit Admin confirmation (with a manual export fallback), and leaves LuCI completely untouched and accessible internally on ports `80`/`443`.
- [x] WebSocket/SSE live streams (metrics, live logs, device live traffic, external connections map) function reliably through the OpenWRT Nginx reverse proxy over HTTPS.
- [x] Removing the reverse proxy cleanly deletes the `wrtpulse` Nginx config and WAN firewall rule (and optionally any `wrtpulse`-managed DDNS entry) without disrupting LuCI.
- [x] TLS certificate expiration and DNS-to-WAN-IP alignment are monitored and surfaced in Settings (with alert hooks into PRD 0004).
- [x] Unit tests cover anti-spoofing `X-Forwarded-For` parsing, internal vs. external VLAN zone classification, OAuth allowlist (`viewer` default + `admin` promotion), internal-only break-glass rejection externally, Nginx/UCI firewall/DDNS config template generation, and port `80`/`443` safety validation.

## 9. Open Questions

*All initial open questions resolved:*
- **TLS & Dynamic DNS:** Supports **Let's Encrypt (free, automated via ACME DNS-01)** as the primary free TLS option alongside **custom cert/key upload**, plus checking for and optionally installing/configuring OpenWRT **`ddns-scripts`** (including free providers like DuckDNS/FreeDNS and paid/domain providers like Cloudflare/Route53/Porkbun/No-IP) for the configured DNS hostname.
- **External Allowlist Default Role:** Defaults to **`viewer`** (read-only) with an explicit option to promote to **`admin`**.
- **Default Non-Standard External Port:** `8443` (user-configurable `1024–65535`; `80`/`443` hard-blocked).

## 10. Implementation Notes & Refinements

- **OpenWRT `nginx-ssl` Compatibility:** Automatically sets `nginx.global.uci_enable='0'`, creates a minimal `/etc/nginx/nginx.conf` if absent, and emits modern `http2 on;` syntax.
- **Foreground ACME DNS-01 Issuance:** Invokes `acme.sh` directly in the foreground with explicit `--server letsencrypt` / `--server letsencrypt_test` and symlinks issued certs to `/etc/nginx/ssl/wrtpulse.{crt,key}` with live streaming incremental step progress (`DeployProgressPanel`).
- **Signed-In Identity & Break-Glass UX:** Displays signed-in identity, role, provider, and zone in the top bar and sidebar footer, with confirm-password and show/hide eye toggles for local break-glass Admin setup.
