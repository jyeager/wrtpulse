package store

type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		name:    "initial_environment_and_auth_foundation",
		sql: `
CREATE TABLE IF NOT EXISTS nodes (
	id TEXT PRIMARY KEY,
	display_name TEXT NOT NULL,
	host TEXT NOT NULL UNIQUE,
	transport TEXT NOT NULL CHECK (transport IN ('ssh', 'ubus')),
	port INTEGER NOT NULL,
	use_tls INTEGER NOT NULL DEFAULT 0,
	tls_skip_verify INTEGER NOT NULL DEFAULT 0,
	username TEXT NOT NULL,
	auth_method TEXT NOT NULL DEFAULT 'password' CHECK (auth_method IN ('password', 'key')),
	password_enc TEXT NOT NULL DEFAULT '',
	ssh_key_enc TEXT NOT NULL DEFAULT '',
	ssh_host_key_fingerprint TEXT NOT NULL DEFAULT '',
	role_override TEXT NOT NULL DEFAULT '',
	tags_json TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'ui' CHECK (source IN ('ui', 'seed')),
	status TEXT NOT NULL DEFAULT 'pending',
	last_error TEXT NOT NULL DEFAULT '',
	last_discovered_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_facts (
	node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
	hostname TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	board_name TEXT NOT NULL DEFAULT '',
	target TEXT NOT NULL DEFAULT '',
	release_version TEXT NOT NULL DEFAULT '',
	release_revision TEXT NOT NULL DEFAULT '',
	kernel_version TEXT NOT NULL DEFAULT '',
	uptime_sec INTEGER NOT NULL DEFAULT 0,
	inferred_role TEXT NOT NULL DEFAULT '',
	mac_addresses_json TEXT NOT NULL DEFAULT '[]',
	nf_conntrack_acct INTEGER,
	flow_offloading INTEGER,
	warnings_json TEXT NOT NULL DEFAULT '[]',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS interfaces (
	id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	device TEXT NOT NULL DEFAULT '',
	proto TEXT NOT NULL DEFAULT '',
	mac TEXT NOT NULL DEFAULT '',
	ipv4_json TEXT NOT NULL DEFAULT '[]',
	ipv6_json TEXT NOT NULL DEFAULT '[]',
	up INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_interfaces_node ON interfaces(node_id);

CREATE TABLE IF NOT EXISTS vlans (
	id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	vlan_id INTEGER NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	bridge_name TEXT NOT NULL DEFAULT '',
	interface_name TEXT NOT NULL DEFAULT '',
	subnet_cidr TEXT NOT NULL DEFAULT '',
	gateway_ip TEXT NOT NULL DEFAULT '',
	firewall_zone TEXT NOT NULL DEFAULT '',
	trusted_internal INTEGER NOT NULL DEFAULT 1,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_vlans_node ON vlans(node_id);
CREATE INDEX IF NOT EXISTS idx_vlans_vid ON vlans(vlan_id);

CREATE TABLE IF NOT EXISTS vlan_ports (
	id TEXT PRIMARY KEY,
	vlan_row_id TEXT NOT NULL REFERENCES vlans(id) ON DELETE CASCADE,
	port_name TEXT NOT NULL,
	tagged INTEGER NOT NULL DEFAULT 0,
	pvid INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_vlan_ports_vlan ON vlan_ports(vlan_row_id);

CREATE TABLE IF NOT EXISTS dhcp_servers (
	id TEXT PRIMARY KEY,
	node_id TEXT REFERENCES nodes(id) ON DELETE SET NULL,
	vlan_id INTEGER NOT NULL DEFAULT 0,
	subnet_cidr TEXT NOT NULL DEFAULT '',
	server_ip TEXT NOT NULL,
	server_mac TEXT NOT NULL DEFAULT '',
	source_type TEXT NOT NULL,
	expected INTEGER NOT NULL DEFAULT 1,
	notes TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_dhcp_servers_vlan ON dhcp_servers(vlan_id);

CREATE TABLE IF NOT EXISTS dhcp_pools (
	id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	vlan_id INTEGER NOT NULL DEFAULT 0,
	interface_name TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	start_offset INTEGER NOT NULL DEFAULT 0,
	limit_count INTEGER NOT NULL DEFAULT 0,
	lease_time TEXT NOT NULL DEFAULT '',
	dhcpv6_mode TEXT NOT NULL DEFAULT '',
	ra_mode TEXT NOT NULL DEFAULT '',
	static_leases_count INTEGER NOT NULL DEFAULT 0,
	relay_target TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_dhcp_pools_node ON dhcp_pools(node_id);

CREATE TABLE IF NOT EXISTS wireless_radios (
	id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	band TEXT NOT NULL DEFAULT '',
	hw_mode TEXT NOT NULL DEFAULT '',
	channel TEXT NOT NULL DEFAULT '',
	channel_width TEXT NOT NULL DEFAULT '',
	tx_power_dbm INTEGER NOT NULL DEFAULT 0,
	country TEXT NOT NULL DEFAULT '',
	disabled INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wireless_radios_node ON wireless_radios(node_id);

CREATE TABLE IF NOT EXISTS wireless_vifs (
	id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	radio_name TEXT NOT NULL,
	ifname TEXT NOT NULL DEFAULT '',
	ssid TEXT NOT NULL DEFAULT '',
	bssid TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT '',
	encryption TEXT NOT NULL DEFAULT '',
	hidden INTEGER NOT NULL DEFAULT 0,
	disabled INTEGER NOT NULL DEFAULT 0,
	network_name TEXT NOT NULL DEFAULT '',
	vlan_id INTEGER NOT NULL DEFAULT 0,
	roaming_80211r INTEGER NOT NULL DEFAULT 0,
	mesh_id TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wireless_vifs_node ON wireless_vifs(node_id);

CREATE TABLE IF NOT EXISTS topology_devices (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	device_type TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT 'infrastructure' CHECK (category IN ('infrastructure', 'wired_endpoint')),
	linked_device_id TEXT NOT NULL DEFAULT '',
	manufacturer TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	port_count INTEGER NOT NULL DEFAULT 0,
	ip_address TEXT NOT NULL DEFAULT '',
	mac_address TEXT NOT NULL DEFAULT '',
	location TEXT NOT NULL DEFAULT '',
	vlan_ids_json TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS topology_links (
	id TEXT PRIMARY KEY,
	source_kind TEXT NOT NULL CHECK (source_kind IN ('node', 'topology_device')),
	source_id TEXT NOT NULL,
	source_port TEXT NOT NULL DEFAULT '',
	target_kind TEXT NOT NULL CHECK (target_kind IN ('node', 'topology_device')),
	target_id TEXT NOT NULL,
	target_port TEXT NOT NULL DEFAULT '',
	medium TEXT NOT NULL DEFAULT 'wired',
	vlan_ids_json TEXT NOT NULL DEFAULT '[]',
	speed_mbps INTEGER NOT NULL DEFAULT 0,
	path_role TEXT NOT NULL DEFAULT 'primary',
	confidence TEXT NOT NULL DEFAULT 'manual',
	evidence TEXT NOT NULL DEFAULT '',
	manual_override INTEGER NOT NULL DEFAULT 0,
	suppressed INTEGER NOT NULL DEFAULT 0,
	label TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS discovery_runs (
	id TEXT PRIMARY KEY,
	node_id TEXT REFERENCES nodes(id) ON DELETE CASCADE,
	status TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	finished_at TEXT
);

CREATE TABLE IF NOT EXISTS environment_changes (
	id TEXT PRIMARY KEY,
	entity_type TEXT NOT NULL,
	entity_id TEXT NOT NULL,
	change_type TEXT NOT NULL,
	summary TEXT NOT NULL,
	details_json TEXT NOT NULL DEFAULT '{}',
	detected_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS auth_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	auth_configured INTEGER NOT NULL DEFAULT 0,
	trusted_proxies_json TEXT NOT NULL DEFAULT '[]',
	internal_cidrs_json TEXT NOT NULL DEFAULT '[]',
	untrusted_vlan_ids_json TEXT NOT NULL DEFAULT '[]',
	external_url TEXT NOT NULL DEFAULT '',
	session_idle_sec INTEGER NOT NULL DEFAULT 604800,
	session_max_sec INTEGER NOT NULL DEFAULT 2592000,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS auth_sessions (
	token_hash TEXT PRIMARY KEY,
	user_email TEXT NOT NULL,
	user_name TEXT NOT NULL DEFAULT '',
	provider TEXT NOT NULL,
	role TEXT NOT NULL CHECK (role IN ('admin', 'viewer')),
	created_ip TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_auth_sessions_expires ON auth_sessions(expires_at);

CREATE TABLE IF NOT EXISTS auth_audit_log (
	id TEXT PRIMARY KEY,
	ts TEXT NOT NULL,
	event_type TEXT NOT NULL,
	client_ip TEXT NOT NULL DEFAULT '',
	zone TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT '',
	details TEXT NOT NULL DEFAULT ''
);
`,
	},
	{
		version: 2,
		name:    "add_node_port_count",
		sql:     `ALTER TABLE nodes ADD COLUMN port_count INTEGER NOT NULL DEFAULT 0;`,
	},
	{
		version: 3,
		name:    "add_device_icons_and_topology_layout",
		sql: `
ALTER TABLE nodes ADD COLUMN icon TEXT NOT NULL DEFAULT '';
ALTER TABLE topology_devices ADD COLUMN icon TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS topology_layout (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	roster_signature TEXT NOT NULL DEFAULT '',
	positions_json TEXT NOT NULL DEFAULT '{}',
	updated_at TEXT NOT NULL
);
`,
	},
	{
		version: 4,
		name:    "auth_providers_allowlist_and_reverse_proxy",
		sql: `
ALTER TABLE auth_settings ADD COLUMN oidc_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE auth_settings ADD COLUMN oidc_issuer_url TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_settings ADD COLUMN oidc_client_id TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_settings ADD COLUMN oidc_client_secret_enc TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_settings ADD COLUMN oidc_scopes TEXT NOT NULL DEFAULT 'openid email profile';
ALTER TABLE auth_settings ADD COLUMN oidc_groups_claim TEXT NOT NULL DEFAULT 'groups';
ALTER TABLE auth_settings ADD COLUMN github_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE auth_settings ADD COLUMN github_client_id TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_settings ADD COLUMN github_client_secret_enc TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_settings ADD COLUMN breakglass_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE auth_settings ADD COLUMN breakglass_username TEXT NOT NULL DEFAULT 'admin';
ALTER TABLE auth_settings ADD COLUMN breakglass_password_hash TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS auth_allowlist (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL CHECK (provider IN ('any', 'oidc', 'github')),
	match_type TEXT NOT NULL CHECK (match_type IN ('email', 'subject', 'username', 'group')),
	match_value TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT 'viewer' CHECK (role IN ('admin', 'viewer')),
	notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(provider, match_type, match_value)
);

CREATE TABLE IF NOT EXISTS reverse_proxy_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	node_id TEXT NOT NULL DEFAULT '',
	dns_hostname TEXT NOT NULL DEFAULT '',
	external_port INTEGER NOT NULL DEFAULT 8443,
	upstream_url TEXT NOT NULL DEFAULT '',
	tls_mode TEXT NOT NULL DEFAULT 'acme_dns' CHECK (tls_mode IN ('acme_dns', 'custom_pem')),
	acme_staging INTEGER NOT NULL DEFAULT 0,
	acme_dns_provider TEXT NOT NULL DEFAULT '',
	acme_dns_env_enc TEXT NOT NULL DEFAULT '',
	custom_cert_pem_enc TEXT NOT NULL DEFAULT '',
	custom_key_pem_enc TEXT NOT NULL DEFAULT '',
	tls_cert_expires_at TEXT NOT NULL DEFAULT '',
	ddns_enabled INTEGER NOT NULL DEFAULT 0,
	ddns_provider TEXT NOT NULL DEFAULT '',
	ddns_service_name TEXT NOT NULL DEFAULT 'wrtpulse_ddns',
	ddns_config_enc TEXT NOT NULL DEFAULT '',
	deploy_status TEXT NOT NULL DEFAULT 'not_deployed',
	last_deployed_at TEXT NOT NULL DEFAULT '',
	last_checked_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
`,
	},
	{
		version: 5,
		name:    "connected_devices_inventory_and_archiving",
		sql: `
CREATE TABLE IF NOT EXISTS devices (
	id TEXT PRIMARY KEY,
	custom_name TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT 'other',
	notes TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'online' CHECK (status IN ('online', 'offline', 'archived')),
	archive_exempt INTEGER NOT NULL DEFAULT 0,
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	archived_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_devices_status_last_seen ON devices(status, last_seen_at);

CREATE TABLE IF NOT EXISTS device_interfaces (
	id TEXT PRIMARY KEY,
	device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
	mac TEXT NOT NULL UNIQUE,
	oui_vendor TEXT NOT NULL DEFAULT '',
	is_randomized_mac INTEGER NOT NULL DEFAULT 0,
	hostname TEXT NOT NULL DEFAULT '',
	connection_type TEXT NOT NULL DEFAULT 'unknown' CHECK (connection_type IN ('wired', 'wireless', 'unknown')),
	node_id TEXT NOT NULL DEFAULT '',
	interface_name TEXT NOT NULL DEFAULT '',
	vlan_id INTEGER NOT NULL DEFAULT 0,
	vlan_name TEXT NOT NULL DEFAULT '',
	wireless_vif_id TEXT NOT NULL DEFAULT '',
	ssid TEXT NOT NULL DEFAULT '',
	bssid TEXT NOT NULL DEFAULT '',
	signal_dbm INTEGER NOT NULL DEFAULT 0,
	band TEXT NOT NULL DEFAULT '',
	channel TEXT NOT NULL DEFAULT '',
	tx_rate_mbps REAL NOT NULL DEFAULT 0,
	rx_rate_mbps REAL NOT NULL DEFAULT 0,
	inactive_ms INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'online' CHECK (status IN ('online', 'offline')),
	first_seen_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	last_synced_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_ifaces_device ON device_interfaces(device_id);
CREATE INDEX IF NOT EXISTS idx_device_ifaces_node ON device_interfaces(node_id);
CREATE INDEX IF NOT EXISTS idx_device_ifaces_vlan ON device_interfaces(vlan_id);
CREATE INDEX IF NOT EXISTS idx_device_ifaces_ssid ON device_interfaces(ssid);
CREATE INDEX IF NOT EXISTS idx_device_ifaces_conn ON device_interfaces(connection_type);

CREATE TABLE IF NOT EXISTS device_addresses (
	id TEXT PRIMARY KEY,
	device_interface_id TEXT NOT NULL REFERENCES device_interfaces(id) ON DELETE CASCADE,
	ip_address TEXT NOT NULL,
	ip_version INTEGER NOT NULL DEFAULT 4,
	address_mode TEXT NOT NULL DEFAULT 'unknown' CHECK (address_mode IN ('dhcp_dynamic', 'dhcp_static', 'static_manual', 'external_dhcp', 'unknown')),
	dhcp_server_id TEXT NOT NULL DEFAULT '',
	lease_start_at TEXT NOT NULL DEFAULT '',
	lease_end_at TEXT NOT NULL DEFAULT '',
	lease_start_estimated INTEGER NOT NULL DEFAULT 0,
	is_active INTEGER NOT NULL DEFAULT 1,
	last_seen_at TEXT NOT NULL,
	UNIQUE(device_interface_id, ip_address)
);
CREATE INDEX IF NOT EXISTS idx_device_addrs_iface ON device_addresses(device_interface_id);
CREATE INDEX IF NOT EXISTS idx_device_addrs_ip ON device_addresses(ip_address);
CREATE INDEX IF NOT EXISTS idx_device_addrs_mode ON device_addresses(address_mode);

CREATE TABLE IF NOT EXISTS device_merge_suggestions (
	id TEXT PRIMARY KEY,
	device_a_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
	device_b_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
	reason TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'dismissed', 'merged')),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(device_a_id, device_b_id)
);

CREATE TABLE IF NOT EXISTS device_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	sync_interval_sec INTEGER NOT NULL DEFAULT 300,
	archive_after_days INTEGER NOT NULL DEFAULT 30,
	archive_randomized_days INTEGER NOT NULL DEFAULT 7,
	traffic_poll_sec INTEGER NOT NULL DEFAULT 2,
	updated_at TEXT NOT NULL
);
`,
	},
	{
		version: 6,
		name:    "system_node_metrics_and_tiered_retention",
		sql: `
CREATE TABLE IF NOT EXISTS interface_counter_state (
	node_id TEXT NOT NULL,
	ifname TEXT NOT NULL,
	rx_bytes INTEGER NOT NULL DEFAULT 0,
	tx_bytes INTEGER NOT NULL DEFAULT 0,
	rx_packets INTEGER NOT NULL DEFAULT 0,
	tx_packets INTEGER NOT NULL DEFAULT 0,
	rx_errors INTEGER NOT NULL DEFAULT 0,
	tx_errors INTEGER NOT NULL DEFAULT 0,
	cpu_total INTEGER NOT NULL DEFAULT 0,
	cpu_idle INTEGER NOT NULL DEFAULT 0,
	sampled_at TEXT NOT NULL,
	PRIMARY KEY (node_id, ifname)
);

CREATE TABLE IF NOT EXISTS node_health_metrics (
	node_id TEXT NOT NULL,
	tier TEXT NOT NULL CHECK (tier IN ('raw', '5m', '1h')),
	bucket_ts TEXT NOT NULL,
	load_1m REAL NOT NULL DEFAULT 0,
	load_5m REAL NOT NULL DEFAULT 0,
	load_15m REAL NOT NULL DEFAULT 0,
	cpu_pct REAL NOT NULL DEFAULT 0,
	mem_used_bytes INTEGER NOT NULL DEFAULT 0,
	mem_total_bytes INTEGER NOT NULL DEFAULT 0,
	uptime_sec INTEGER NOT NULL DEFAULT 0,
	temp_c REAL NOT NULL DEFAULT 0,
	clients_wifi INTEGER NOT NULL DEFAULT 0,
	clients_wired INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (node_id, tier, bucket_ts)
);
CREATE INDEX IF NOT EXISTS idx_node_health_tier_ts ON node_health_metrics(tier, bucket_ts);

CREATE TABLE IF NOT EXISTS interface_traffic_metrics (
	node_id TEXT NOT NULL,
	ifname TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('wan', 'vlan', 'wifi', 'wired', 'trunk', 'other')),
	vlan_id INTEGER NOT NULL DEFAULT 0,
	ssid TEXT NOT NULL DEFAULT '',
	tier TEXT NOT NULL CHECK (tier IN ('raw', '5m', '1h')),
	bucket_ts TEXT NOT NULL,
	rx_bps_avg REAL NOT NULL DEFAULT 0,
	tx_bps_avg REAL NOT NULL DEFAULT 0,
	rx_bps_max REAL NOT NULL DEFAULT 0,
	tx_bps_max REAL NOT NULL DEFAULT 0,
	rx_bytes_sum INTEGER NOT NULL DEFAULT 0,
	tx_bytes_sum INTEGER NOT NULL DEFAULT 0,
	rx_errors INTEGER NOT NULL DEFAULT 0,
	tx_errors INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (node_id, ifname, tier, bucket_ts)
);
CREATE INDEX IF NOT EXISTS idx_iface_traffic_tier_ts ON interface_traffic_metrics(tier, bucket_ts);
CREATE INDEX IF NOT EXISTS idx_iface_traffic_kind ON interface_traffic_metrics(tier, kind, bucket_ts);

CREATE TABLE IF NOT EXISTS wan_status_snapshots (
	node_id TEXT NOT NULL,
	wan_ifname TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'unknown',
	proto TEXT NOT NULL DEFAULT '',
	ipv4 TEXT NOT NULL DEFAULT '',
	ipv6 TEXT NOT NULL DEFAULT '',
	gateway_ip TEXT NOT NULL DEFAULT '',
	uptime_sec INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (node_id, wan_ifname)
);

CREATE TABLE IF NOT EXISTS wan_latency_metrics (
	target TEXT NOT NULL,
	label TEXT NOT NULL DEFAULT '',
	tier TEXT NOT NULL CHECK (tier IN ('raw', '5m', '1h')),
	bucket_ts TEXT NOT NULL,
	rtt_avg_ms REAL NOT NULL DEFAULT 0,
	rtt_min_ms REAL NOT NULL DEFAULT 0,
	rtt_max_ms REAL NOT NULL DEFAULT 0,
	jitter_ms REAL NOT NULL DEFAULT 0,
	packet_loss_pct REAL NOT NULL DEFAULT 0,
	samples INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY (target, tier, bucket_ts)
);
CREATE INDEX IF NOT EXISTS idx_wan_latency_tier_ts ON wan_latency_metrics(tier, bucket_ts);

CREATE TABLE IF NOT EXISTS metrics_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	poll_interval_sec INTEGER NOT NULL DEFAULT 30,
	latency_targets_json TEXT NOT NULL DEFAULT '[{"target":"1.1.1.1","label":"Cloudflare DNS","enabled":true},{"target":"8.8.8.8","label":"Google DNS","enabled":true}]',
	external_fade_sec INTEGER NOT NULL DEFAULT 120,
	home_lat REAL NOT NULL DEFAULT 0,
	home_lon REAL NOT NULL DEFAULT 0,
	home_label TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
`,
	},
	{
		version: 7,
		name:    "syslog_fts5_and_unified_alerting",
		sql: `
CREATE TABLE IF NOT EXISTS syslog_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	listener_enabled INTEGER NOT NULL DEFAULT 0,
	listener_udp_enabled INTEGER NOT NULL DEFAULT 1,
	listener_tcp_enabled INTEGER NOT NULL DEFAULT 1,
	listener_port INTEGER NOT NULL DEFAULT 5514,
	rate_limit_per_sec INTEGER NOT NULL DEFAULT 500,
	retention_days INTEGER NOT NULL DEFAULT 14,
	max_rows INTEGER NOT NULL DEFAULT 500000,
	quiet_hours_enabled INTEGER NOT NULL DEFAULT 0,
	quiet_hours_start TEXT NOT NULL DEFAULT '22:00',
	quiet_hours_end TEXT NOT NULL DEFAULT '07:00',
	quiet_allow_critical INTEGER NOT NULL DEFAULT 1,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS syslog_sources (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	host TEXT NOT NULL,
	port INTEGER NOT NULL DEFAULT 22,
	username TEXT NOT NULL,
	auth_method TEXT NOT NULL DEFAULT 'password' CHECK (auth_method IN ('password', 'key')),
	password_enc TEXT NOT NULL DEFAULT '',
	ssh_key_enc TEXT NOT NULL DEFAULT '',
	ssh_host_key_fingerprint TEXT NOT NULL DEFAULT '',
	base_dir TEXT NOT NULL DEFAULT '/var/log/openwrt',
	file_pattern TEXT NOT NULL DEFAULT '{hostname}.log',
	poll_interval_sec INTEGER NOT NULL DEFAULT 10,
	enabled INTEGER NOT NULL DEFAULT 1,
	last_status TEXT NOT NULL DEFAULT 'pending',
	last_error TEXT NOT NULL DEFAULT '',
	last_sync_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS syslog_node_files (
	source_id TEXT NOT NULL REFERENCES syslog_sources(id) ON DELETE CASCADE,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	file_path TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'needs_path' CHECK (status IN ('matched', 'needs_path', 'excluded')),
	updated_at TEXT NOT NULL,
	PRIMARY KEY (source_id, node_id)
);

CREATE TABLE IF NOT EXISTS syslog_checkpoints (
	source_id TEXT NOT NULL REFERENCES syslog_sources(id) ON DELETE CASCADE,
	node_id TEXT NOT NULL,
	file_path TEXT NOT NULL,
	inode INTEGER NOT NULL DEFAULT 0,
	byte_offset INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (source_id, node_id, file_path)
);

CREATE TABLE IF NOT EXISTS syslog_host_aliases (
	id TEXT PRIMARY KEY,
	pattern TEXT NOT NULL UNIQUE,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS syslog_entries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	received_at TEXT NOT NULL,
	event_ts TEXT NOT NULL,
	node_id TEXT REFERENCES nodes(id) ON DELETE SET NULL,
	device_id TEXT REFERENCES devices(id) ON DELETE SET NULL,
	source_ip TEXT NOT NULL DEFAULT '',
	source_host TEXT NOT NULL DEFAULT '',
	facility INTEGER NOT NULL DEFAULT 1,
	severity INTEGER NOT NULL DEFAULT 6,
	app_name TEXT NOT NULL DEFAULT '',
	pid TEXT NOT NULL DEFAULT '',
	event_type TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	raw_line TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_syslog_received ON syslog_entries(received_at DESC);
CREATE INDEX IF NOT EXISTS idx_syslog_node_ts ON syslog_entries(node_id, received_at DESC);
CREATE INDEX IF NOT EXISTS idx_syslog_sev_ts ON syslog_entries(severity, received_at DESC);
CREATE INDEX IF NOT EXISTS idx_syslog_app_ts ON syslog_entries(app_name, received_at DESC);

CREATE VIRTUAL TABLE IF NOT EXISTS syslog_entries_fts USING fts5(
	message,
	app_name,
	source_host,
	content='syslog_entries',
	content_rowid='id'
);

CREATE TRIGGER IF NOT EXISTS trg_syslog_ai AFTER INSERT ON syslog_entries BEGIN
	INSERT INTO syslog_entries_fts(rowid, message, app_name, source_host)
	VALUES (new.id, new.message, new.app_name, new.source_host);
END;

CREATE TRIGGER IF NOT EXISTS trg_syslog_ad AFTER DELETE ON syslog_entries BEGIN
	INSERT INTO syslog_entries_fts(syslog_entries_fts, rowid, message, app_name, source_host)
	VALUES ('delete', old.id, old.message, old.app_name, old.source_host);
END;

CREATE TRIGGER IF NOT EXISTS trg_syslog_au AFTER UPDATE ON syslog_entries BEGIN
	INSERT INTO syslog_entries_fts(syslog_entries_fts, rowid, message, app_name, source_host)
	VALUES ('delete', old.id, old.message, old.app_name, old.source_host);
	INSERT INTO syslog_entries_fts(rowid, message, app_name, source_host)
	VALUES (new.id, new.message, new.app_name, new.source_host);
END;

CREATE TABLE IF NOT EXISTS alert_channels (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	provider TEXT NOT NULL CHECK (provider IN ('discord', 'pushover', 'ntfy', 'webhook')),
	config_encrypted TEXT NOT NULL,
	min_severity TEXT NOT NULL DEFAULT 'warning' CHECK (min_severity IN ('info', 'warning', 'critical')),
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS alert_rules (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL CHECK (category IN ('syslog', 'wan', 'node', 'dhcp', 'device')),
	severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info', 'warning', 'critical')),
	condition_json TEXT NOT NULL DEFAULT '{}',
	channel_ids_json TEXT NOT NULL DEFAULT '[]',
	cooldown_sec INTEGER NOT NULL DEFAULT 900,
	notify_recovery INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 0,
	is_builtin INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS alert_events (
	id TEXT PRIMARY KEY,
	rule_id TEXT REFERENCES alert_rules(id) ON DELETE SET NULL,
	rule_name TEXT NOT NULL DEFAULT '',
	scope_key TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'firing' CHECK (status IN ('firing', 'acknowledged', 'resolved')),
	severity TEXT NOT NULL DEFAULT 'warning',
	title TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	context_json TEXT NOT NULL DEFAULT '{}',
	fired_at TEXT NOT NULL,
	last_triggered_at TEXT NOT NULL,
	acknowledged_at TEXT,
	resolved_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_alert_events_status ON alert_events(status, last_triggered_at DESC);
CREATE INDEX IF NOT EXISTS idx_alert_events_rule_scope ON alert_events(rule_id, scope_key, status);

CREATE TABLE IF NOT EXISTS alert_deliveries (
	id TEXT PRIMARY KEY,
	alert_event_id TEXT NOT NULL REFERENCES alert_events(id) ON DELETE CASCADE,
	channel_id TEXT REFERENCES alert_channels(id) ON DELETE SET NULL,
	channel_name TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed')),
	attempts INTEGER NOT NULL DEFAULT 0,
	http_status INTEGER NOT NULL DEFAULT 0,
	error_message TEXT NOT NULL DEFAULT '',
	sent_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_alert_deliveries_event ON alert_deliveries(alert_event_id);
`,
	},
	{
		version: 8,
		sql: `
-- Phase 9 (PRD 0008): Per-device historical bandwidth tracking & counter state.
CREATE TABLE IF NOT EXISTS device_traffic_metrics (
	device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
	tier TEXT NOT NULL CHECK (tier IN ('raw', '5m', '1h')),
	bucket_ts TEXT NOT NULL,
	rx_bytes INTEGER NOT NULL DEFAULT 0,
	tx_bytes INTEGER NOT NULL DEFAULT 0,
	rx_bps REAL NOT NULL DEFAULT 0,
	tx_bps REAL NOT NULL DEFAULT 0,
	source TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (device_id, tier, bucket_ts)
);
CREATE INDEX IF NOT EXISTS idx_device_traffic_lookup ON device_traffic_metrics(device_id, tier, bucket_ts);
CREATE INDEX IF NOT EXISTS idx_device_traffic_prune ON device_traffic_metrics(tier, bucket_ts);

CREATE TABLE IF NOT EXISTS device_counter_state (
	device_id TEXT PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
	source TEXT NOT NULL DEFAULT '',
	last_rx_bytes INTEGER NOT NULL DEFAULT 0,
	last_tx_bytes INTEGER NOT NULL DEFAULT 0,
	last_ts TEXT NOT NULL
);
`,
	},
	{
		version: 9,
		sql: `
-- Phase 10 (PRD 0009): Tiered historical flow metrics for interactive Traffic Analysis Explorer.
CREATE TABLE IF NOT EXISTS traffic_flow_metrics (
	tier TEXT NOT NULL CHECK (tier IN ('5m', '1h')),
	bucket_ts TEXT NOT NULL,
	device_id TEXT NOT NULL DEFAULT '',
	vlan_id INTEGER NOT NULL DEFAULT 0,
	ssid TEXT NOT NULL DEFAULT '',
	connection_type TEXT NOT NULL DEFAULT '',
	node_id TEXT NOT NULL DEFAULT '',
	dst_ip TEXT NOT NULL DEFAULT '',
	dst_host TEXT NOT NULL DEFAULT '',
	asn_org TEXT NOT NULL DEFAULT '',
	country_code TEXT NOT NULL DEFAULT '',
	country_name TEXT NOT NULL DEFAULT '',
	proto TEXT NOT NULL DEFAULT '',
	dst_port INTEGER NOT NULL DEFAULT 0,
	app_label TEXT NOT NULL DEFAULT '',
	rx_bytes INTEGER NOT NULL DEFAULT 0,
	tx_bytes INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (tier, bucket_ts, device_id, dst_ip, proto, dst_port)
);
CREATE INDEX IF NOT EXISTS idx_traffic_flows_time ON traffic_flow_metrics(tier, bucket_ts);
CREATE INDEX IF NOT EXISTS idx_traffic_flows_device ON traffic_flow_metrics(tier, device_id, bucket_ts);
CREATE INDEX IF NOT EXISTS idx_traffic_flows_dst ON traffic_flow_metrics(tier, dst_ip, bucket_ts);
CREATE INDEX IF NOT EXISTS idx_traffic_flows_vlan ON traffic_flow_metrics(tier, vlan_id, bucket_ts);
`,
	},
	{
		version: 10,
		sql: `
-- Opt-in periodic auto-update settings for offline MAC OUI and GeoIP/ASN databases.
ALTER TABLE device_settings ADD COLUMN auto_update_oui INTEGER NOT NULL DEFAULT 0;
ALTER TABLE device_settings ADD COLUMN oui_update_days INTEGER NOT NULL DEFAULT 30;
ALTER TABLE metrics_settings ADD COLUMN auto_update_geoip INTEGER NOT NULL DEFAULT 0;
ALTER TABLE metrics_settings ADD COLUMN geoip_update_days INTEGER NOT NULL DEFAULT 30;
`,
	},
	{
		version: 11,
		sql: `
-- Optional management / login URL on connected devices and topology devices.
ALTER TABLE devices ADD COLUMN management_url TEXT NOT NULL DEFAULT '';
ALTER TABLE topology_devices ADD COLUMN management_url TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 12,
		sql: `
-- Phase 11 (PRD 0010): Wi-Fi Health telemetry, 802.11r/k/v metadata, and client roaming log.
ALTER TABLE wireless_vifs ADD COLUMN mobility_domain TEXT NOT NULL DEFAULT '';
ALTER TABLE wireless_vifs ADD COLUMN ft_over_ds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE wireless_vifs ADD COLUMN ft_psk_generate_local INTEGER NOT NULL DEFAULT 0;
ALTER TABLE wireless_vifs ADD COLUMN ieee80211k INTEGER NOT NULL DEFAULT 0;
ALTER TABLE wireless_vifs ADD COLUMN ieee80211v INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS wifi_radio_metrics (
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	radio_name TEXT NOT NULL,
	ifname TEXT NOT NULL DEFAULT '',
	band TEXT NOT NULL DEFAULT '',
	channel TEXT NOT NULL DEFAULT '',
	channel_width TEXT NOT NULL DEFAULT '',
	tx_power_dbm INTEGER NOT NULL DEFAULT 0,
	noise_dbm INTEGER NOT NULL DEFAULT 0,
	busy_pct REAL NOT NULL DEFAULT 0,
	rx_busy_pct REAL NOT NULL DEFAULT 0,
	tx_busy_pct REAL NOT NULL DEFAULT 0,
	client_count INTEGER NOT NULL DEFAULT 0,
	avg_signal_dbm REAL NOT NULL DEFAULT 0,
	weak_client_count INTEGER NOT NULL DEFAULT 0,
	bucket_ts TEXT NOT NULL,
	PRIMARY KEY (node_id, radio_name, bucket_ts)
);
CREATE INDEX IF NOT EXISTS idx_wifi_radio_metrics_ts ON wifi_radio_metrics(bucket_ts);

CREATE TABLE IF NOT EXISTS wifi_roaming_events (
	id TEXT PRIMARY KEY,
	device_id TEXT NOT NULL DEFAULT '',
	mac TEXT NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	ssid TEXT NOT NULL DEFAULT '',
	from_node_id TEXT NOT NULL DEFAULT '',
	from_node_name TEXT NOT NULL DEFAULT '',
	from_bssid TEXT NOT NULL DEFAULT '',
	from_band TEXT NOT NULL DEFAULT '',
	from_channel TEXT NOT NULL DEFAULT '',
	from_signal_dbm INTEGER NOT NULL DEFAULT 0,
	to_node_id TEXT NOT NULL DEFAULT '',
	to_node_name TEXT NOT NULL DEFAULT '',
	to_bssid TEXT NOT NULL DEFAULT '',
	to_band TEXT NOT NULL DEFAULT '',
	to_channel TEXT NOT NULL DEFAULT '',
	to_signal_dbm INTEGER NOT NULL DEFAULT 0,
	roamed_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wifi_roaming_ts ON wifi_roaming_events(roamed_at);
CREATE INDEX IF NOT EXISTS idx_wifi_roaming_device ON wifi_roaming_events(device_id, roamed_at);
`,
	},
	{
		version: 13,
		sql: `
-- Silenced Wi-Fi RF / 802.11r advisor recommendations with user-provided reason (PRD 0010).
CREATE TABLE IF NOT EXISTS wifi_silenced_recommendations (
	rec_id TEXT PRIMARY KEY,
	title TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	silenced_at TEXT NOT NULL
);
`,
	},
	{
		version: 14,
		sql: `
-- Track whether a client roaming event used 802.11r Fast Transition ("ft_80211r") or standard re-auth ("standard").
ALTER TABLE wifi_roaming_events ADD COLUMN roam_type TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 15,
		sql: `
-- DNS Query Visibility: parsed dnsmasq queries, outcomes, upstreams, and top-domain analytics (PRD 0011).
CREATE TABLE IF NOT EXISTS dns_queries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	queried_at TEXT NOT NULL,
	node_id TEXT NOT NULL DEFAULT '',
	node_name TEXT NOT NULL DEFAULT '',
	client_ip TEXT NOT NULL DEFAULT '',
	device_id TEXT NOT NULL DEFAULT '',
	device_name TEXT NOT NULL DEFAULT '',
	domain TEXT NOT NULL,
	query_type TEXT NOT NULL DEFAULT 'A',
	action TEXT NOT NULL DEFAULT 'unknown',
	upstream TEXT NOT NULL DEFAULT '',
	answer TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_dns_queries_ts ON dns_queries(queried_at);
CREATE INDEX IF NOT EXISTS idx_dns_queries_domain ON dns_queries(domain, queried_at);
CREATE INDEX IF NOT EXISTS idx_dns_queries_client ON dns_queries(client_ip, queried_at);
CREATE INDEX IF NOT EXISTS idx_dns_queries_action ON dns_queries(action, queried_at);
`,
	},
	{
		version: 16,
		sql: `
-- Scheduled & on-demand WAN Speed Tests history (PRD 0013).
CREATE TABLE IF NOT EXISTS wan_speed_tests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	tested_at TEXT NOT NULL,
	trigger TEXT NOT NULL DEFAULT 'manual',
	download_mbps REAL NOT NULL DEFAULT 0,
	upload_mbps REAL NOT NULL DEFAULT 0,
	ping_ms REAL NOT NULL DEFAULT 0,
	jitter_ms REAL NOT NULL DEFAULT 0,
	server_name TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'ok',
	error_message TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_wan_speed_tests_ts ON wan_speed_tests(tested_at);

CREATE TABLE IF NOT EXISTS wan_speed_test_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	enabled INTEGER NOT NULL DEFAULT 0,
	interval_hours INTEGER NOT NULL DEFAULT 6,
	updated_at TEXT NOT NULL DEFAULT ''
);
`,
	},
	{
		version: 17,
		sql: `
-- Watched Devices: mark critical devices for uptime monitoring, dashboard widget, and offline alerting (PRD 0014).
ALTER TABLE devices ADD COLUMN watched INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_devices_watched ON devices(watched, status);
`,
	},
	{
		version: 18,
		sql: `
-- Allow declining/dismissing watched-device suggestions per device (PRD 0014).
ALTER TABLE devices ADD COLUMN watch_suggestion_dismissed INTEGER NOT NULL DEFAULT 0;
`,
	},
	{
		version: 19,
		sql: `
-- Configurable watched-device suggestion keywords (PRD 0014).
ALTER TABLE device_settings ADD COLUMN watch_keywords TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 20,
		sql: `
-- LAN-only OpenWRT Nginx Manager settings & optional 3rd-party Nginx UI link (PRD 0015).
CREATE TABLE IF NOT EXISTS nginx_manager_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	default_node_id TEXT NOT NULL DEFAULT '',
	external_ui_url TEXT NOT NULL DEFAULT '',
	external_ui_label TEXT NOT NULL DEFAULT 'Nginx UI',
	updated_at TEXT NOT NULL DEFAULT ''
);
`,
	},
}
