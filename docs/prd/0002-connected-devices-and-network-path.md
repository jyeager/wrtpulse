# PRD 0002: Connected Devices Inventory & Network Path to WAN (Epic)

- **Status:** Implemented
- **Author:** @jyeager
- **Created:** 2026-11-30
- **Updated:** 2026-12-11
- **Depends On:** [PRD 0001: Environment Discovery, Inventory & Network Topology](0001-environment-discovery-and-topology.md)

## 1. Problem Statement

Once `wrtpulse` knows the OpenWRT infrastructure (nodes, VLANs, DHCP servers, wireless networks, and inter-node topology from PRD 0001), the next critical visibility need is understanding **what client devices are on the network**, how they are connected, how they obtained their IP address, when they were first and last active, how much traffic a device is pushing right now when troubleshooting, and **which OpenWRT nodes its traffic traverses to reach the WAN**.

Today, getting a complete picture across a multi-node OpenWRT network requires hopping across LuCI pages on the main router (for DHCP leases and ARP) and each individual access point (for associated Wi-Fi stations and wired bridge ports), mentally stitching together VLANs, uplinks, and dual wired/wireless interfaces belonging to the same physical machine. `wrtpulse` should unify this into a single persistent device inventory that supports multiple MACs/IPs per logical device, stays lightweight on routers, archives aged offline devices cleanly, offers multi-criteria search, streams a live traffic graph on demand when a device is selected, and visualizes any device's hop-by-hop path to the WAN on demand.

## 2. Goals

- Build a unified, persistent **Connected Devices** inventory across all registered OpenWRT nodes, reusing the environment metadata (nodes, VLANs, DHCP pools/servers, Wi-Fi VIFs, and topology) stored by PRD 0001.
- Model a **logical device** that can tie **multiple MAC addresses and multiple IPv4/IPv6 addresses** together (e.g., a laptop's Ethernet and Wi-Fi interfaces), with safe merge suggestions plus manual merge/split controls in the UI.
- Collect and correlate rich per-device and per-interface details:
  - **Identity & metadata:** Hostname(s), MAC address(es), offline MAC OUI vendor lookup, randomized-MAC indicator, plus persistent user-editable nickname, category/icon, and notes.
  - **Attachment & network context:** Wired vs. wireless connection type(s), VLAN assignment(s), Wi-Fi SSID/BSSID/AP node, and wireless link quality (signal dBm, band, channel, TX/RX PHY rate).
  - **IP & DHCP state:** All active IPv4/IPv6 addresses, addressing mode (DHCP dynamic lease, DHCP static reservation, static/manual IP, or external DHCP), and for DHCP leases, **lease start time** and **lease end time**.
  - **Lifecycle, activity & archiving:** Permanent **`first_seen_at`**, **`last_seen_at`** (last communication/activity), `online` / `offline` / `archived` lifecycle, and automatic movement to an **Archived** group after a configurable age threshold (hidden by default, viewable via a UI toggle, and auto-reactivated if seen again).
- Keep router overhead low using a **periodic slow reconciliation sync (default every 5 minutes, configurable)** combined with **activity-driven real-time updates** when a device communicates on the network; devices that go quiet drop cleanly to `offline` on the reconciliation sync.
- Provide an **on-demand real-time traffic graph** (live RX/TX throughput) whenever a specific device is selected in the UI—polling/streaming traffic counters only while actively viewed so routers incur zero continuous polling overhead.
- Support **multi-criteria search and filtering** across devices (combining free-text search with multiple structured filters such as status, wired/wireless, VLAN, SSID, OpenWRT node, DHCP/static mode, vendor, category, and activity window).
- Compute each device's **hop-by-hop network path through OpenWRT nodes to the WAN** using PRD 0001's topology graph, and display it **on demand** overlaid and highlighted on the main Topology graph (hidden by default to keep the topology view uncluttered).
- Persist all device inventory and history in `/data/wrtpulse.db` for instant startup hydration and clean reuse by future epics (e.g., new-device alerts, syslog correlation, historical bandwidth analytics).

## 3. Non-Goals

- Continuous 24/7 historical per-device bandwidth collection and long-term traffic graphs across every client (this epic provides **on-demand real-time traffic graphing** only while a device is selected; historical traffic retention belongs in a future telemetry epic).
- Deep packet inspection (DPI) or per-application/domain traffic breakdown.
- Alerting rules (e.g., "notify me when a new unknown MAC joins")—this epic stores `first_seen_at` and emits internal device lifecycle events so the future Alerting Epic can trigger alerts cleanly.
- Blocking, disconnecting, or modifying client DHCP reservations on OpenWRT routers (all device collection remains read-only by default, with only explicit user-confirmed opt-in capability setup such as enabling `nf_conntrack_acct` via SSH).
- Continuous high-frequency (e.g., 1–15s) background polling across all clients when no device live-traffic view is open.

## 4. User Stories

- As a home network admin, I want a single device list where my laptop's Ethernet and Wi-Fi MACs/IPs can be tied together under one logical device, showing its hostname, MACs, vendor, IPs, VLAN(s), SSID, and online/offline status.
- As a network troubleshooter, I want to select a device and immediately see a **real-time RX/TX traffic graph** alongside its DHCP lease start/end times, Wi-Fi signal strength, and first/last seen timestamps—without wasting router CPU when I'm not watching it.
- As a multi-AP OpenWRT user, I want to click "Show Path on Topology" on a specific device and see its hop-by-hop path (Device → AP/Node → Upstream OpenWRT Nodes → Gateway → WAN) highlighted on the main Topology graph—without client nodes cluttering the topology map the rest of the time.
- As a homelab admin with guest/randomized-MAC phones coming and going, I want devices that haven't been seen past an age threshold to automatically move into an **Archived** group that stays out of my main view until I toggle "Show Archived" on.
- As a network admin with dozens of IoT and personal devices, I want to filter and search by multiple criteria at once (e.g., `Wireless` + `VLAN 20 (IoT)` + `Online` + vendor `Espressif` + attached to `AP-Garage`) to pinpoint devices fast.
- As a router owner, I want device tracking to reconcile gently every 5 minutes while updating promptly when devices actively use the network, and immediately reloading persisted state on Docker container startup.

## 5. Functional Requirements

### 5.1 Logical Device Identity, Multi-MAC/Multi-IP Binding & Metadata
1. **Logical Device & Multi-Interface Model:**
   - A logical **Device** (`device_id`) owns **one or more network interfaces** (each keyed by normalized MAC address `aa:bb:cc:dd:ee:ff`), and each interface can hold **one or more active IPv4/IPv6 addresses**.
   - By default, each newly discovered MAC creates a logical device with one interface unless matched/merged into an existing logical device.
   - **Tying Multiple MACs/IPs to One Device:**
     - **Manual Merge & Split (Primary):** Users can select two or more devices in the UI and **Merge** them into a single logical device (retaining all MACs, IPs, earliest `first_seen_at`, latest `last_seen_at`, and user metadata), and can **Split** any linked MAC back out into its own standalone device at any time.
     - **Safe Auto-Link Suggestions:** When two distinct MACs share a high-confidence non-generic hostname (e.g., identical static DHCP host alias or unique hostname like `john-thinkpad` seen on both wired and wireless, excluding generic names like `localhost`, `android`, `iPhone`, `ESP_*`), `wrtpulse` surfaces a **"Suggested Merge"** prompt in the UI (and optionally supports an opt-in auto-merge rule for matching static DHCP reservation aliases) so collisions never silently corrupt device identity.
   - **Roll-Up State:** A multi-interface logical device is `online` if **any** linked interface is `online`, displays all active connection types/VLANs/IPs (e.g., `Wired + Wireless`), computes `first_seen_at = min(interface.first_seen_at)`, and `last_seen_at = max(interface.last_seen_at)`.
2. **Offline MAC Address Manufacturer Database & Automatic Enrichment:**
   - Automatically resolves **hostname(s)** from OpenWRT DHCP leases, static DHCP host entries (`uci dhcp.@host`), and local DNS/host hints when available.
   - **Offline MAC Manufacturer Lookup (24/28/36-bit Prefix Matching):** Ships with a **bundled baseline offline IEEE OUI / Wireshark `manuf` database** embedded in the container so manufacturer identification (e.g., Apple, Espressif, Synology, Intel, Raspberry Pi) works out of the box with **zero outbound internet requests**.
     - Performs longest-prefix matching across **MA-S (36-bit)** → **MA-M (28-bit)** → **MA-L / OUI (24-bit)** blocks so smaller IoT/embedded vendors resolve accurately instead of showing generic "IEEE Registration Authority".
     - Supports **updating or overriding the offline MAC database** in `/data/oui/` (surviving container upgrades): users can either trigger an explicit opt-in **Download Latest Free OUI/Manuf DB** in Settings or **upload a local IEEE CSV / Wireshark `manuf` file** via the Web UI. Updating hot-reloads the in-memory lookup table without restarting Docker and automatically re-resolves previously unknown manufacturers on stored `device_interfaces`.
   - Detects and badges **locally-administered / randomized MAC addresses** (second least-significant bit of first octet set), distinguishing randomized MACs from unknown manufacturer prefixes.
   - Users can assign a custom **nickname**, **category/icon** (e.g., phone, laptop, server, IoT, camera, TV, printer, network, other), **archive exemption flag**, and **notes** per logical device; all user metadata persists across syncs, merges, offline/archived transitions, and container restarts.

### 5.2 Connection, VLAN, Wireless & Addressing Details
3. **Wired vs. Wireless Classification & Attachment Point (Per Interface):**
   - Determines whether each interface is currently **`wireless`** or **`wired`** (or `unknown` if observed only at L3):
     - **Wireless:** Correlates against active wireless station tables (`iwinfo` / `iw station dump` / `hostapd.* get_clients`) across all OpenWRT AP nodes to pinpoint the exact **OpenWRT AP node**, **radio**, **SSID**, and **BSSID**.
     - **Wired:** Correlates against bridge FDB tables (`bridge fdb show`) across OpenWRT nodes, excluding known inter-node trunk/uplink ports (from PRD 0001's topology) so a wired client behind a downstream AP/switch is attributed to its true edge OpenWRT access port rather than duplicated on upstream trunk ports.
4. **Wireless Link Quality (When Applicable):**
   - For wireless interfaces, records and displays: SSID, BSSID, AP node name, band (`2.4 GHz` / `5 GHz` / `6 GHz`), channel & width, signal strength (`dBm`), noise/SNR (if reported), TX/RX PHY bitrates, and station inactivity time.
5. **VLAN Assignment:**
   - Maps each interface to its **VLAN** (linked to PRD 0001's `vlans` table: VLAN ID, name, subnet/CIDR) using:
     1. Bound network/VLAN of the wireless VIF (for Wi-Fi clients),
     2. Bridge/DSA port PVID or tagged VLAN from FDB (`bridge fdb show` VLAN field) for wired clients, and
     3. Longest-prefix subnet match on the interface's IP address(es) against PRD 0001's discovered VLAN subnets as fallback/verification.
6. **IP Addresses & DHCP vs. Static Lease State:**
   - Tracks all active IPv4 and IPv6 addresses per interface (with a designated primary IPv4 for summary display).
   - Classifies addressing mode using OpenWRT DHCP data and PRD 0001's DHCP server inventory:
     - **`dhcp_dynamic`:** Active lease found in OpenWRT `dnsmasq`/`odhcpd` (`luci-rpc getDHCPLeases` / `/tmp/dhcp.leases`) with no static host reservation.
     - **`dhcp_static`:** Active DHCP lease backed by a configured static reservation (`uci show dhcp` `@host` entry matching MAC/IP).
     - **`static_manual`:** Active IP on a known subnet with no matching OpenWRT DHCP lease (when OpenWRT is the authoritative DHCP server for that VLAN).
     - **`external_dhcp` / `unknown`:** When PRD 0001 indicates an external (non-OpenWRT) DHCP server owns that VLAN/subnet and lease state is not directly visible on OpenWRT.
   - **DHCP Lease Start & End Times:**
     - Records **`lease_end_at`** directly from the OpenWRT lease expiry timestamp (`dhcp.leases` epoch expiry / `ubus` remaining seconds).
     - Records **`lease_start_at`** using:
       1. Exact `DHCPACK` / lease-grant timestamp when observed via the activity/event stream (preferred), or
       2. Computed from `lease_end_at - configured_pool_leasetime` (sourced from PRD 0001's `dhcp_pools` table, marked as derived from pool duration until a live renewal event is observed).
     - Displays *"N/A (Static)"* for manual static IPs and *"External DHCP"* when served by an external DHCP server without lease visibility.

### 5.3 Hybrid Activity-Driven Presence, 5-Minute Sync & Age-Based Archiving
7. **Periodic Slow Reconciliation Sync (Default: Every 5 Minutes):**
   - Runs a lightweight, configurable background sync (default `5m`, plus manual **"Refresh Now"** button/API) across all reachable OpenWRT nodes via PRD 0001's SSH/`ubus` transports.
   - Reconciles active wireless stations, bridge FDB entries, ARP/NDP neighbor reachability states (`REACHABLE`/`DELAY`/`PROBE` vs. `STALE`/`FAILED`), active conntrack hints (where available), and DHCP leases.
   - **Drop-Off Logic:** If an interface is no longer associated on Wi-Fi, shows no active/recent L2/L3 communication within the reconciliation window, and has had no activity event since the last sync, the reconciliation job transitions it to `offline` while preserving `last_seen_at` and last-known attachment details.
8. **Activity-Driven Updates ("When a Device Uses the Network"):**
   - Defines an internal, low-latency **`DeviceActivityIngestor`** interface (`RecordActivity(event)`) that immediately updates `last_seen_at`, marks the interface/device `online` (unarchiving automatically if previously archived, or creating a new record with `first_seen_at`), and refreshes IP/SSID/AP/DHCP lease start time when real-time activity arrives.
   - Supported activity sources:
     - **Immediate (this epic):** Conntrack / active session & Wi-Fi station inactivity counters during syncs, plus live-traffic polling observations while selected.
     - **Real-Time Syslog Integration (ready for Syslog Epic):** Consumes parsed `dnsmasq-dhcp` (`DHCPACK`/`DHCPREQUEST`), `hostapd` (`AP-STA-CONNECTED`/`DISCONNECTED`), and firewall/traffic events via `DeviceActivityIngestor`.
9. **Age-Threshold Archiving & Archived Group Toggle:**
   - Devices follow a three-state lifecycle: **`online` → `offline` → `archived`**.
   - Configurable **archive age threshold** (default e.g. `30 days` since `last_seen_at`, with optional separate shorter threshold for randomized-MAC devices such as `7 days`, and a per-device **"Never Auto-Archive"** toggle for infrequently powered-on static gear).
   - During the periodic reconciliation sync, any non-exempt `offline` device whose age since `last_seen_at` exceeds the configured threshold moves automatically to `archived` (recording `archived_at`).
   - **Visibility & Controls:**
     - Archived devices are excluded from the default Devices view to keep day-to-day inventory clean.
     - A prominent **"Show Archived (N)"** toggle in the Devices view reveals archived devices (either inline with an `Archived` badge or filtered specifically to the `Archived` group).
     - Users can inspect archived devices, manually **Archive** or **Unarchive**, or permanently **Delete** an archived device.
     - If an archived device communicates on the network again, it automatically returns to `online` (`archived_at` cleared) while preserving its original `first_seen_at` and custom metadata.

### 5.4 On-Demand Real-Time Traffic Graph (When a Device Is Selected)
10. **Selected-Device Live Traffic Stream:**
    - When a user selects a device (opens the Device Detail view/drawer), `wrtpulse` exposes a live **Real-Time Traffic Graph** (RX / TX throughput in `bps` / `Kbps` / `Mbps`, plus live packet rate and rolling session totals) sampled every **2 seconds** (configurable `1–5s`) while actively viewed.
    - **Strict On-Demand Lifecycle:** The backend starts targeted sampling for that device *only* while at least one UI client is actively subscribed to its live stream (WebSocket or SSE), and **stops immediately** (with a brief grace window like 5s) when the user closes/deselects the device or disconnects—guaranteeing zero idle router overhead.
    - **Multi-Interface Support:** If a selected logical device has multiple active interfaces (e.g., Ethernet + Wi-Fi), the graph displays combined RX/TX with optional per-interface breakdown toggles.
    - **Data Collection Strategy (Read-Only, Zero Mandatory Packages):**
      - **Wireless interfaces:** Samples per-station `rx bytes`, `tx bytes`, `rx packets`, `tx packets` directly on the attached AP node (`iw dev <ifname> station get <mac>` via SSH or `ubus` wireless station stats) and computes smooth rate deltas.
      - **Wired / Routed traffic (Gateway):** Samples per-IP byte counters from the gateway OpenWRT node via `/proc/net/nf_conntrack` (when kernel `net.netfilter.nf_conntrack_acct=1` is enabled) or compatible read-only counters if available (`nlbwmon` / `nft` counters).
      - **Graceful Capability Notice & One-Click SSH Enablement:** Uses PRD 0001's discovered `nf_conntrack_acct` and `flow_offloading` flags from `node_facts`:
        - If `nf_conntrack_acct` is disabled (`0`) on an **SSH-connected gateway**, the traffic panel offers an explicit **one-click "Enable on Gateway"** button (calling PRD 0001's `POST /api/v1/nodes/{id}/capabilities/conntrack-acct` after a confirmation modal showing the exact command and a **"Persist across reboots (`/etc/sysctl.d/99-wrtpulse.conf`)"** checkbox), alongside a copyable manual CLI command fallback.
        - On **`ubus`-only** or restricted-account gateways, displays the copyable 1-line `sysctl` command tip rather than showing misleading zeros.
        - If OpenWRT **Software/Hardware Flow Offloading** (`firewall.@defaults[0].flow_offloading`) is enabled on the gateway, shows a non-blocking informational badge noting that offloaded wired flows may bypass netfilter byte accounting.

### 5.5 Network Path Through OpenWRT Nodes to WAN
11. **Hop-by-Hop Path Computation (Wired, MoCA/Intermediate & Mesh-Aware):**
    - Uses PRD 0001's persisted **Topology Graph** (including manual overrides, unmanaged/dumb intermediate devices such as MoCA adapters or switches, and **wireless mesh links** like `802.11s`/`batman-adv`/WDS) and **Node Roles** to compute the ordered path(s) from the device's active interface(s) to the Internet/WAN:
      - Hop 0: **Client Device / Interface** (wired port or Wi-Fi SSID/band/signal + client VLAN)
      - Hop 1: **Edge OpenWRT Node** (AP or switch/router where the interface attaches, plus port/radio name)
      - Hop 2..N-1: **Intermediate Nodes & Links** (traversed wired, MoCA/dumb-device, or **wireless mesh** links—each clearly marked with its medium, **supported VLANs**, and confidence)
      - Hop N: **Gateway OpenWRT Node** → active **WAN interface** (e.g., `wan` / `pppoe-wan` / `eth0`) → **WAN / Internet**
    - **Mesh & Alternate Gateway Paths:** Recognizes wireless mesh networks as valid paths to the gateway (whether as the primary multi-hop mesh backhaul or as a potential backup/alternate path alongside a wired/MoCA uplink). When multiple valid paths exist (e.g., wired/MoCA primary + wireless mesh backup), highlights the active/preferred path solidly and optionally displays alternate potential mesh path(s) as dashed secondary lines.
    - Respects PRD 0001's **Simplified → Expanded → Zoomed-In Wired Devices** topology levels: in the default Simplified view, highlights the clean OpenWRT-node path (collapsing intermediate MoCA/switch hops and keeping link annotations minimal); when Expanded View / detail layers are toggled on, expands intermediate dumb devices, per-link VLAN labels, and alternate mesh paths. If a wired device has been pinned to a specific physical location in PRD 0001 (e.g., behind an unmanaged switch or MoCA adapter), its computed WAN path automatically starts from that exact physical attachment point.
    - If a multi-interface device has more than one active interface (e.g., wired and wireless online simultaneously), computes the path per active interface and lets the user toggle which interface's path to highlight.
    - Handles incomplete topology gracefully by rendering the known segment and prompting to confirm/add the missing link in Topology.
12. **On-Demand Topology Overlay in UI:**
    - By default, the main **Topology** graph shows only OpenWRT infrastructure nodes and inter-node links (no client clutter).
    - Clicking **"Show Path on Topology"** from a device row or detail drawer (or picking a device in an optional path-finder control on the Topology page) temporarily overlays that device onto the main Topology graph and highlights every OpenWRT node and link along its hop-by-hop path to the WAN, with a one-click **"Clear Path"** button.

### 5.6 Multi-Criteria Search, Filtering & Web UI
13. **Multi-Criteria Search & Filter Bar:**
    - Users can combine free-text search and multiple structured filter criteria simultaneously (AND across different filter groups, OR within multi-select values of the same filter):
      - **Free-text query:** Matches across custom nickname, hostname(s), any linked MAC address, any linked IPv4/IPv6 address, OUI vendor, SSID, and notes.
      - **Status:** `Online`, `Offline` + **"Show Archived (N)"** toggle (and option to view `Archived Only`).
      - **Connection Type:** `Wired`, `Wireless` (matches if any linked interface matches).
      - **VLAN:** Multi-select from PRD 0001's discovered VLANs.
      - **Wi-Fi Network / Band:** Multi-select SSIDs and bands (`2.4 GHz`, `5 GHz`, `6 GHz`).
      - **OpenWRT Node:** Filter by edge OpenWRT node the device is attached to.
      - **Addressing Mode:** `DHCP Dynamic`, `DHCP Static`, `Static Manual`, `External DHCP`.
      - **Device Attributes:** Manufacturer/vendor (from offline MAC DB), category/type, randomized-MAC only, multi-MAC devices only.
      - **Time Window:** First seen within (e.g., 24h / 7d / 30d) or last active within a chosen window.
    - Filter state syncs cleanly to URL query params so filtered views are bookmarkable/shareable, with a one-click **"Clear Filters"** reset.
14. **Device Detail Drawer / Page:**
    - Displays logical device header (editable nickname, category/icon, online/offline/archived badge, archive/unarchive button, merge/split controls, **"Show Path on Topology"** button).
    - **Live Real-Time Traffic Graph** panel (active while drawer/page is open, with pause/resume and per-interface toggle).
    - **Interfaces & Addresses** section listing every linked MAC (OUI vendor, randomized badge, wired/wireless details, Wi-Fi signal/band/channel/rates, VLAN, IPv4/IPv6, DHCP mode, lease start/end times with countdown).
    - **Lifecycle & Path Summary** (`first_seen_at`, `last_seen_at`, `archived_at` if archived, notes, and hop-by-hop OpenWRT path summary).

## 6. Technical & Architecture Notes

### Reuse of PRD 0001 Environment Metadata
- Reads PRD 0001's hydrated `EnvironmentSnapshot` on startup (and subscribes to environment updates):
  - Uses stored `nodes` & encrypted `ssh`/`ubus` credentials for the 5-minute reconciliation sync and on-demand live traffic sampling.
  - Uses stored `vlans` (VLAN IDs, subnets, bridge port mappings) to classify each interface's VLAN.
  - Uses stored `dhcp_servers` and `dhcp_pools` to determine DHCP vs. static mode, compute lease start times from pool durations, and identify external DHCP subnets.
  - Uses stored `wireless_vifs` / `wireless_radios` to map BSSIDs/interfaces to SSIDs, bands, channels, and AP nodes.
  - Uses stored `topology_links` (including manual overrides) to distinguish inter-node trunk ports from client access ports and compute shortest valid paths to the gateway WAN.

### OpenWRT Data Collection Commands (Read-Only)
- **Reconciliation Sync (every 5m + manual):**
  - Wireless stations: `iw dev <ifname> station dump` (SSH) or `hostapd.<ifname> get_clients` / `iwinfo assoclist` (`ubus`).
  - Wired L2 & L3 presence: `bridge fdb show`, `ip -j neigh show`, optional read-only conntrack snapshot (SSH) or `luci-rpc getHostHints` (`ubus`).
  - DHCP leases & static reservations: `luci-rpc getDHCPLeases` / `/tmp/dhcp.leases` + `/tmp/hosts/odhcpd` + `uci show dhcp`.
- **On-Demand Live Traffic Sampler (only while a device is selected):**
  - Wireless: `iw dev <ifname> station get <mac>` on the attached AP node (very low overhead, returns exact RX/TX byte & packet counters).
  - Wired/Gateway: targeted read-only counter read on the gateway node (`/proc/net/nf_conntrack` filtered by device IP(s) when `nf_conntrack_acct=1`, or `ubus`/counter fallback) with counter-wrap and reconnect handling.
  - Multiplexes subscriptions in Go so if two browser tabs watch the same device, only one router polling loop runs; tears down cleanly via `context.Context` cancellation when the last subscriber disconnects.

### Storage & Persistence (SQLite in `/data/wrtpulse.db`)
- Normalized schema supporting **multiple MACs and IPs per logical device** and **archiving**:
  - `devices` (`id`, `custom_name`, `category`, `notes`, `status` [`online`/`offline`/`archived`], `archive_exempt`, `first_seen_at`, `last_seen_at`, `archived_at`, `created_at`, `updated_at`)
  - `device_interfaces` (`id`, `device_id` FK → `devices.id`, `mac` UNIQUE, `oui_vendor`, `is_randomized_mac`, `hostname`, `connection_type`, `node_id` FK → `nodes.id`, `interface_name`, `vlan_id` FK → `vlans.id`, `wireless_vif_id`, `ssid`, `bssid`, `signal_dbm`, `band`, `channel`, `tx_rate_mbps`, `rx_rate_mbps`, `status`, `first_seen_at`, `last_seen_at`, `last_synced_at`)
  - `device_addresses` (`id`, `device_interface_id` FK → `device_interfaces.id`, `ip_address`, `ip_version`, `address_mode`, `dhcp_server_id`, `lease_start_at`, `lease_end_at`, `lease_start_estimated`, `is_active`, `last_seen_at`)
  - `device_merge_suggestions` (tracks dismissed vs. pending auto-merge suggestions so dismissed pairs are not repeatedly suggested)
- Indexed columns on `devices(status, last_seen_at)`, `device_interfaces(device_id, mac, node_id, vlan_id, ssid, connection_type)`, and `device_addresses(device_interface_id, ip_address, address_mode)` to keep multi-criteria search fast even with hundreds of archived devices.
- On container startup, `wrtpulse` immediately loads persisted devices, interfaces, and addresses from SQLite alongside PRD 0001's environment metadata.

### API Surface
- `GET /api/v1/devices` — Multi-criteria search & filtering (`q`, `status`, `include_archived`, `connection_type`, `vlan_id`, `ssid`, `band`, `node_id`, `address_mode`, `vendor`, `category`, `randomized_mac`, `multi_mac`, `first_seen_after`, `last_seen_after`, `sort`, `order`)
- `GET /api/v1/devices/{id}` — Full logical device detail with all linked interfaces, IPs, DHCP leases, and computed path summary
- `PATCH /api/v1/devices/{id}` — Update `custom_name`, `category`, `notes`, `archive_exempt`, or manual `archive`/`unarchive`
- `POST /api/v1/devices/merge` — Merge multiple device IDs into one target logical device
- `POST /api/v1/devices/{id}/split` — Detach a specified `device_interface_id` (MAC) into its own logical device
- `DELETE /api/v1/devices/{id}` — Permanently delete an offline/archived device from history
- `GET /api/v1/devices/{id}/path` — Ordered hop-by-hop OpenWRT topology path(s) to WAN with node/link IDs for main Topology graph highlighting
- `GET /api/v1/devices/{id}/traffic/stream` — WebSocket or SSE endpoint streaming live RX/TX traffic samples only while connected
- `POST /api/v1/devices/sync` — Trigger immediate reconciliation sync
- `GET /api/v1/oui/status` — Reports active offline MAC manufacturer DB source (`bundled` vs. `/data/oui/`), entry count, and last-updated timestamp
- `POST /api/v1/oui/download` — Explicit user-confirmed download of the latest public IEEE OUI / Wireshark `manuf` database into `/data/oui/` with validation, hot-reload, and backfill of previously unknown vendors
- `POST /api/v1/oui/upload` — Upload a local IEEE CSV or Wireshark `manuf` file into `/data/oui/` with validation, size limit, hot-reload, and vendor backfill
- `GET/PUT /api/v1/settings/devices` — Configure sync interval (default `5m`) and archive age threshold(s) (e.g., default `30d`, optional randomized-MAC threshold)

### Security & Privacy Notes
- Offline MAC manufacturer lookups run strictly against the bundled database or user-managed file in `/data/oui/`—no MAC addresses are ever sent to third-party web APIs. The optional DB refresh downloads only when explicitly triggered by the user and validates file format and size limits.
- All unit test fixtures for DHCP leases, `iw station dump`, `bridge fdb`, ARP, and conntrack byte counters must use anonymized MACs, hostnames, and RFC 1918/documentation IPs.

## 7. Epic Breakdown (Suggested Delivery Milestones)

1. **Milestone 1 — Multi-MAC Device Schema, Offline MAC Manufacturer DB, Archiving & Startup Hydration:** SQLite migrations (`devices`, `device_interfaces`, `device_addresses`), bundled 24/28/36-bit offline OUI/manuf lookup trie + `/data/oui/` update/upload & backfill endpoints + randomized MAC detector, merge/split repository operations, archive-threshold rules, startup loading, and internal `DeviceActivityIngestor` hook.
2. **Milestone 2 — OpenWRT Client & Lease Collectors + 5-Minute Sync Engine:** SSH and `ubus` collectors for wireless stations (`iw`/`hostapd`), DHCP leases + static reservations (`dnsmasq`/`odhcpd`), bridge FDB, and ARP/NDP neighbors; correlation against PRD 0001 VLANs/DHCP/Wi-Fi; 5-minute reconciliation, offline drop-off, and age-based auto-archiving.
3. **Milestone 3 — Multi-Criteria Search API & Network Path-to-WAN Resolver:** Indexed multi-criteria query engine, edge attachment attribution (excluding inter-node trunk ports), multi-interface path traversal over PRD 0001's topology to the gateway WAN, and merge suggestion heuristics.
4. **Milestone 4 — On-Demand Live Traffic Sampler & Stream:** Targeted per-device RX/TX sampler (`iw station get` for Wi-Fi, gateway conntrack/counter support for wired) with strict start-on-select / stop-on-disconnect lifecycle over WebSocket/SSE.
5. **Milestone 5 — Devices UI, Multi-Criteria Filter Bar, Live Traffic Graph & On-Demand Topology Overlay:** Searchable/filterable Devices table with **Show Archived** toggle, merge/split UI, Device Detail drawer with real-time traffic chart + interfaces/leases/path, and on-demand **"Show Path on Topology"** highlighting on the main Topology graph.

## 8. Acceptance Criteria

- [x] Connected wired and wireless devices across all registered OpenWRT nodes are automatically discovered with hostname(s), MAC address(es), offline manufacturer/vendor name (supporting 24/28/36-bit OUI/MA-M/MA-S blocks), randomized-MAC badge, connection type (`wired`/`wireless`), VLAN, IP address(es), and Wi-Fi SSID + signal/band/rates (when wireless).
- [x] The offline MAC manufacturer database works out of the box via the bundled baseline DB and supports hot-reloading an updated database in `/data/oui/` (via opt-in download or UI upload) without restarting the container, automatically backfilling previously unknown vendors.
- [x] Multiple MAC addresses and IPv4/IPv6 addresses can be tied to a single logical device (via UI merge/split and safe merge suggestions), rolling up online status, earliest `first_seen_at`, and latest `last_seen_at` cleanly.
- [x] DHCP vs. static addressing is accurately identified, with `lease_start_at` and `lease_end_at` shown for OpenWRT DHCP leases and clear indicators for static IPs and external DHCP servers.
- [x] `first_seen_at` persists permanently across disconnects, merges, archiving, and restarts, and `last_seen_at` reflects actual device communication rather than stale lease entries.
- [x] Background reconciliation runs on a gentle default 5-minute interval (configurable) + manual refresh, updates promptly on activity events, transitions silent devices to `offline` on sync, and automatically moves offline devices past the configured age threshold into the **Archived** group.
- [x] Archived devices are hidden by default, viewable when the **Show Archived** toggle is enabled, and automatically reactivate to `online` if seen on the network again.
- [x] Users can search and combine multiple filter criteria simultaneously (text, status/archived, wired/wireless, VLAN, SSID/band, OpenWRT node, DHCP/static mode, category, randomized MAC, time window).
- [x] Selecting a device opens an on-demand **real-time RX/TX traffic graph** that streams live throughput while viewed and stops polling the router as soon as the device is deselected or the view closes (offering a user-confirmed one-click SSH enablement + manual CLI fallback when `nf_conntrack_acct` is disabled, and flagging OpenWRT flow offloading if active).
- [x] Requesting a device's path computes its hop-by-hop route through OpenWRT nodes to the WAN and overlays/highlights it on the main Topology graph **only when requested** (with a one-click clear control).
- [x] Restarting the Docker container immediately serves the persisted device inventory (including multi-MAC bindings, custom metadata, and archived devices) from `/data/wrtpulse.db`.
- [x] Unit tests cover OpenWRT station/lease/FDB/ARP/traffic-counter parsers, multi-MAC merge/split, age-based archiving, multi-criteria filtering, and multi-hop WAN path resolution using anonymized fixtures.

## 9. Open Questions

*All initial open questions resolved:*
- **Default Archive Age Thresholds:** Implemented with 30-day offline default (7-day default for randomized-MAC devices), both configurable in Settings.
- **DHCP Lease Start Accuracy:** Derives `lease_start_at` from `lease_end_at - pool_leasetime` and upgrades to exact `DHCPACK` timestamps via PRD 0004's `DeviceActivityIngestor` hook.

## 10. Implementation Notes & Refinements

- **IPv6 DHCPv6 & SLAAC Attribution:** Added `/tmp/hosts/odhcpd` DHCPv6 lease parsing (handling uncolonized 12-hex DUID MAC tails) and classified stateless IPv6 addresses as `SLAAC / Auto` instead of mislabeling them as external DHCP.
- **Transitive Trunk-Port & Edge-Node Wired Attribution:** Detects trunk ports across intermediate unmanaged/"dumb" infrastructure devices so wired clients connected to downstream OpenWRT nodes are attributed to their true edge node instead of the gateway.
- **Devices Grid UX:** Added sortable column headers, consistent cross-screen VLAN colors, and explicit loading-stage status text while syncing/loading devices.
- **Interactive Live Traffic Chart (`DeviceDetailDrawer.tsx`):** Upgraded the on-demand live device RX/TX graph to `TimeSeriesChart` with full throughput Y-axis & timestamp X-axis scales, gridlines, hover crosshair + tooltips, Zoom In (anchored to the live edge, stopping at the last 5 samples) / Zoom Out / Reset controls, click-and-drag brush zoom, and an expanded 300-sample in-memory live buffer.
- **L2 Attachment Preservation & Connection-Type Path Labels:** Prevented low-confidence Layer-3 ARP/NDP fallbacks (e.g., gateway `br-lan.*` interfaces when an idle device ages out of an AP's bridge FDB) from overwriting a previously known Layer-2 physical switch port or Wi-Fi AP attachment; labeled every hop in both the Topology canvas WAN Path badge and the Device Detail Drawer with its connection medium (`Wi-Fi`, `Wired`, `MoCA`, `Fiber`, `Wi-Fi Mesh`, `WAN`).
- **Opt-In Automatic MAC OUI Refresh & Responsive Tables:** Added opt-in periodic MAC OUI database auto-updates (`auto_update_oui`, `oui_update_days` — Weekly / 14d / Monthly, with automatic vendor backfill) in **Settings → Devices & MAC OUI** (Migration v10), and enabled visible horizontal scrollbars on narrow viewports across all UI tables.
