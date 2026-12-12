# PRD 0001: Environment Discovery, Inventory & Network Topology (Epic)

- **Status:** Implemented
- **Author:** @jyeager
- **Created:** 2026-11-30
- **Updated:** 2026-12-11

## 1. Problem Statement

Home and homelab networks built on OpenWRT rarely consist of a single router—they commonly include a primary gateway router, multiple dumb APs or mesh nodes, VLAN segmentation (e.g., LAN, IoT, Guest, Management), one or more DHCP servers (OpenWRT `dnsmasq`/`odhcpd` or external servers like Pi-hole/AdGuard Home), and multiple wireless SSIDs spread across bands and radios.

Before `wrtpulse` can meaningfully monitor health, correlate syslog events, collect targeted telemetry, or trigger intelligent alerts, it needs an accurate, persistent, and reusable model of the network environment. Entering every node, VLAN, DHCP server, SSID, and inter-node link by hand is tedious and quickly goes stale. Users should be able to provide minimal connection details for their OpenWRT nodes and have `wrtpulse` automatically discover, persist, and immediately reload this environment metadata on startup so both the UI and all future epics can build directly on top of it.

## 2. Goals

- Allow users to register OpenWRT nodes via the **Web UI** and/or an **optional seed config file** in the mounted Docker volume, with minimal required inputs.
- Automatically collect comprehensive read-only environment metadata upon registration across five core domains: **OpenWRT nodes**, **VLAN setups**, **DHCP servers & pools**, **wireless (Wi-Fi) networks**, and **inter-node connections (topology)**.
- Detect **DHCP servers on the network**—both OpenWRT-hosted (`dnsmasq`/`odhcpd`) DHCP/DHCPv6 services and external or unexpected (potentially rogue) DHCP servers observed per subnet/VLAN.
- Support both **SSH** and **`ubus` JSON-RPC (HTTP/HTTPS)** as selectable per-node transports, requiring **zero mandatory extra packages** on OpenWRT routers.
- Infer connections between OpenWRT nodes automatically using multiple network signals (LLDP, bridge FDB/MAC tables, wireless backhaul/mesh/WDS, ARP/routing) while letting users manually confirm, edit, or add links—and optionally add non-OpenWRT **"dumb" / unmanaged infrastructure devices** (e.g., unmanaged switches, ISP modems/ONTs, MoCA adapters, external servers) that stay **hidden by default** on the topology graph and can be toggled on for a complete physical topology view.
- Persist the complete environment metadata (nodes, VLANs, DHCP, Wi-Fi, and topology) in a clean, easily loadable schema in the mounted Linux Docker volume so `wrtpulse` **hydrates instantly on startup** and exposes stable IDs and query interfaces for **future epics** (syslog correlation, telemetry polling, client tracking, and alerting).
- Support **on-demand rescans** and **optional periodic drift refresh** to keep environment metadata accurate over time.

## 3. Non-Goals

- Silent or automatic modification of OpenWRT router configuration (all discovery is strictly read-only by default; any optional telemetry prerequisite tweak such as enabling `nf_conntrack_acct` requires explicit user confirmation).
- Real-time bandwidth telemetry, continuous client lease tracking, syslog stream ingestion, or alerting rules (covered in subsequent epics that consume the environment metadata stored by this epic).
- Full discovery of arbitrary non-OpenWRT L2/L3 managed switches or every endpoint client device on the network (external DHCP servers and unmanaged intermediate hops are recorded as environment metadata/links, not full managed node inventory).
- Automatic subnet-wide blind scanning / brute-forcing to discover unknown routers without user-provided node entries.

## 4. User Stories

- As a home network admin, I want to enter a router's IP address and SSH or LuCI/`ubus` credentials once and immediately see its model, OpenWRT version, VLANs, DHCP setup, and Wi-Fi networks populated automatically.
- As a homelab admin, I want `wrtpulse` to detect which DHCP servers are active on my network (whether running on OpenWRT or on an external host like Pi-hole) and highlight unexpected or conflicting DHCP servers on a VLAN.
- As a multi-AP OpenWRT user, I want `wrtpulse` to detect how my main router and APs are connected (wired trunk ports, VLANs carried, or wireless backhaul/mesh) and let me tweak or add links when an unmanaged switch sits in between.
- As a Docker self-hoster, I want the discovered environment metadata to survive container restarts and load instantly on startup so my dashboard—and future monitoring collectors—can use it immediately without waiting for every router to respond.
- As an infrastructure-as-code user, I want to optionally seed my initial OpenWRT nodes from a YAML file in the mounted `/data` volume while still managing and refreshing them through the web UI.
- As a network admin, I want to trigger a manual rescan after changing a VLAN, DHCP pool, or SSID on a router—or enable periodic background checks—so `wrtpulse` stays in sync and highlights what changed.

## 5. Functional Requirements

### 5.1 Node Registration & Seed Configuration
1. **Web UI Node Management:**
   - Users can add, edit, test-connect, rescan, and remove OpenWRT nodes from the web dashboard.
   - Minimum required inputs per node: host/IP, transport (`ssh` or `ubus`), port (sensible defaults: `22` for SSH, `80`/`443` for `ubus`), and credentials (SSH key or password; `ubus` username/password).
   - Optional user-supplied metadata: custom display name, role override (`gateway`, `ap`, `mesh`, `switch`, `other`), tags, and notes.
   - Adding a node immediately triggers an asynchronous discovery job and displays real-time progress, collected summary, and any partial-collection warnings.
2. **Optional Seed Config File:**
   - On startup, if a seed file (e.g., `/data/nodes.yaml` or path configured via `WRTPULSE_SEED_FILE`) exists, `wrtpulse` imports any nodes not already present in storage (idempotent merge by stable node key/host) without overwriting existing discovered state or manual UI edits.
   - Supports environment variable substitution in the seed file (e.g., `${ROUTER_SSH_PASS}`) so secrets do not need to be stored inline.

### 5.2 Per-Node Selectable Transports
3. **SSH Transport (`ssh`):**
   - Supports Ed25519/RSA/ECDSA private keys (uploaded or mounted path) and password authentication against OpenWRT Dropbear or OpenSSH.
   - Executes strictly read-only commands (`ubus call`, `uci show`, `ip -j`, `bridge`, `iw`/`iwinfo`, and `lldpctl` if installed).
4. **`ubus` JSON-RPC Transport (`ubus`):**
   - Connects to OpenWRT `uhttpd` `/ubus` endpoint over HTTP or HTTPS using `session.login`.
   - Uses standard read-only `ubus` RPC namespaces (`system`, `network.interface`, `network.device`, `network.wireless`, `uci`, `luci-rpc` where permitted).
   - Gracefully degrades when certain L2 details (e.g., `bridge fdb`, `bridge vlan`, `lldpctl`) are unavailable via default `rpcd` ACLs, recording clear capability warnings per node so the user knows what could not be collected and why.

### 5.3 Automatic Environment Data Collection
5. **OpenWRT Node Inventory & Telemetry Capabilities:**
   - Collects: hostname, device model & board name, target/architecture, OpenWRT release/version & revision, kernel version, management IP(s), all interface MAC addresses, uptime, inferred role (e.g., presence of active WAN + DHCP server suggests `gateway`, bridge-only + AP radios suggests `ap`), reachability state, and `last_discovered_at`.
   - Also inspects read-only telemetry capability flags on gateway/router nodes—specifically kernel conntrack accounting (`net.netfilter.nf_conntrack_acct`) and OpenWRT firewall flow offloading (`firewall.@defaults[0].flow_offloading`)—storing them in `node_facts` so downstream epics know what live counters are available.
   - **Optional User-Confirmed Capability Helper (SSH only):** For SSH-connected nodes where `net.netfilter.nf_conntrack_acct` is disabled (`0`), provides an explicit, user-triggered action (never run silently) to enable it via `sysctl -w net.netfilter.nf_conntrack_acct=1` with an optional checkbox to persist across reboots (`/etc/sysctl.d/99-wrtpulse.conf`), showing the exact commands before execution and offering a copyable manual CLI fallback for `ubus`-only or restricted-user nodes.
6. **VLAN Setups:**
   - Collects: bridge definitions (`br-lan`, DSA bridges, legacy `swconfig` where present), VLAN IDs (`1–4094`), VLAN labels/interfaces (e.g., `br-lan.10`, `eth0.20`), per-port tagged/untagged/PVID memberships, L3 interface bindings, IPv4/IPv6 subnets/CIDRs, gateway addresses, firewall zone mapping (if readable), and associated DHCP service bindings.
   - Builds a cross-node VLAN view showing which VLAN IDs exist across which OpenWRT nodes and flagging mismatches (e.g., VLAN ID present on main router but missing on an AP trunk).
7. **DHCP Servers & Network DHCP Detection:**
   - **OpenWRT-Hosted DHCP Services:** Inspects `uci show dhcp` / `ubus` DHCP configuration (`dnsmasq`, `odhcpd`) on every node to collect enabled/ignored state per interface/VLAN, IPv4 address pool (`start`/`limit`), lease duration, DHCPv6/RA mode (`server`, `relay`, `hybrid`, `disabled`), configured DNS/gateway options, DHCP relay targets, and static reservation counts.
   - **External & Network DHCP Server Detection:** Detects DHCP servers operating on the network beyond OpenWRT's local configs using available signals:
     - Upstream/observed DHCP server IPs recorded on OpenWRT DHCP client interfaces (`network.interface dump` -> `data.dhcpserver`), e.g., identifying an external DHCP server serving management/AP nodes or an ISP gateway on WAN.
     - Configured DHCP relay targets (`dhcp_relay` / `odhcpd` relay destinations) pointing to external DHCP servers.
     - Optional non-intrusive DHCP discovery probe (`DHCPDISCOVER` without requesting/consuming a lease, configurable per interface or when running with appropriate Docker network access) to identify active DHCPv4 responders (server IP, MAC, offered subnet/gateway/DNS) on reachable VLANs/subnets.
   - **Classification & Conflict Awareness:** Records each detected DHCP server with source type (`openwrt_managed`, `external_observed`, `relay_target`, `probed`), bound VLAN/subnet, server IP/MAC, and an editable `expected` / `authoritative` flag so `wrtpulse` (and future alerting epics) can flag multiple/conflicting or unexpected (rogue) DHCP servers on the same VLAN/subnet.
8. **Wireless Networks (Wi-Fi):**
   - Collects per-node physical radios (`radio0`, `radio1`, etc.): band (`2.4 GHz`, `5 GHz`, `6 GHz`), hardware mode (`802.11ax/ac/n/...`), channel, channel width, TX power, country code, and enabled/disabled state.
   - Collects virtual wireless interfaces (VIFs): SSID, BSSID (MAC), operating mode (`ap`, `sta`, `mesh`, `wds`), encryption/auth mode, hidden flag, disabled flag, bound OpenWRT network/VLAN, and roaming/mesh attributes (`802.11r`/`k`/`v`, `802.11s` mesh ID).
   - Builds a cross-node SSID view grouping shared SSIDs across APs/radios and showing their VLAN bindings.
9. **Inter-Node Connections (Topology Inference, VLAN Tagging, Mesh Paths & Manual Overrides):**
   - Automatically infers directed/undirected links between registered OpenWRT nodes using layered signals with explicit provenance and confidence:
     - **High confidence:** LLDP/CDP neighbor tables (when `lldpd` is present on a node) and **wireless mesh / backhaul matching** (`802.11s` mesh peer tables via `iw dev <mesh_if> station dump`, `batman-adv` neighbors via `batctl` if installed, or `sta`/`wds` BSSID-to-AP correlation).
     - **Medium confidence:** Bridge FDB (`bridge fdb show`) MAC-to-port correlation (matching known MACs of Node B appearing on a specific bridge/DSA port of Node A) and L3 routing/default-gateway + ARP/NDP neighbor correlation.
     - **Indirect / intermediate-device detection:** When multiple registered nodes are observed behind the same physical port on another node—or when a link traverses non-OpenWRT transport gear such as a **MoCA adapter pair**, Powerline bridge, or unmanaged switch—marks the connection as inferred via an intermediate hop rather than falsely claiming direct point-to-point Ethernet cabling.
   - **Supported VLANs on Every Connection:** Every topology link explicitly tracks and displays the **VLANs it supports/carries** (automatically derived from DSA `bridge vlan show` tagged/untagged port memberships and bridged wireless/mesh interfaces, and editable manually—e.g., `VLAN 10 (U), 20 (T), 30 (T)` or chip badges on the topology edge, plus an optional Topology **VLAN Highlight** filter to illuminate all links carrying a specific VLAN).
   - **Mesh Links as Valid Gateway Paths:** Wireless mesh links (`802.11s`, `batman-adv`, WDS, or wireless backhaul) are first-class topology edges carrying their bridged VLANs and representing **valid primary or alternate/failover paths to the gateway** (including multi-hop mesh chains and nodes that have both a wired/MoCA uplink and a mesh backup path).
   - Records link attributes where known: source/target endpoint (OpenWRT node or unmanaged/dumb device), source/target port or radio/mesh interface, link medium (`wired`, `moca`, `powerline`, `fiber`, `wireless_mesh`, `wireless_backhaul`, `inferred_l3`, `indirect`), supported/carried VLANs (with tagged/untagged/PVID markers where known), link speed/duplex, path role (`primary` / `backup` / `mesh_peer`), confidence level (`high`, `medium`, `low`, `manual`), and raw evidence summary.
   - **Manual Overrides in UI:** Users can confirm an inferred link, edit link attributes (ports, medium, supported VLANs, label), add a manual link (including wiring through one or more user-added unmanaged/dumb devices), or hide/reject a false-positive inferred link. Manual confirmations, edits, additions, and rejections must be preserved across future rescans.
10. **Unmanaged / "Dumb" Topology Devices (Hidden by Default, Toggleable for Full View):**
    - Allows users to manually add non-OpenWRT, non-polled infrastructure devices directly into the topology (via Web UI or optional seed YAML) so the full physical network can be accurately modeled—not just switches, including **MoCA adapters**, Powerline adapters, ISP fiber ONTs/modems, media converters, PoE injectors/switches, unmanaged switches, patch panels, or external DHCP/DNS servers.
    - **Supported Metadata per Dumb Device:**
      - Required: `name` (display label, e.g., *"Office MoCA 2.5 Adapter"*, *"Basement 8-Port Switch"*, *"Fiber ONT"*), `device_type` (`moca_adapter`, `powerline_adapter`, `unmanaged_switch`, `poe_switch`, `modem_ont`, `media_converter`, `dhcp_dns_server`, `non_openwrt_ap`, `server_host`, `other`).
      - Optional: `manufacturer`, `model`, `port_count`, `ip_address`, `mac_address`, `location` (e.g., *"Basement Rack"*, *"Office Wall Jack"*), `vlan_ids` (VLANs passed/supported), and `notes`.
    - **Link Wiring, Chaining & Insert Shortcut:** Dumb devices can participate as endpoints in `topology_links`—including **chaining multiple intermediate devices** (e.g., `Main-Router (lan2) → MoCA-Basement ──[moca: VLAN 10, 20]──▶ MoCA-Office → AP-Office (lan1)` or `Fiber-ONT → Main-Router (wan)`). Users can click **"Insert Intermediate Device"** on any existing link (or indirect shared-uplink hint) to insert any dumb device type (MoCA, switch, Powerline, etc.) without losing the link's supported VLANs.
    - **Progressive Topology Detail Levels (Simplified → Expanded → Zoomed-In Wired Devices):**
      - **Level 1 — Default Simplified View:** Keeps the default graph clean and readable on both desktop and mobile—showing managed OpenWRT nodes and their primary/active connections while **hiding** unmanaged/"dumb" devices (automatically collapsing intermediate chains like `Node A → MoCA-1 → MoCA-2 → Node B` into a clean logical link), dense per-link VLAN tag chips, port/speed labels, alternate mesh paths, and wired client endpoints. Clicking any node or link still opens its detail drawer with full metadata.
      - **Level 2 — Expanded Infrastructure View (Toggleable):** A top-level **Expanded View** toggle (plus granular layer toggles: *Unmanaged Devices (N)*, *VLAN Labels*, *Alternate Mesh Paths*, *Port & Speed Details*) reveals all unmanaged/dumb infrastructure devices (styled distinctly with Material type icons), expands exact physical hop-by-hop links, displays supported VLAN badges directly on every connection, and shows alternate/backup mesh paths to the gateway.
      - **Level 3 — Zoomed-In Wired Devices Layer (Opt-In / Deep Zoom):** Allows users to place or pin **wired devices** (linked to discovered PRD 0002 wired clients or added manually) at their exact physical attachment point—either directly on an OpenWRT node port or behind an unmanaged/dumb device (e.g., `Desktop PC → Office 8-Port Switch → MoCA-Office`), optionally recording a port label and room/location. Wired endpoint nodes stay hidden in Simplified and standard Expanded views and appear only when the user **zooms in** on a node/switch or enables the **"Show Wired Devices"** layer toggle, keeping the backbone clean while enabling full physical room/port tracing.
      - Dumb devices and manual wired-device placements are persisted in SQLite, loaded immediately on startup, and never polled via SSH/`ubus` or wiped by OpenWRT rescans.

### 5.4 Persistent, Reusable Environment Metadata & Startup Retrieval
11. **Persistent Storage & Instant Startup Hydration:**
    - All five environment metadata domains—**nodes**, **VLANs**, **DHCP servers/pools**, **Wi-Fi radios/VIFs**, and **topology** (links + unmanaged/"dumb" devices, plus encrypted credentials and manual overrides)—are persisted in the mounted Docker volume (`/data`).
    - On container startup, `wrtpulse` loads the persisted environment metadata immediately into a queryable snapshot before any network discovery runs, making the full last-known environment instantly available to the API, Web UI, and background subsystems even when routers are temporarily offline.
12. **Shared Foundation for Future Epics:**
    - Environment records use **stable, persistent IDs** and clean internal Go query/subscription interfaces so downstream epics can load and extend the environment without re-implementing discovery:
      - *Syslog Collector Epic:* Maps incoming syslog source IPs/hostnames directly to discovered `nodes` and enriches `dnsmasq`/`hostapd`/`netifd` log events with known VLANs, DHCP servers, and SSIDs.
      - *Metrics & Telemetry Epic:* Uses stored node transports, interfaces, VLANs, and wireless radios to know exactly which targets to poll.
      - *Client & Lease Tracking Epic:* Correlates observed MAC/IP clients against discovered DHCP servers, VLAN subnets, and AP BSSIDs.
      - *Alerting Epic:* References stored topology, expected DHCP servers, and node metadata to detect node/link outages, rogue DHCP servers, or configuration drift.
    - Supports exporting/reading the full hydrated environment metadata as a clean, versioned JSON document via API (`/api/v1/environment`) for debugging, backup, or external consumers.
13. **On-Demand Rescan & Optional Periodic Drift Refresh:**
    - Users can trigger a rescan of a single node or the entire environment from the UI or API.
    - Configurable periodic background discovery refresh (e.g., default disabled or configurable interval such as every 6h / 24h) detects configuration drift (added/removed VLANs, DHCP server/pool changes, SSID changes, topology link changes, OpenWRT firmware version upgrades) and records a concise change history log.

### 5.5 Web UI & API Surface (v1 for This Epic)
14. **Environment Dashboard Views:**
    - **Nodes View:** List/cards of OpenWRT nodes with status, model, OpenWRT version, transport, last scan time, warnings, and Add/Edit/Rescan actions.
    - **VLANs View:** Cross-node VLAN matrix/table showing VLAN ID, subnet, participating nodes, port tagging, bound SSIDs, and active DHCP server(s).
    - **DHCP View:** Detected DHCP servers across the network (OpenWRT-hosted and external/probed), served VLANs/subnets, address ranges, lease times, DHCPv6/RA mode, relay targets, expected/unexpected status toggles, and conflict warnings.
    - **Wireless View:** Grouped SSIDs and per-node radio details (band, channel, width, BSSID, VLAN mapping, roaming/mesh indicators).
    - **Topology View:** Interactive node-and-link visualization with progressive detail levels—defaulting to a **Simplified View** (clean OpenWRT nodes and primary links), an **Expanded View** toggle (and granular switches for *Unmanaged Devices*, *VLAN Labels on Links*, *Alternate Mesh Paths*, and *Port/Speed Details*), and a further **Zoomed-In / Wired Devices** layer showing wired devices pinned to their exact OpenWRT port or unmanaged switch/MoCA location—plus a VLAN highlight filter, link override controls, and CRUD + *"Insert Intermediate Device"* actions.

## 6. Technical & Architecture Notes

### Data Collection & Transport Design
- Define a clean Go `NodeTransport` / `DiscoveryAdapter` interface under `internal/collector/` with implementations for `ssh` and `ubus`.
- Normalize raw OpenWRT outputs into transport-agnostic domain structs (`NodeSnapshot`, `InterfaceInfo`, `VLANInfo`, `DHCPServiceInfo`, `ObservedDHCPServer`, `RadioInfo`, `WirelessVIF`, `NeighborHint`, `FDBEntry`, `RouteHint`) before running correlation and topology inference in pure-Go analyzers so all logic is easily unit-tested with captured fixture data.
- Handle OpenWRT version variations cleanly (modern DSA `bridge-vlan` on OpenWRT 21.02–24.10+ as primary, with best-effort fallback for legacy `swconfig` / `switch_vlan` UCI sections).
- Enforce per-node connection timeouts, bounded concurrency during full-environment scans, and graceful partial-result persistence (if wireless/DHCP collection succeeds but FDB fails, save what succeeded and attach a structured warning).
- Keep active network-level DHCP probing (`DHCPDISCOVER`) cleanly isolated and opt-in/gracefully skipped if container networking (e.g., standard Docker bridge vs. host/macvlan) does not have L2 visibility to LAN/VLANs, while always collecting OpenWRT-derived DHCP config, lease-server metadata, and relay targets.

### Storage & Reusable Metadata Model
- **Embedded SQLite** (pure-Go/CGO-free driver such as `modernc.org/sqlite`, WAL mode) stored in `/data/wrtpulse.db` inside the mounted Docker volume, managed with versioned schema migrations on startup.
- Core relational entities (all keyed with stable IDs for reuse by future epics):
  - `nodes` (user config, encrypted credentials, transport, role override, scan status)
  - `node_facts` (discovered hardware/OS/version/MACs + telemetry capability flags such as `nf_conntrack_acct` and `flow_offloading`)
  - `interfaces`, `vlans`, `vlan_ports`
  - `dhcp_servers` (detected OpenWRT-managed, external, relay, and probed DHCP servers with IP/MAC, VLAN/subnet link, source, and `expected` flag)
  - `dhcp_pools` (OpenWRT `dnsmasq`/`odhcpd` ranges, lease times, DHCPv6/RA modes, options, static lease counts)
  - `wireless_radios`, `wireless_vifs`
  - `topology_devices` (user-added unmanaged/"dumb" infrastructure devices and manually placed wired endpoint locations: `id`, `name`, `device_type`, `category` [`infrastructure`|`wired_endpoint`], `linked_device_id` [optional FK → PRD 0002 `devices.id`], `manufacturer`, `model`, `port_count`, `ip_address`, `mac_address`, `location`, `vlan_ids_json`, `notes`, `created_at`, `updated_at`)
  - `topology_links` (separating auto-inferred links with provenance/confidence from user overrides/confirmations/suppressions; supports both managed OpenWRT `nodes` and unmanaged `topology_devices` as endpoints)
  - `discovery_runs` & `environment_changes` (bounded history of scans and detected config drift)
- Expose a clean Go `internal/env` / `internal/store` read contract (`LoadEnvironment(ctx)` + targeted lookups like `FindNodeByIPOrHostname`, `ListVLANs`, `ListDHCPServers`, `ListWirelessVIFs`, `GetTopology`) plus an in-process change notification hook so future epics can subscribe to environment updates cleanly.

### API & UI Surface Area
- REST endpoints under `/api/v1/`:
  - `GET/POST /api/v1/nodes`, `GET/PUT/DELETE /api/v1/nodes/{id}`
  - `POST /api/v1/nodes/{id}/test`, `POST /api/v1/nodes/{id}/discover`, `POST /api/v1/discovery/run`
  - `POST /api/v1/nodes/{id}/capabilities/conntrack-acct` (explicit user-confirmed SSH helper to enable `net.netfilter.nf_conntrack_acct=1`, with optional `persist: true` for `/etc/sysctl.d/99-wrtpulse.conf`)
  - `GET /api/v1/environment` (hydrated startup payload containing nodes, VLANs, DHCP, wireless, and topology)
  - `GET /api/v1/vlans`, `GET /api/v1/dhcp`, `PUT /api/v1/dhcp/servers/{id}` (mark expected/notes), `GET /api/v1/wireless`
  - `GET/POST /api/v1/topology/devices`, `PUT/DELETE /api/v1/topology/devices/{id}` (CRUD for unmanaged/"dumb" topology devices)
  - `GET/POST /api/v1/topology/links`, `PUT/DELETE /api/v1/topology/links/{id}`
- Lightweight SSE or WebSocket event stream (or polling) for live discovery job progress in the UI.
- React/TypeScript frontend served directly by the Go HTTP server inside the single Linux Docker container.

### Security & Credential Handling
- **Encryption at Rest:** Encrypt stored SSH keys, SSH passwords, and `ubus` passwords using AES-256-GCM before writing to SQLite. Derive or load the master key from `WRTPULSE_SECRET_KEY` (or auto-generate a `0600` keyfile at `/data/.master.key` on first boot).
- **Zero Secret Leakage:** Never return decrypted credentials in API responses (return masked/presence indicators only), and redact credentials from all logs and error messages.
- **Host / Certificate Verification:**
  - SSH: Trust-On-First-Use (TOFU) host key fingerprint stored per node with explicit warning/re-approval required if a node's host key changes.
  - `ubus` HTTPS: Support standard CA verification plus per-node opt-in self-signed certificate pinning (common on default OpenWRT `uhttpd`).
- **Sanitized Test Fixtures:** All unit test fixtures for OpenWRT parsers must use anonymized MACs, IPs, hostnames, and SSIDs (never real user network captures).

## 7. Epic Breakdown (Suggested Delivery Milestones)

To keep implementation incremental and reviewable, this epic can be delivered in stages (or split into child PRDs if desired):

1. **Milestone 1 — Foundation, Storage & Node Management:** Go + React/TS Docker skeleton, SQLite schema/migrations in `/data` (nodes, VLANs, DHCP, Wi-Fi, topology), encrypted credential storage, seed config loader, `LoadEnvironment` startup hydration, and Node CRUD API/UI.
2. **Milestone 2 — Transports & Node/VLAN/DHCP/Wi-Fi Discovery:** SSH and `ubus` HTTP/HTTPS adapters, OpenWRT parsers (board/system, DSA/VLANs, `dnsmasq`/`odhcpd` DHCP + external DHCP detection, radios/VIFs), and partial-error warnings.
3. **Milestone 3 — Multi-Signal Topology Inference, Unmanaged/"Dumb" Devices & Manual Overrides:** LLDP, wireless backhaul/mesh, bridge FDB, and L3/ARP link inference engine with confidence scoring, `topology_devices` CRUD, transitive link collapsing when dumb devices are hidden, and non-destructive manual UI overrides.
4. **Milestone 4 — Environment Dashboard UI:** Nodes, VLAN matrix, DHCP servers/pools, Wireless overview, and interactive Topology graph views.
5. **Milestone 5 — Periodic Drift Refresh & Change History:** Configurable background refresh schedule, environment drift log, and internal change-notification hooks for future epics.

## 8. Acceptance Criteria

- [x] A user can add an OpenWRT node via the Web UI (choosing either SSH or `ubus` HTTP/HTTPS) and see discovered node hardware/OS info, VLANs, DHCP services/servers, and wireless networks automatically populated without manually entering them.
- [x] A user can optionally seed nodes via a mounted config file on startup without duplicating nodes or overwriting existing discovered data/manual overrides on subsequent restarts.
- [x] Both OpenWRT-hosted DHCP services (`dnsmasq`/`odhcpd`) and external/upstream DHCP servers observed on the network are detected, mapped to their VLAN/subnet, and surface conflicts or unexpected DHCP servers clearly.
- [x] Inter-node connections between registered OpenWRT nodes are automatically inferred when evidence exists (FDB, LLDP, `802.11s`/`batman-adv`/WDS wireless mesh & backhaul, or L3/ARP), marked with the **VLANs each connection supports** (tagged/untagged where known), confidence level, and source evidence—treating wireless mesh links as valid primary or alternate paths to the gateway.
- [x] A user can add, edit, chain/insert into topology links, and remove unmanaged/"dumb" infrastructure devices of any type (e.g., MoCA adapters, Powerline adapters, unmanaged switches, modems/ONTs, media converters, external servers) and place wired devices at their exact OpenWRT port or unmanaged-device location without `wrtpulse` attempting to poll them; the Topology graph defaults to a clean **Simplified View**, reveals unmanaged infrastructure + per-link VLAN badges + port/speed + alternate mesh paths in **Expanded View**, and shows wired devices in their physical locations only in the further **Zoomed-In / Wired Devices** layer.
- [x] A user can confirm, edit, add, or reject topology links (and mark DHCP servers as expected/unexpected) in the UI, and those manual decisions persist intact across rescans and container restarts.
- [x] Restarting the Docker container immediately loads and serves the full persisted environment metadata (nodes, VLANs, DHCP, Wi-Fi, topology) via both the internal store API (for future epics) and `/api/v1/environment` even when OpenWRT nodes are offline/unreachable.
- [x] Both on-demand rescan (per-node and full) and optional periodic drift refresh work and record detected environment changes.
- [x] Router credentials are encrypted at rest in `/data`, never returned by APIs, and never written to logs.
- [x] Unit tests cover OpenWRT output parsers (DSA VLANs, DHCP configs/observations, wireless configs, `ubus` JSON, SSH outputs) and multi-signal topology inference using anonymized fixtures.

## 9. Open Questions

*All initial open questions resolved during implementation:*
- **OpenWRT Version Support:** Targets OpenWRT 21.02+ DSA bridges as primary with BusyBox `brctl showmacs` + sysfs `port_no` FDB fallback for stock OpenWRT images without `ip-bridge`.
- **Topology Visualization:** Custom zero-dependency interactive SVG graph with 3 progressive zoom layers (Simplified, Expanded, Zoomed-In / Wired Devices).
- **Drift Refresh Default:** Off by default (on-demand rescan), with optional periodic refresh via `WRTPULSE_DRIFT_REFRESH_INTERVAL`.

## 10. Implementation Notes & Refinements

- **Stock OpenWRT FDB Fallback:** Added BusyBox `brctl showmacs` + `/sys/class/net/<bridge>/brif/*/port_no` mapping when `bridge fdb show` (`ip-bridge`) is not installed.
- **Grouped Inventory Views:** Clustered VLANs by VLAN ID, Wi-Fi networks by SSID, radios by hardware device, and DHCP servers correlated by IP and grouped by serving node.
- **Consistent Cross-Screen VLAN Colors:** Shared deterministic VLAN color palette (`vlanColors.ts`) used consistently across Topology, VLANs, Devices, and Overview traffic breakdowns.
- **Intermediate Unmanaged Device Highlighting:** Device-to-WAN topology overlays highlight intermediate unmanaged/"dumb" infrastructure devices and alternate mesh paths along the route.
- **Brand Identity & Logo Suite:** Bundled color and monochrome SVG icon marks and horizontal wordmarks for both light and dark modes in `assets/brand/`, an adaptive `prefers-color-scheme` `web/public/favicon.svg`, and a theme-aware `BrandLogo` component in `AppShell.tsx`.
