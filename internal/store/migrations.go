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
}
