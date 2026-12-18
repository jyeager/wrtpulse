export type TransportType = 'ssh' | 'ubus';

export interface NodeFacts {
  node_id: string;
  hostname: string;
  model: string;
  board_name: string;
  target: string;
  release_version: string;
  release_revision: string;
  kernel_version: string;
  uptime_sec: number;
  inferred_role: string;
  mac_addresses: string[];
  nf_conntrack_acct?: boolean;
  flow_offloading?: boolean;
  warnings: string[];
  updated_at: string;
}

export interface OpenWRTNode {
  id: string;
  display_name: string;
  host: string;
  transport: TransportType;
  port: number;
  use_tls: boolean;
  tls_skip_verify: boolean;
  username: string;
  auth_method: 'password' | 'key';
  has_password: boolean;
  has_ssh_key: boolean;
  ssh_host_key_fingerprint?: string;
  role_override?: string;
  port_count: number;
  icon?: string;
  tags: string[];
  notes?: string;
  source: 'ui' | 'seed';
  status: 'pending' | 'online' | 'offline' | 'error';
  last_error?: string;
  last_discovered_at?: string;
  created_at: string;
  updated_at: string;
  facts?: NodeFacts;
}

export interface NodeInput {
  display_name: string;
  host: string;
  transport: TransportType;
  port?: number;
  use_tls?: boolean;
  tls_skip_verify?: boolean;
  username: string;
  auth_method: 'password' | 'key';
  password?: string;
  ssh_key?: string;
  role_override?: string;
  port_count?: number;
  icon?: string;
  tags: string[];
  notes?: string;
}

export interface VLANPort {
  port_name: string;
  tagged: boolean;
  pvid: boolean;
}

export interface VLAN {
  id: string;
  node_id: string;
  vlan_id: number;
  name: string;
  bridge_name?: string;
  interface_name?: string;
  subnet_cidr?: string;
  gateway_ip?: string;
  firewall_zone?: string;
  trusted_internal: boolean;
  ports: VLANPort[];
  updated_at: string;
}

export interface DHCPServer {
  id: string;
  node_id?: string;
  vlan_id?: number;
  subnet_cidr?: string;
  server_ip: string;
  server_mac?: string;
  source_type: string;
  expected: boolean;
  notes?: string;
  updated_at: string;
}

export interface DHCPPool {
  id: string;
  node_id: string;
  vlan_id?: number;
  interface_name: string;
  enabled: boolean;
  start_offset: number;
  limit_count: number;
  lease_time: string;
  dhcpv6_mode?: string;
  ra_mode?: string;
  static_leases_count: number;
  relay_target?: string;
  updated_at: string;
}

export interface WirelessRadio {
  id: string;
  node_id: string;
  name: string;
  band: string;
  hw_mode?: string;
  channel?: string;
  channel_width?: string;
  tx_power_dbm?: number;
  country?: string;
  disabled: boolean;
  updated_at: string;
}

export interface WirelessVIF {
  id: string;
  node_id: string;
  radio_name: string;
  ifname?: string;
  ssid: string;
  bssid?: string;
  mode: string;
  encryption?: string;
  hidden: boolean;
  disabled: boolean;
  network_name?: string;
  vlan_id?: number;
  roaming_80211r: boolean;
  mobility_domain?: string;
  ft_over_ds?: boolean;
  ft_psk_generate_local?: boolean;
  ieee80211k?: boolean;
  ieee80211v?: boolean;
  mesh_id?: string;
  updated_at: string;
}

export interface TopologyDevice {
  id: string;
  name: string;
  device_type: string;
  category: 'infrastructure' | 'wired_endpoint';
  linked_device_id?: string;
  manufacturer?: string;
  model?: string;
  port_count?: number;
  icon?: string;
  ip_address?: string;
  mac_address?: string;
  location?: string;
  vlan_ids: number[];
  notes?: string;
  management_url?: string;
  created_at: string;
  updated_at: string;
}

export interface TopologyDeviceInput {
  name: string;
  device_type: string;
  category: 'infrastructure' | 'wired_endpoint';
  linked_device_id?: string;
  manufacturer?: string;
  model?: string;
  port_count?: number;
  icon?: string;
  ip_address?: string;
  mac_address?: string;
  location?: string;
  vlan_ids: number[];
  notes?: string;
  management_url?: string;
}

export interface TopologyLink {
  id: string;
  source_kind: 'node' | 'topology_device';
  source_id: string;
  source_port?: string;
  target_kind: 'node' | 'topology_device';
  target_id: string;
  target_port?: string;
  medium: string;
  vlan_ids: number[];
  speed_mbps?: number;
  path_role: string;
  confidence: string;
  evidence?: string;
  manual_override: boolean;
  suppressed: boolean;
  label?: string;
  updated_at: string;
}

export interface TopologyLinkInput {
  source_kind: 'node' | 'topology_device';
  source_id: string;
  source_port?: string;
  target_kind: 'node' | 'topology_device';
  target_id: string;
  target_port?: string;
  medium: string;
  vlan_ids: number[];
  speed_mbps?: number;
  path_role?: string;
  confidence?: string;
  evidence?: string;
  manual_override?: boolean;
  suppressed?: boolean;
  label?: string;
  replace_conflicting?: boolean;
}

export interface EnvironmentChange {
  id: string;
  entity_type: string;
  entity_id: string;
  change_type: string;
  summary: string;
  detected_at: string;
}

export interface TopologyPosition {
  x: number;
  y: number;
}

export interface TopologyLayout {
  roster_signature: string;
  positions: Record<string, TopologyPosition>;
  updated_at?: string;
}

export interface EnvironmentSnapshot {
  loaded_at: string;
  nodes: OpenWRTNode[];
  vlans: VLAN[];
  dhcp_servers: DHCPServer[];
  dhcp_pools: DHCPPool[];
  wireless_radios: WirelessRadio[];
  wireless_vifs: WirelessVIF[];
  topology_devices: TopologyDevice[];
  topology_links: TopologyLink[];
  topology_layout?: TopologyLayout;
}

export interface NodeTestResult {
  reachable: boolean;
  hostname?: string;
  model?: string;
  release_version?: string;
  ssh_host_key_fingerprint?: string;
  latency_ms: number;
  error?: string;
}

export interface NodeDiscoverResult {
  node_id: string;
  display_name: string;
  status: string;
  warnings: string[];
  changes: EnvironmentChange[];
  error?: string;
  duration_ms: number;
}

export interface AuthMe {
  zone: 'internal' | 'external';
  authenticated: boolean;
  role: 'anonymous' | 'viewer' | 'admin';
  can_edit: boolean;
  read_only: boolean;
  auth_configured: boolean;
  bootstrap_mode: boolean;
  external_url?: string;
  user_email?: string;
  user_name?: string;
  provider?: string;
  providers?: {
    oidc_enabled: boolean;
    github_enabled: boolean;
    breakglass_enabled: boolean;
  };
}

export interface AuthSettings {
  auth_configured: boolean;
  trusted_proxies: string[];
  internal_cidrs: string[];
  untrusted_vlan_ids: number[];
  external_url?: string;
  session_idle_sec: number;
  session_max_sec: number;
  oidc_enabled: boolean;
  oidc_issuer_url?: string;
  oidc_client_id?: string;
  oidc_has_secret: boolean;
  oidc_scopes?: string;
  oidc_groups_claim?: string;
  github_enabled: boolean;
  github_client_id?: string;
  github_has_secret: boolean;
  breakglass_enabled: boolean;
  breakglass_username?: string;
  breakglass_has_password: boolean;
  updated_at: string;
}

export interface AuthSettingsResponse {
  settings: AuthSettings;
  oidc_redirect_uri: string;
  github_redirect_uri: string;
}

export interface AuthSettingsUpdate {
  trusted_proxies: string[];
  internal_cidrs: string[];
  untrusted_vlan_ids?: number[];
  external_url: string;
  session_idle_sec: number;
  session_max_sec: number;
  oidc_enabled: boolean;
  oidc_issuer_url: string;
  oidc_client_id: string;
  oidc_client_secret?: string;
  oidc_scopes: string;
  oidc_groups_claim: string;
  github_enabled: boolean;
  github_client_id: string;
  github_client_secret?: string;
  breakglass_enabled: boolean;
  breakglass_username: string;
  breakglass_password?: string;
}

export interface AuthAllowlistEntry {
  id: string;
  provider: 'any' | 'oidc' | 'github';
  match_type: 'email' | 'subject' | 'username' | 'group';
  match_value: string;
  role: 'viewer' | 'admin';
  notes?: string;
  created_at: string;
  updated_at: string;
}

export interface AuthSessionItem {
  id: string;
  user_email: string;
  user_name?: string;
  provider: string;
  role: 'admin' | 'viewer';
  created_ip?: string;
  user_agent?: string;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
  current?: boolean;
}

export interface EncryptionKeyStatus {
  source: 'docker_secret' | 'env' | 'data_keyfile' | 'memory' | string;
  key_path: string;
  fingerprint: string;
  algorithm: string;
  separated_from_db: boolean;
}

export interface EncryptionKeyBackup {
  master_key_base64: string;
  fingerprint: string;
  source: string;
  algorithm: string;
  filename: string;
}

export interface BackupCategory {
  id: string;
  label: string;
  description: string;
  default_include: boolean;
  tables: string[];
}

export interface BackupCategoryPreview {
  id: string;
  label: string;
  description: string;
  included: boolean;
  total_rows: number;
  table_counts: Record<string, number>;
}

export interface BackupInspectResult {
  format_version: number;
  schema_version: number;
  current_schema_version: number;
  compatible: boolean;
  created_at: string;
  key_mode: string;
  source_key_fingerprint: string;
  same_master_key: boolean;
  redacted: boolean;
  categories: BackupCategoryPreview[];
  warnings: string[];
}

export interface BackupRestoreResult {
  restored_categories: string[];
  table_counts: Record<string, number>;
  total_rows: number;
  safety_snapshot_path?: string;
  redacted: boolean;
  auth_configured: boolean;
}

export interface SystemVersionInfo {
  version: string;
  commit: string;
  build_time: string;
  repo_url: string;
}

export interface GitHubUpdateCheck {
  current_version: string;
  current_commit: string;
  latest_commit: string;
  latest_message: string;
  latest_date: string;
  latest_url: string;
  update_available: boolean;
  update_command: string;
}

export interface SystemUpdateStatus {
  state: 'idle' | 'queued' | 'fetching' | 'snapshotting' | 'pulling' | 'rebuilding' | 'verifying' | 'completed' | 'rolled_back' | 'error' | string;
  message?: string;
  target_ref?: string;
  requested_by?: string;
  started_at?: string;
  updated_at?: string;
  from_commit?: string;
  to_commit?: string;
  step_index?: number;
  total_steps?: number;
  progress_pct?: number;
  log_tail?: string[];
  watcher_active: boolean;
  pending_request: boolean;
}

export interface AuthAuditEntry {
  id: string;
  ts: string;
  event_type: string;
  client_ip?: string;
  zone?: string;
  actor?: string;
  details?: string;
}

export interface ReverseProxyConfig {
  node_id: string;
  dns_hostname: string;
  external_port: number;
  upstream_url: string;
  tls_mode: 'acme_dns' | 'custom_pem';
  acme_staging: boolean;
  acme_dns_provider?: string;
  has_acme_dns_env: boolean;
  has_custom_cert: boolean;
  has_custom_key: boolean;
  tls_cert_expires_at?: string;
  ddns_enabled: boolean;
  ddns_provider?: string;
  ddns_service_name?: string;
  has_ddns_config: boolean;
  deploy_status: string;
  last_deployed_at?: string;
  last_checked_at?: string;
  last_error?: string;
  updated_at: string;
}

export interface ReverseProxyConfigUpdate {
  node_id: string;
  dns_hostname: string;
  external_port: number;
  upstream_url: string;
  tls_mode: 'acme_dns' | 'custom_pem';
  acme_staging: boolean;
  acme_dns_provider: string;
  acme_dns_env?: string;
  custom_cert_pem?: string;
  custom_key_pem?: string;
  ddns_enabled: boolean;
  ddns_provider: string;
  ddns_service_name: string;
  ddns_config?: string;
}

export interface ReverseProxyPreflight {
  node_id: string;
  node_name: string;
  node_host: string;
  package_manager: string;
  overlay_free_kb: number;
  overlay_sufficient: boolean;
  nginx_ssl_installed: boolean;
  acme_installed: boolean;
  acme_dnsapi_installed: boolean;
  ddns_installed: boolean;
  existing_ddns_services: string[];
  uhttpd_listening: boolean;
  external_port_in_use: boolean;
  ready: boolean;
  warnings: string[];
}

export interface ReverseProxyPreview {
  external_url: string;
  nginx_config: string;
  firewall_commands: string[];
  acme_commands?: string[];
  ddns_commands?: string[];
  install_script: string;
  uninstall_script: string;
  warnings?: string[];
}

export interface ReverseProxyVerify {
  external_url: string;
  dns_resolved_ips: string[];
  dns_ok: boolean;
  health_ok: boolean;
  health_status_code?: number;
  cert_subject?: string;
  cert_issuer?: string;
  cert_expires_at?: string;
  cert_days_left?: number;
  checked_at: string;
  error?: string;
}

export interface ReverseProxyDeployStep {
  step_id: string;
  title: string;
  step_index: number;
  total_steps: number;
  status: 'pending' | 'running' | 'done' | 'failed';
  output?: string;
  error?: string;
  duration_ms?: number;
}

export interface ReverseProxyDeployResult {
  status: 'deployed' | 'failed';
  failed_step?: string;
  error?: string;
  steps: ReverseProxyDeployStep[];
  output?: string;
}

export interface DeviceAddress {
  id: string;
  device_interface_id: string;
  ip_address: string;
  ip_version: number;
  address_mode: 'dhcp_dynamic' | 'dhcp_static' | 'static_manual' | 'external_dhcp' | 'unknown';
  dhcp_server_id?: string;
  lease_start_at?: string;
  lease_end_at?: string;
  lease_start_estimated: boolean;
  is_active: boolean;
  last_seen_at: string;
}

export interface DeviceInterface {
  id: string;
  device_id: string;
  mac: string;
  oui_vendor?: string;
  is_randomized_mac: boolean;
  hostname?: string;
  connection_type: 'wired' | 'wireless' | 'unknown';
  node_id?: string;
  node_name?: string;
  interface_name?: string;
  vlan_id?: number;
  vlan_name?: string;
  wireless_vif_id?: string;
  ssid?: string;
  bssid?: string;
  signal_dbm?: number;
  band?: string;
  channel?: string;
  tx_rate_mbps?: number;
  rx_rate_mbps?: number;
  inactive_ms?: number;
  status: 'online' | 'offline';
  first_seen_at: string;
  last_seen_at: string;
  last_synced_at: string;
  addresses: DeviceAddress[];
}

export interface ConnectedDevice {
  id: string;
  custom_name?: string;
  display_name: string;
  category: string;
  notes?: string;
  management_url?: string;
  status: 'online' | 'offline' | 'archived';
  archive_exempt: boolean;
  watched?: boolean;
  watch_suggestion_dismissed?: boolean;
  first_seen_at: string;
  last_seen_at: string;
  archived_at?: string;
  created_at: string;
  updated_at: string;
  interfaces: DeviceInterface[];
}

export interface DeviceMergeSuggestion {
  id: string;
  device_a_id: string;
  device_a_name?: string;
  device_b_id: string;
  device_b_name?: string;
  reason: string;
  status: string;
  created_at: string;
}

export interface DeviceSettings {
  sync_interval_sec: number;
  archive_after_days: number;
  archive_randomized_days: number;
  traffic_poll_sec: number;
  auto_update_oui?: boolean;
  oui_update_days?: number;
  watch_keywords?: string[];
  updated_at?: string;
}

export interface PathHop {
  index: number;
  kind: 'device' | 'node' | 'topology_device' | 'wan';
  id: string;
  label: string;
  detail?: string;
  medium?: string;
  link_id?: string;
  vlan_ids?: number[];
}

export interface InterfaceWANPath {
  interface_id: string;
  mac: string;
  connection_type: string;
  complete: boolean;
  note?: string;
  hops: PathHop[];
  highlight_node_ids: string[];
  highlight_device_ids: string[];
  highlight_link_ids: string[];
  alternate_link_ids?: string[];
}

export interface DeviceWANPathResult {
  device_id: string;
  display_name: string;
  paths: InterfaceWANPath[];
}

export interface TrafficSample {
  ts: string;
  rx_bps: number;
  tx_bps: number;
  rx_pps: number;
  tx_pps: number;
  total_rx_bytes: number;
  total_tx_bytes: number;
  source: string;
  gateway_node_id?: string;
  gateway_node_name?: string;
  gateway_transport?: string;
  conntrack_acct_enabled?: boolean;
  flow_offloading_enabled?: boolean;
  notice?: string;
}

export interface UsageTrackerStatus {
  gateway_node_id?: string;
  gateway_node_name?: string;
  gateway_transport?: string;
  nlbwmon_installed: boolean;
  nlbwmon_running: boolean;
  active_source: 'nlbwmon' | 'fallback' | 'unavailable' | string;
  can_install: boolean;
  tracked_devices: number;
  poll_interval_sec: number;
  install_command: string;
}

export interface DeviceTrafficPoint {
  ts: string;
  rx_bytes: number;
  tx_bytes: number;
  rx_bps: number;
  tx_bps: number;
  source: string;
}

export interface DeviceTrafficHistoryResponse {
  device_id: string;
  range: string;
  tier: string;
  generated_at: string;
  active_source: string;
  total_rx_bytes: number;
  total_tx_bytes: number;
  peak_rx_bps: number;
  peak_tx_bps: number;
  tracker_status: UsageTrackerStatus;
  series: DeviceTrafficPoint[];
}

export interface UsageInstallResult {
  installed: boolean;
  running: boolean;
  output: string;
  status: UsageTrackerStatus;
}

export interface OUIStatus {
  source: 'bundled' | 'custom';
  entry_count: number;
  updated_at: string;
  custom_path?: string;
}

export interface DeviceSyncSummary {
  synced_at: string;
  nodes_polled: number;
  nodes_failed: number;
  active_clients: number;
  marked_offline: number;
  archived_count: number;
  duration_ms: number;
  warnings?: string[];
}

// Phase 5: System & Node Metrics, Offline GeoIP & External Connections (PRD 0003)
export interface WANStatusSnapshot {
  node_id: string;
  wan_ifname: string;
  status: string;
  proto?: string;
  ipv4?: string;
  ipv6?: string;
  gateway_ip?: string;
  uptime_sec: number;
  updated_at: string;
}

export interface TrafficBucket {
  ts: string;
  rx_bps: number;
  tx_bps: number;
  rx_bytes: number;
  tx_bytes: number;
}

export interface TrafficBreakdownRow {
  key: string;
  label: string;
  kind?: string;
  vlan_id?: number;
  ssid?: string;
  rx_bps: number;
  tx_bps: number;
  peak_rx_bps: number;
  peak_tx_bps: number;
  rx_bytes_sum: number;
  tx_bytes_sum: number;
  rx_errors?: number;
  tx_errors?: number;
}

export interface WANLatencyPoint {
  target: string;
  label?: string;
  tier: string;
  bucket_ts: string;
  rtt_avg_ms: number;
  rtt_min_ms: number;
  rtt_max_ms: number;
  jitter_ms: number;
  packet_loss_pct: number;
  samples: number;
}

export interface LatencyTargetSummary {
  target: string;
  label: string;
  current_rtt_ms: number;
  avg_rtt_ms: number;
  min_rtt_ms: number;
  max_rtt_ms: number;
  jitter_ms: number;
  packet_loss_pct: number;
  series: WANLatencyPoint[];
}

export interface ClientCountPoint {
  ts: string;
  wifi: number;
  wired: number;
  total: number;
}

export interface NodeHealthSummary {
  node_id: string;
  display_name: string;
  host: string;
  role: string;
  status: string;
  load_1m: number;
  load_5m: number;
  load_15m: number;
  cpu_pct: number;
  mem_used_pct: number;
  mem_used_bytes: number;
  mem_total_bytes: number;
  uptime_sec: number;
  temp_c?: number;
  clients_wifi: number;
  clients_wired: number;
  has_metrics: boolean;
  updated_at?: string;
}

export interface TrafficTimelinePoint {
  ts: string;
  rx_bytes: number;
  tx_bytes: number;
  rx_bps: number;
  tx_bps: number;
}

export interface TrafficBreakdownItem {
  key: string;
  label: string;
  sublabel?: string;
  device_id?: string;
  vlan_id?: number;
  country_code?: string;
  connection_type?: string;
  rx_bytes: number;
  tx_bytes: number;
  total_bytes: number;
  share_pct: number;
  flow_count: number;
}

export interface TrafficAnalysisResult {
  start: string;
  end: string;
  tier: string;
  group_by: string;
  direction: string;
  total_rx_bytes: number;
  total_tx_bytes: number;
  total_bytes: number;
  flow_count: number;
  timeline: TrafficTimelinePoint[];
  breakdown: TrafficBreakdownItem[];
}

export interface TopDeviceUsage {
  device_id: string;
  display_name: string;
  status: string;
  category: string;
  connection_type: string;
  vlan_id: number;
  rx_bytes: number;
  tx_bytes: number;
  total_bytes: number;
  peak_rx_bps: number;
  peak_tx_bps: number;
  source: string;
}

export interface OverviewMetrics {
  range: string;
  tier: string;
  generated_at: string;
  wan_status: WANStatusSnapshot[];
  wan_reachability: 'healthy' | 'degraded' | 'down' | 'unknown';
  current_wan_rx_bps: number;
  current_wan_tx_bps: number;
  peak_wan_rx_bps: number;
  peak_wan_tx_bps: number;
  total_wan_rx_bytes: number;
  total_wan_tx_bytes: number;
  wan_traffic_series: TrafficBucket[];
  wan_latency: LatencyTargetSummary[];
  vlan_traffic: TrafficBreakdownRow[];
  ssid_traffic: TrafficBreakdownRow[];
  wired_traffic: TrafficBreakdownRow;
  online_total: number;
  online_wifi: number;
  online_wired: number;
  client_series: ClientCountPoint[];
  node_health?: NodeHealthSummary[];
  top_inbound_devices?: TopDeviceUsage[];
  top_outbound_devices?: TopDeviceUsage[];
}

export interface NodeHealthPoint {
  node_id: string;
  tier: string;
  bucket_ts: string;
  load_1m: number;
  load_5m: number;
  load_15m: number;
  cpu_pct: number;
  mem_used_bytes: number;
  mem_total_bytes: number;
  uptime_sec: number;
  temp_c?: number;
  clients_wifi: number;
  clients_wired: number;
}

export interface NodeMetricsDetail {
  node_id: string;
  node_name: string;
  range: string;
  tier: string;
  latest_health?: NodeHealthPoint;
  health_series: NodeHealthPoint[];
  interfaces: TrafficBreakdownRow[];
  vlan_traffic: TrafficBreakdownRow[];
  ssid_traffic: TrafficBreakdownRow[];
}

export interface GeoIPStatus {
  city_loaded: boolean;
  asn_loaded: boolean;
  city_type?: string;
  city_build_at?: string;
  city_file_size?: number;
  asn_type?: string;
  asn_build_at?: string;
  asn_file_size?: number;
  geoip_dir?: string;
}

export interface ExternalSourceDevice {
  device_id?: string;
  display_name: string;
  ip: string;
}

export interface ExternalConnection {
  remote_ip: string;
  hostname?: string;
  country_code?: string;
  country_name?: string;
  city?: string;
  lat?: number;
  lon?: number;
  has_coords: boolean;
  asn?: number;
  as_org?: string;
  protocols: string[];
  ports: number[];
  flow_count: number;
  rx_bytes: number;
  tx_bytes: number;
  rx_bps: number;
  tx_bps: number;
  source_devices: ExternalSourceDevice[];
  state: 'active' | 'fading';
  first_seen_at: string;
  last_active_at: string;
  fading_since?: string;
  closed_ago_sec?: number;
  fade_progress: number;
}

export interface ExternalConnectionsSnapshot {
  ts: string;
  fade_ttl_sec: number;
  geoip_status: GeoIPStatus;
  home_lat?: number;
  home_lon?: number;
  home_label?: string;
  gateway_node_id?: string;
  gateway_node_name?: string;
  conntrack_acct_enabled?: boolean;
  active_count: number;
  fading_count: number;
  connections: ExternalConnection[];
  notice?: string;
}

export interface LatencyTarget {
  target: string;
  label: string;
  enabled: boolean;
}

export interface MetricsSettings {
  poll_interval_sec: number;
  latency_targets: LatencyTarget[];
  external_fade_sec: number;
  home_lat: number;
  home_lon: number;
  home_label?: string;
  auto_update_geoip?: boolean;
  geoip_update_days?: number;
  updated_at?: string;
}

export interface WiFiRadioHealthSummary {
  node_id: string;
  node_name: string;
  radio_name: string;
  ifname?: string;
  band: string;
  channel: string;
  channel_width?: string;
  tx_power_dbm: number;
  noise_dbm: number;
  busy_pct: number;
  rx_busy_pct: number;
  tx_busy_pct: number;
  client_count: number;
  avg_signal_dbm: number;
  weak_client_count: number;
  is_mesh?: boolean;
  mesh_id?: string;
  disabled: boolean;
  has_telemetry: boolean;
  updated_at?: string;
}

export interface WiFiRadioMetric {
  node_id: string;
  radio_name: string;
  ifname?: string;
  band: string;
  channel?: string;
  channel_width?: string;
  tx_power_dbm: number;
  noise_dbm: number;
  busy_pct: number;
  rx_busy_pct: number;
  tx_busy_pct: number;
  client_count: number;
  avg_signal_dbm: number;
  weak_client_count: number;
  bucket_ts: string;
}

export interface WiFiRoamingEvent {
  id: string;
  device_id?: string;
  mac: string;
  display_name?: string;
  ssid: string;
  from_node_id?: string;
  from_node_name?: string;
  from_bssid?: string;
  from_band?: string;
  from_channel?: string;
  from_signal_dbm?: number;
  to_node_id?: string;
  to_node_name?: string;
  to_bssid?: string;
  to_band?: string;
  to_channel?: string;
  to_signal_dbm?: number;
  roam_type?: 'ft_80211r' | 'standard' | '';
  roamed_at: string;
}

export interface WiFiRecommendation {
  id: string;
  category: 'channel' | 'txpower' | 'roaming_80211r';
  severity: 'critical' | 'warning' | 'info' | 'good';
  title: string;
  summary: string;
  node_name?: string;
  radio_name?: string;
  ssid?: string;
  band?: string;
  action?: string;
  uci_snippet?: string[];
  silenced?: boolean;
  silenced_reason?: string;
  silenced_at?: string;
}

export interface WiFiNeighborAP {
  node_id: string;
  node_name: string;
  ifname: string;
  bssid: string;
  ssid: string;
  band: string;
  channel: number;
  frequency_mhz?: number;
  signal_dbm: number;
  is_own_ap?: boolean;
  peer_node_id?: string;
  peer_node_name?: string;
}

export interface SSIDRoamingSummary {
  ssid: string;
  node_ids: string[];
  node_names: string[];
  ap_count: number;
  vif_count: number;
  bands: string[];
  encryption: string;
  is_psk: boolean;
  is_iot: boolean;
  recommended: boolean;
  status: 'enabled' | 'partial' | 'disabled' | 'single_ap';
  status_reason: string;
  enabled_80211r_count: number;
  enabled_80211k_count: number;
  enabled_80211v_count: number;
  ft_local_count: number;
  mobility_domains?: string[];
  target_mobility_domain: string;
}

export interface RoamingSetupNodeResult {
  node_id: string;
  node_name: string;
  updated_sections?: string[];
  success: boolean;
  error?: string;
}

export interface RoamingSetupResult {
  ssid: string;
  mobility_domain: string;
  is_psk: boolean;
  nodes: RoamingSetupNodeResult[];
}

export interface WiFiHealthResponse {
  range: string;
  generated_at: string;
  radios: WiFiRadioHealthSummary[];
  history: WiFiRadioMetric[];
  roaming_events: WiFiRoamingEvent[];
  roaming_ssids?: SSIDRoamingSummary[];
  recommendations: WiFiRecommendation[];
  neighbors: WiFiNeighborAP[];
  own_ap_signals?: WiFiNeighborAP[];
  last_scan_at?: string;
}

export interface DNSQueryRecord {
  id: number;
  queried_at: string;
  node_id?: string;
  node_name?: string;
  client_ip: string;
  device_id?: string;
  device_name?: string;
  domain: string;
  query_type: string;
  action: 'forwarded' | 'cached' | 'blocked' | 'nxdomain' | 'local' | 'unknown';
  upstream?: string;
  answer?: string;
}

export interface DNSTimeBucket {
  bucket_ts: string;
  total: number;
  forwarded: number;
  cached: number;
  blocked: number;
  nxdomain: number;
}

export interface DNSDomainStat {
  domain: string;
  count: number;
  unique_clients: number;
  cached_count: number;
  blocked_count: number;
  nxdomain_count: number;
}

export interface DNSClientStat {
  client_ip: string;
  device_id?: string;
  device_name?: string;
  count: number;
  unique_domains: number;
  blocked_count: number;
}

export interface DNSKeyCount {
  key: string;
  count: number;
}

export interface DNSAnalyticsSummary {
  total_queries: number;
  unique_domains: number;
  unique_clients: number;
  cached_count: number;
  forwarded_count: number;
  blocked_count: number;
  nxdomain_count: number;
  local_count: number;
  cache_hit_pct: number;
  blocked_pct: number;
}

export interface NodeDNSLoggingStatus {
  node_id: string;
  node_name: string;
  role: string;
  has_dhcp: boolean;
  log_queries: boolean;
  reachable: boolean;
  error?: string;
}

export interface DNSAnalyticsResponse {
  range: string;
  generated_at: string;
  analytics: {
    summary: DNSAnalyticsSummary;
    series: DNSTimeBucket[];
    top_domains: DNSDomainStat[];
    top_blocked: DNSDomainStat[];
    top_clients: DNSClientStat[];
    query_types: DNSKeyCount[];
    upstreams: DNSKeyCount[];
    recent_queries: DNSQueryRecord[];
  };
  nodes: NodeDNSLoggingStatus[];
}

export interface NodeFirmwareStatus {
  node_id: string;
  node_name: string;
  model?: string;
  target?: string;
  current_version?: string;
  latest_version?: string;
  branch_latest?: string;
  update_available: boolean;
  branch_update_available: boolean;
  status: 'update_available' | 'up_to_date' | 'snapshot' | 'unknown';
  download_url?: string;
}

export interface FirmwareStatusResponse {
  latest_stable?: string;
  checked_at?: string;
  last_error?: string;
  updates_count: number;
  nodes: NodeFirmwareStatus[];
}

export interface WANSpeedTestRecord {
  id: number;
  tested_at: string;
  trigger: 'manual' | 'scheduled';
  download_mbps: number;
  upload_mbps: number;
  ping_ms: number;
  jitter_ms: number;
  server_name?: string;
  status: 'ok' | 'error';
  error_message?: string;
  duration_ms: number;
}

export interface SpeedTestScheduleConfig {
  enabled: boolean;
  interval_hours: number;
  next_run_at?: string;
}

export interface SpeedTestSummaryStats {
  count: number;
  avg_download_mbps: number;
  max_download_mbps: number;
  min_download_mbps: number;
  avg_upload_mbps: number;
  max_upload_mbps: number;
  avg_ping_ms: number;
}

export interface SpeedTestHistoryResponse {
  range: string;
  generated_at: string;
  running: boolean;
  latest?: WANSpeedTestRecord;
  summary: SpeedTestSummaryStats;
  history: WANSpeedTestRecord[];
  schedule: SpeedTestScheduleConfig;
}

export interface WatchedDeviceSuggestion {
  device: ConnectedDevice;
  score: number;
  reasons: string[];
}

export interface NginxSiteSummary {
  name: string;
  scope?: 'conf.d' | 'stream.d';
  kind?: 'http' | 'stream';
  enabled: boolean;
  server_names: string[];
  listens: string[];
  upstreams: string[];
  has_tls: boolean;
  size_bytes: number;
}

export interface NginxNodeOption {
  id: string;
  name: string;
  host: string;
}

export interface NginxManagerSettings {
  default_node_id: string;
  external_ui_url: string;
  external_ui_label: string;
  updated_at?: string;
}

export interface NginxStatusResponse {
  node_id: string;
  node_name: string;
  nodes: NginxNodeOption[];
  installed: boolean;
  running: boolean;
  version?: string;
  stream_module_installed?: boolean;
  stream_include_ready?: boolean;
  stream_supported?: boolean;
  stream_package_manager?: string;
  stream_detail?: string;
  syslog_enabled?: boolean;
  sites: NginxSiteSummary[];
  error_log: string[];
  error?: string;
  settings: NginxManagerSettings;
}

export interface NginxActionResult {
  ok: boolean;
  output: string;
  name?: string;
  enabled?: boolean;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(path, {
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  });

  if (resp.status === 204) {
    return undefined as T;
  }

  const text = await resp.text();
  const data = text ? (JSON.parse(text) as Record<string, unknown>) : {};
  if (!resp.ok) {
    const msg = typeof data.error === 'string' ? data.error : `Request failed (${resp.status})`;
    throw new ApiError(resp.status, msg);
  }
  return data as T;
}

export const api = {
  getAuthMe: () => request<AuthMe>('/api/v1/auth/me'),
  getEnvironment: () => request<EnvironmentSnapshot>('/api/v1/environment'),
  listNodes: () => request<{ nodes: OpenWRTNode[] }>('/api/v1/nodes'),
  createNode: (input: NodeInput) =>
    request<OpenWRTNode>('/api/v1/nodes', { method: 'POST', body: JSON.stringify(input) }),
  updateNode: (id: string, input: NodeInput) =>
    request<OpenWRTNode>(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(input) }),
  updateNodePorts: (id: string, port_count: number) =>
    request<OpenWRTNode>(`/api/v1/nodes/${encodeURIComponent(id)}/ports`, {
      method: 'PUT',
      body: JSON.stringify({ port_count }),
    }),
  updateNodeIcon: (id: string, icon: string) =>
    request<OpenWRTNode>(`/api/v1/nodes/${encodeURIComponent(id)}/icon`, {
      method: 'PUT',
      body: JSON.stringify({ icon }),
    }),
  deleteNode: (id: string) =>
    request<void>(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  testNode: (id: string) =>
    request<NodeTestResult>(`/api/v1/nodes/${encodeURIComponent(id)}/test`, { method: 'POST' }),
  discoverNode: (id: string) =>
    request<NodeDiscoverResult>(`/api/v1/nodes/${encodeURIComponent(id)}/discover`, { method: 'POST' }),
  discoverAll: () =>
    request<{ results: NodeDiscoverResult[] }>('/api/v1/discovery/run', { method: 'POST' }),
  enableConntrackAcct: (id: string, persist: boolean) =>
    request<{ enabled: boolean; persist: boolean }>(
      `/api/v1/nodes/${encodeURIComponent(id)}/capabilities/conntrack-acct`,
      { method: 'POST', body: JSON.stringify({ persist }) },
    ),

  listVLANs: () => request<{ vlans: VLAN[] }>('/api/v1/vlans'),
  updateVLANTrust: (id: string, trusted_internal: boolean) =>
    request<{ id: string; trusted_internal: boolean }>(
      `/api/v1/vlans/${encodeURIComponent(id)}/trust`,
      { method: 'PUT', body: JSON.stringify({ trusted_internal }) },
    ),

  listDHCP: () => request<{ servers: DHCPServer[]; pools: DHCPPool[] }>('/api/v1/dhcp'),
  updateDHCPServer: (id: string, expected: boolean, notes: string) =>
    request<DHCPServer>(`/api/v1/dhcp/servers/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify({ expected, notes }),
    }),

  listWireless: () => request<{ radios: WirelessRadio[]; vifs: WirelessVIF[] }>('/api/v1/wireless'),
  listChanges: () => request<{ changes: EnvironmentChange[] }>('/api/v1/changes'),

  listTopologyDevices: () => request<{ devices: TopologyDevice[] }>('/api/v1/topology/devices'),
  createTopologyDevice: (input: TopologyDeviceInput) =>
    request<TopologyDevice>('/api/v1/topology/devices', { method: 'POST', body: JSON.stringify(input) }),
  updateTopologyDevice: (id: string, input: TopologyDeviceInput) =>
    request<TopologyDevice>(`/api/v1/topology/devices/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteTopologyDevice: (id: string) =>
    request<void>(`/api/v1/topology/devices/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listTopologyLinks: () => request<{ links: TopologyLink[] }>('/api/v1/topology/links'),
  createTopologyLink: (input: TopologyLinkInput) =>
    request<TopologyLink>('/api/v1/topology/links', { method: 'POST', body: JSON.stringify(input) }),
  updateTopologyLink: (id: string, input: TopologyLinkInput) =>
    request<TopologyLink>(`/api/v1/topology/links/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteTopologyLink: (id: string) =>
    request<void>(`/api/v1/topology/links/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  insertIntermediateDevice: (linkId: string, device_id: string, medium: string) =>
    request<{ links: TopologyLink[] }>(
      `/api/v1/topology/links/${encodeURIComponent(linkId)}/insert-device`,
      { method: 'POST', body: JSON.stringify({ device_id, medium }) },
    ),
  saveTopologyLayout: (roster_signature: string, positions: Record<string, TopologyPosition>) =>
    request<TopologyLayout>('/api/v1/topology/layout', {
      method: 'PUT',
      body: JSON.stringify({ roster_signature, positions }),
    }),
  clearTopologyLayout: () =>
    request<void>('/api/v1/topology/layout', { method: 'DELETE' }),

  // Phase 3: Auth, Allowlist, Sessions, Audit & Reverse Proxy (PRD 0005)
  breakGlassLogin: (username: string, password: string) =>
    request<{ authenticated: boolean; role: string; user_name: string; provider: string }>(
      '/api/v1/auth/breakglass',
      { method: 'POST', body: JSON.stringify({ username, password }) },
    ),
  logout: () => request<void>('/api/v1/auth/logout', { method: 'POST' }),

  getAuthSettings: () => request<AuthSettingsResponse>('/api/v1/settings/auth'),
  updateAuthSettings: (input: AuthSettingsUpdate) =>
    request<AuthSettingsResponse>('/api/v1/settings/auth', {
      method: 'PUT',
      body: JSON.stringify(input),
    }),

  listAllowlist: () => request<AuthAllowlistEntry[]>('/api/v1/settings/auth/allowlist'),
  createAllowlistEntry: (input: {
    provider: 'any' | 'oidc' | 'github';
    match_type: 'email' | 'subject' | 'username' | 'group';
    match_value: string;
    role: 'viewer' | 'admin';
    notes?: string;
  }) =>
    request<AuthAllowlistEntry>('/api/v1/settings/auth/allowlist', {
      method: 'POST',
      body: JSON.stringify(input),
    }),
  updateAllowlistEntry: (id: string, role: 'viewer' | 'admin', notes: string) =>
    request<AuthAllowlistEntry>(`/api/v1/settings/auth/allowlist/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify({ role, notes }),
    }),
  deleteAllowlistEntry: (id: string) =>
    request<void>(`/api/v1/settings/auth/allowlist/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  listSessions: () => request<AuthSessionItem[]>('/api/v1/auth/sessions'),
  revokeSession: (id: string) =>
    request<void>(`/api/v1/auth/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  revokeAllSessions: () =>
    request<{ revoked: number }>('/api/v1/auth/sessions', { method: 'DELETE' }),
  listAuthAudit: (limit = 100) => request<AuthAuditEntry[]>(`/api/v1/auth/audit?limit=${limit}`),
  getEncryptionStatus: () => request<EncryptionKeyStatus>('/api/v1/settings/encryption'),
  retrieveEncryptionKeyBackup: () =>
    request<EncryptionKeyBackup>('/api/v1/settings/encryption/backup', { method: 'POST' }),

  // Phase 7: Portable Backup/Export & Atomic Restore (PRD 0006)
  listBackupCategories: () => request<{ categories: BackupCategory[] }>('/api/v1/backup/categories'),
  exportBackup: async (opts: {
    categories: string[];
    key_mode: 'passphrase' | 'master_key';
    passphrase?: string;
    redact_secrets?: boolean;
  }): Promise<{ blob: Blob; filename: string }> => {
    const resp = await fetch('/api/v1/backup/export', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(opts),
    });
    if (!resp.ok) {
      const body = await resp.json().catch(() => ({}));
      throw new ApiError(resp.status, (body as { error?: string }).error || `Export failed (${resp.status})`);
    }
    const cd = resp.headers.get('Content-Disposition') || '';
    const m = /filename="([^"]+)"/.exec(cd);
    return { blob: await resp.blob(), filename: m?.[1] || 'wrtpulse-backup.wrtpulse-backup.enc' };
  },
  downloadSQLiteSnapshot: async (): Promise<{ blob: Blob; filename: string }> => {
    const resp = await fetch('/api/v1/backup/snapshot', {
      method: 'POST',
      credentials: 'same-origin',
    });
    if (!resp.ok) {
      const body = await resp.json().catch(() => ({}));
      throw new ApiError(resp.status, (body as { error?: string }).error || `Snapshot failed (${resp.status})`);
    }
    const cd = resp.headers.get('Content-Disposition') || '';
    const m = /filename="([^"]+)"/.exec(cd);
    return { blob: await resp.blob(), filename: m?.[1] || 'wrtpulse-snapshot.db' };
  },
  inspectBackup: async (file: File, passphrase: string, sourceMasterKey: string): Promise<BackupInspectResult> => {
    const form = new FormData();
    form.append('file', file);
    if (passphrase) form.append('passphrase', passphrase);
    if (sourceMasterKey) form.append('source_master_key', sourceMasterKey);
    const resp = await fetch('/api/v1/backup/inspect', {
      method: 'POST',
      credentials: 'same-origin',
      body: form,
    });
    const body = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      throw new ApiError(resp.status, (body as { error?: string }).error || `Inspect failed (${resp.status})`);
    }
    return body as BackupInspectResult;
  },
  restoreBackup: async (
    file: File,
    passphrase: string,
    sourceMasterKey: string,
    categories: string[],
  ): Promise<BackupRestoreResult> => {
    const form = new FormData();
    form.append('file', file);
    if (passphrase) form.append('passphrase', passphrase);
    if (sourceMasterKey) form.append('source_master_key', sourceMasterKey);
    if (categories.length > 0) form.append('categories', categories.join(','));
    form.append('confirm', 'true');
    const resp = await fetch('/api/v1/backup/restore', {
      method: 'POST',
      credentials: 'same-origin',
      body: form,
    });
    const body = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      throw new ApiError(resp.status, (body as { error?: string }).error || `Restore failed (${resp.status})`);
    }
    return body as BackupRestoreResult;
  },
  getSystemVersion: () => request<SystemVersionInfo>('/api/v1/system/version'),
  checkSystemUpdate: () => request<GitHubUpdateCheck>('/api/v1/system/check-update', { method: 'POST' }),
  getUpdateStatus: () => request<SystemUpdateStatus>('/api/v1/system/update-status'),
  triggerSystemUpdate: (ref = 'main') =>
    request<SystemUpdateStatus>('/api/v1/system/trigger-update', {
      method: 'POST',
      body: JSON.stringify({ confirm: true, ref }),
    }),

  getReverseProxyConfig: () => request<ReverseProxyConfig>('/api/v1/reverse-proxy/config'),
  updateReverseProxyConfig: (input: ReverseProxyConfigUpdate) =>
    request<ReverseProxyConfig>('/api/v1/reverse-proxy/config', {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  preflightReverseProxy: (node_id: string, external_port: number) =>
    request<ReverseProxyPreflight>('/api/v1/reverse-proxy/preflight', {
      method: 'POST',
      body: JSON.stringify({ node_id, external_port }),
    }),
  previewReverseProxy: () => request<ReverseProxyPreview>('/api/v1/reverse-proxy/preview'),
  deployReverseProxy: (confirm: boolean) =>
    request<{ status: string; output: string; steps?: ReverseProxyDeployStep[]; config: ReverseProxyConfig }>(
      '/api/v1/reverse-proxy/deploy',
      { method: 'POST', body: JSON.stringify({ confirm }) },
    ),
  deployReverseProxyStream: async (
    confirm: boolean,
    onStep: (step: ReverseProxyDeployStep) => void,
  ): Promise<{ result: ReverseProxyDeployResult; config?: ReverseProxyConfig }> => {
    const resp = await fetch('/api/v1/reverse-proxy/deploy?stream=1', {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/x-ndjson',
      },
      body: JSON.stringify({ confirm }),
    });
    if (!resp.ok) {
      const text = await resp.text();
      let msg = `Deployment failed (${resp.status})`;
      try {
        const parsed = JSON.parse(text) as { error?: string };
        if (parsed.error) msg = parsed.error;
      } catch {
        // ignore JSON parse errors
      }
      throw new ApiError(resp.status, msg);
    }
    if (!resp.body) {
      throw new ApiError(500, 'Streaming response body unavailable');
    }

    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    let finalResult: ReverseProxyDeployResult | null = null;
    let finalConfig: ReverseProxyConfig | undefined;

    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split('\n');
      buffer = lines.pop() ?? '';
      for (const raw of lines) {
        const line = raw.trim();
        if (!line) continue;
        const msg = JSON.parse(line) as {
          type: 'step' | 'complete';
          step?: ReverseProxyDeployStep;
          result?: ReverseProxyDeployResult;
          config?: ReverseProxyConfig;
        };
        if (msg.type === 'step' && msg.step) {
          onStep(msg.step);
        } else if (msg.type === 'complete' && msg.result) {
          finalResult = msg.result;
          finalConfig = msg.config;
        }
      }
    }
    if (!finalResult) {
      throw new ApiError(500, 'Deployment stream ended unexpectedly');
    }
    return { result: finalResult, config: finalConfig };
  },
  removeReverseProxy: (confirm: boolean, remove_ddns: boolean) =>
    request<{ status: string; output: string; config: ReverseProxyConfig }>(
      '/api/v1/reverse-proxy/remove',
      { method: 'POST', body: JSON.stringify({ confirm, remove_ddns }) },
    ),
  verifyReverseProxy: () =>
    request<ReverseProxyVerify>('/api/v1/reverse-proxy/verify', { method: 'POST' }),

  // Phase 4: Connected Devices, Offline OUI, WAN Path & Live Traffic (PRD 0002)
  listDevices: (params?: URLSearchParams) => {
    const qs = params?.toString();
    return request<{ devices: ConnectedDevice[]; archived_count: number }>(
      `/api/v1/devices${qs ? `?${qs}` : ''}`,
    );
  },
  getDevice: (id: string) =>
    request<{ device: ConnectedDevice; path: DeviceWANPathResult }>(
      `/api/v1/devices/${encodeURIComponent(id)}`,
    ),
  patchDevice: (
    id: string,
    input: {
      custom_name?: string;
      category?: string;
      notes?: string;
      management_url?: string;
      archive_exempt?: boolean;
      watched?: boolean;
      watch_suggestion_dismissed?: boolean;
      action?: 'archive' | 'unarchive';
    },
  ) =>
    request<ConnectedDevice>(`/api/v1/devices/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(input),
    }),
  deleteDevice: (id: string) =>
    request<void>(`/api/v1/devices/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  mergeDevices: (target_id: string, source_ids: string[]) =>
    request<ConnectedDevice>('/api/v1/devices/merge', {
      method: 'POST',
      body: JSON.stringify({ target_id, source_ids }),
    }),
  splitDevice: (id: string, device_interface_id: string) =>
    request<ConnectedDevice>(`/api/v1/devices/${encodeURIComponent(id)}/split`, {
      method: 'POST',
      body: JSON.stringify({ device_interface_id }),
    }),
  getDevicePath: (id: string) =>
    request<DeviceWANPathResult>(`/api/v1/devices/${encodeURIComponent(id)}/path`),
  getDeviceTrafficHistory: (id: string, range = '12h') =>
    request<DeviceTrafficHistoryResponse>(`/api/v1/devices/${encodeURIComponent(id)}/traffic/history?range=${encodeURIComponent(range)}`),
  getUsageTrackerStatus: (refresh = false) =>
    request<UsageTrackerStatus>(`/api/v1/devices/usage-tracker/status${refresh ? '?refresh=1' : ''}`),
  installNLBWMon: () =>
    request<UsageInstallResult>('/api/v1/devices/usage-tracker/install', {
      method: 'POST',
      body: JSON.stringify({ confirm: true }),
    }),
  syncDevices: () =>
    request<DeviceSyncSummary>('/api/v1/devices/sync', { method: 'POST' }),
  listMergeSuggestions: () =>
    request<DeviceMergeSuggestion[]>('/api/v1/devices/merge-suggestions'),
  dismissMergeSuggestion: (id: string) =>
    request<void>(`/api/v1/devices/merge-suggestions/${encodeURIComponent(id)}/dismiss`, {
      method: 'POST',
    }),
  getOUIStatus: () => request<OUIStatus>('/api/v1/oui/status'),
  downloadOUI: () =>
    request<{ status: OUIStatus; backfilled_devices: number }>('/api/v1/oui/download', {
      method: 'POST',
    }),
  uploadOUI: async (file: File): Promise<{ status: OUIStatus; backfilled_devices: number }> => {
    const form = new FormData();
    form.append('file', file);
    const resp = await fetch('/api/v1/oui/upload', {
      method: 'POST',
      credentials: 'same-origin',
      body: form,
    });
    const data = (await resp.json()) as Record<string, unknown>;
    if (!resp.ok) {
      throw new ApiError(resp.status, typeof data.error === 'string' ? data.error : 'Upload failed');
    }
    return data as unknown as { status: OUIStatus; backfilled_devices: number };
  },
  getDeviceSettings: () => request<DeviceSettings>('/api/v1/settings/devices'),
  updateDeviceSettings: (cfg: DeviceSettings) =>
    request<DeviceSettings>('/api/v1/settings/devices', {
      method: 'PUT',
      body: JSON.stringify(cfg),
    }),

  // Phase 5: System & Node Metrics, Offline GeoIP & External Connections (PRD 0003)
  getMetricsOverview: (range = '24h') =>
    request<OverviewMetrics>(`/api/v1/metrics/overview?range=${encodeURIComponent(range)}`),
  getTrafficAnalysis: (params: URLSearchParams) =>
    request<TrafficAnalysisResult>(`/api/v1/traffic/analysis?${params.toString()}`),
  getWiFiHealth: (range = '24h') =>
    request<WiFiHealthResponse>(`/api/v1/wifi/health?range=${encodeURIComponent(range)}`),
  pollWiFiHealth: (range = '24h') =>
    request<{ collected_radios: number; health: WiFiHealthResponse }>(
      `/api/v1/wifi/poll?range=${encodeURIComponent(range)}`,
      { method: 'POST' },
    ),
  scanWiFiNeighbors: (range = '24h') =>
    request<{ neighbor_count: number; health: WiFiHealthResponse }>(
      `/api/v1/wifi/scan?range=${encodeURIComponent(range)}`,
      { method: 'POST' },
    ),
  silenceWiFiRecommendation: (payload: { rec_id: string; title: string; category: string; reason: string }) =>
    request<{ ok: boolean; rec_id: string }>('/api/v1/wifi/recommendations/silence', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  unsilenceWiFiRecommendation: (recId: string) =>
    request<{ ok: boolean; rec_id: string }>(
      `/api/v1/wifi/recommendations/silence/${encodeURIComponent(recId)}`,
      { method: 'DELETE' },
    ),
  setupWiFiRoaming: (ssid: string, range = '24h') =>
    request<{ result: RoamingSetupResult; health: WiFiHealthResponse }>(
      `/api/v1/wifi/roaming/setup?range=${encodeURIComponent(range)}`,
      {
        method: 'POST',
        body: JSON.stringify({ ssid }),
      },
    ),
  getDNSAnalytics: (params: {
    range?: string;
    q?: string;
    domain?: string;
    client_ip?: string;
    qtype?: string;
    action?: string;
    limit?: number;
  }) => {
    const sp = new URLSearchParams();
    if (params.range) sp.set('range', params.range);
    if (params.q) sp.set('q', params.q);
    if (params.domain) sp.set('domain', params.domain);
    if (params.client_ip) sp.set('client_ip', params.client_ip);
    if (params.qtype) sp.set('qtype', params.qtype);
    if (params.action) sp.set('action', params.action);
    if (params.limit) sp.set('limit', String(params.limit));
    return request<DNSAnalyticsResponse>(`/api/v1/dns/analytics?${sp.toString()}`);
  },
  setDNSLogging: (nodeId: string, enabled: boolean) =>
    request<{ ok: boolean; status: NodeDNSLoggingStatus }>('/api/v1/dns/logging', {
      method: 'POST',
      body: JSON.stringify({ node_id: nodeId, enabled }),
    }),
  getFirmwareStatus: () => request<FirmwareStatusResponse>('/api/v1/firmware/status'),
  checkFirmwareUpdates: () =>
    request<FirmwareStatusResponse>('/api/v1/firmware/check', { method: 'POST' }),
  getWatchSuggestions: (limit = 8) =>
    request<{ suggestions: WatchedDeviceSuggestion[] }>(`/api/v1/devices/watch-suggestions?limit=${limit}`),
  getSpeedTestHistory: (range = '7d') =>
    request<SpeedTestHistoryResponse>(`/api/v1/speedtest/history?range=${encodeURIComponent(range)}`),
  runSpeedTest: (range = '7d') =>
    request<{ result: WANSpeedTestRecord; history: SpeedTestHistoryResponse }>(
      `/api/v1/speedtest/run?range=${encodeURIComponent(range)}`,
      { method: 'POST' },
    ),
  updateSpeedTestSchedule: (enabled: boolean, interval_hours: number) =>
    request<{ ok: boolean; schedule: SpeedTestScheduleConfig }>('/api/v1/speedtest/schedule', {
      method: 'PUT',
      body: JSON.stringify({ enabled, interval_hours }),
    }),
  getNginxStatus: (nodeId?: string) =>
    request<NginxStatusResponse>(
      nodeId ? `/api/v1/nginx/status?node_id=${encodeURIComponent(nodeId)}` : '/api/v1/nginx/status',
    ),
  getNginxSite: (nodeId: string, name: string, scope: 'conf.d' | 'stream.d' = 'conf.d') =>
    request<{ name: string; scope?: string; content: string }>(
      `/api/v1/nginx/site?node_id=${encodeURIComponent(nodeId)}&scope=${encodeURIComponent(scope)}&name=${encodeURIComponent(name)}`,
    ),
  saveNginxSite: (node_id: string, name: string, content: string, scope: 'conf.d' | 'stream.d' = 'conf.d') =>
    request<NginxActionResult>('/api/v1/nginx/site', {
      method: 'PUT',
      body: JSON.stringify({ node_id, scope, name, content }),
    }),
  toggleNginxSite: (node_id: string, name: string, enabled: boolean, scope: 'conf.d' | 'stream.d' = 'conf.d') =>
    request<NginxActionResult>('/api/v1/nginx/site/toggle', {
      method: 'POST',
      body: JSON.stringify({ node_id, scope, name, enabled }),
    }),
  deleteNginxSite: (nodeId: string, name: string, scope: 'conf.d' | 'stream.d' = 'conf.d') =>
    request<NginxActionResult>(
      `/api/v1/nginx/site?node_id=${encodeURIComponent(nodeId)}&scope=${encodeURIComponent(scope)}&name=${encodeURIComponent(name)}`,
      { method: 'DELETE' },
    ),
  reloadNginx: (node_id: string, reload: boolean) =>
    request<NginxActionResult>('/api/v1/nginx/reload', {
      method: 'POST',
      body: JSON.stringify({ node_id, reload }),
    }),
  installNginx: (node_id: string) =>
    request<NginxActionResult>('/api/v1/nginx/install', {
      method: 'POST',
      body: JSON.stringify({ node_id }),
    }),
  setNginxSyslog: (node_id: string, enabled: boolean) =>
    request<NginxActionResult>('/api/v1/nginx/syslog', {
      method: 'POST',
      body: JSON.stringify({ node_id, enabled }),
    }),
  installNginxStreamSupport: (node_id: string) =>
    request<NginxActionResult>('/api/v1/nginx/stream/install', {
      method: 'POST',
      body: JSON.stringify({ node_id }),
    }),
  updateNginxSettings: (payload: {
    default_node_id: string;
    external_ui_url: string;
    external_ui_label: string;
  }) =>
    request<NginxManagerSettings>('/api/v1/nginx/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  getNodeMetrics: (id: string, range = '24h') =>
    request<NodeMetricsDetail>(`/api/v1/metrics/nodes/${encodeURIComponent(id)}?range=${encodeURIComponent(range)}`),
  getGeoIPStatus: () => request<GeoIPStatus>('/api/v1/geoip/status'),
  downloadFreeGeoIP: () => request<GeoIPStatus>('/api/v1/geoip/download-free', { method: 'POST' }),
  uploadGeoIP: async (file: File): Promise<GeoIPStatus> => {
    const form = new FormData();
    form.append('file', file);
    const resp = await fetch('/api/v1/geoip/upload', {
      method: 'POST',
      credentials: 'same-origin',
      body: form,
    });
    const data = (await resp.json()) as Record<string, unknown>;
    if (!resp.ok) {
      throw new ApiError(resp.status, typeof data.error === 'string' ? data.error : 'Upload failed');
    }
    return data as unknown as GeoIPStatus;
  },
  getMetricsSettings: () => request<MetricsSettings>('/api/v1/settings/metrics'),
  updateMetricsSettings: (cfg: MetricsSettings) =>
    request<MetricsSettings>('/api/v1/settings/metrics', {
      method: 'PUT',
      body: JSON.stringify(cfg),
    }),

  // Phase 6: Syslog Ingestion, FTS5 Log Explorer & Unified Alerting (PRD 0004)
  getSyslogListener: () => request<SyslogListenerStatus>('/api/v1/syslog/listener'),
  updateSyslogListener: (body: {
    enabled?: boolean;
    udp_enabled?: boolean;
    tcp_enabled?: boolean;
    port?: number;
    rate_limit_per_sec?: number;
  }) =>
    request<SyslogListenerStatus>('/api/v1/syslog/listener', {
      method: 'PUT',
      body: JSON.stringify(body),
    }),
  getSyslogSettings: () => request<SyslogSettings>('/api/v1/settings/syslog'),
  updateSyslogSettings: (cfg: SyslogSettings) =>
    request<SyslogSettings>('/api/v1/settings/syslog', {
      method: 'PUT',
      body: JSON.stringify(cfg),
    }),

  listSyslogSources: () => request<{ sources: SyslogSource[] }>('/api/v1/syslog/sources'),
  createSyslogSource: (input: SyslogSourceInput) =>
    request<SyslogSource>('/api/v1/syslog/sources', { method: 'POST', body: JSON.stringify(input) }),
  updateSyslogSource: (id: string, input: SyslogSourceInput) =>
    request<SyslogSource>(`/api/v1/syslog/sources/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteSyslogSource: (id: string) =>
    request<void>(`/api/v1/syslog/sources/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  testSyslogSource: (id: string) =>
    request<{ ok: boolean; error?: string; files: string[] }>(
      `/api/v1/syslog/sources/${encodeURIComponent(id)}/test`,
      { method: 'POST' },
    ),
  discoverSyslogSourceFiles: (id: string) =>
    request<{ available_files: string[]; node_files: SyslogNodeFile[] }>(
      `/api/v1/syslog/sources/${encodeURIComponent(id)}/discover-files`,
      { method: 'POST' },
    ),
  setSyslogNodeFile: (sourceId: string, nodeId: string, file_path: string, status: 'matched' | 'needs_path' | 'excluded') =>
    request<{ node_files: SyslogNodeFile[] }>(
      `/api/v1/syslog/sources/${encodeURIComponent(sourceId)}/nodes/${encodeURIComponent(nodeId)}/file`,
      { method: 'PUT', body: JSON.stringify({ file_path, status }) },
    ),

  listSyslogAliases: () => request<{ aliases: SyslogHostAlias[] }>('/api/v1/syslog/aliases'),
  createSyslogAlias: (pattern: string, node_id: string) =>
    request<SyslogHostAlias>('/api/v1/syslog/aliases', {
      method: 'POST',
      body: JSON.stringify({ pattern, node_id }),
    }),
  deleteSyslogAlias: (id: string) =>
    request<void>(`/api/v1/syslog/aliases/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  queryLogs: (params: URLSearchParams) =>
    request<{ entries: SyslogEntry[]; has_more?: boolean; next_before_id?: number }>(`/api/v1/logs?${params.toString()}`),
  getLogsSummary: (hours = 24) =>
    request<SyslogSummary>(`/api/v1/logs/summary?hours=${hours}`),

  listAlertChannels: () => request<{ channels: AlertChannel[] }>('/api/v1/alerts/channels'),
  createAlertChannel: (ch: Partial<AlertChannel>) =>
    request<AlertChannel>('/api/v1/alerts/channels', { method: 'POST', body: JSON.stringify(ch) }),
  updateAlertChannel: (id: string, ch: Partial<AlertChannel>) =>
    request<AlertChannel>(`/api/v1/alerts/channels/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(ch),
    }),
  deleteAlertChannel: (id: string) =>
    request<void>(`/api/v1/alerts/channels/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  testAlertChannel: (id: string) =>
    request<{ ok: boolean; http_status?: number; error?: string }>(
      `/api/v1/alerts/channels/${encodeURIComponent(id)}/test`,
      { method: 'POST' },
    ),

  listAlertRules: () => request<{ rules: AlertRule[] }>('/api/v1/alerts/rules'),
  createAlertRule: (rule: Partial<AlertRule>) =>
    request<AlertRule>('/api/v1/alerts/rules', { method: 'POST', body: JSON.stringify(rule) }),
  updateAlertRule: (id: string, rule: Partial<AlertRule>) =>
    request<AlertRule>(`/api/v1/alerts/rules/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(rule),
    }),
  deleteAlertRule: (id: string) =>
    request<void>(`/api/v1/alerts/rules/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  previewAlertRule: (condition: Record<string, unknown>) =>
    request<RulePreviewResult>('/api/v1/alerts/rules/preview', {
      method: 'POST',
      body: JSON.stringify({ condition }),
    }),

  listAlertEvents: (params?: URLSearchParams) =>
    request<{ events: AlertEvent[] }>(`/api/v1/alerts/events${params ? `?${params.toString()}` : ''}`),
  ackAlertEvent: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/alerts/events/${encodeURIComponent(id)}/ack`, { method: 'POST' }),
  resolveAlertEvent: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/alerts/events/${encodeURIComponent(id)}/resolve`, { method: 'POST' }),
};

// --- Phase 6 Types (PRD 0004) ---

export interface SyslogSettings {
  listener_enabled: boolean;
  listener_udp_enabled: boolean;
  listener_tcp_enabled: boolean;
  listener_port: number;
  rate_limit_per_sec: number;
  retention_days: number;
  max_rows: number;
  quiet_hours_enabled: boolean;
  quiet_hours_start: string;
  quiet_hours_end: string;
  quiet_allow_critical: boolean;
  updated_at?: string;
}

export interface SyslogListenerStatus {
  enabled: boolean;
  running: boolean;
  udp_enabled: boolean;
  tcp_enabled: boolean;
  port: number;
  rate_limit_per_sec: number;
  ingested_count: number;
  dropped_count: number;
  last_error?: string;
  openwrt_uci_snippet: string;
  docker_port_note: string;
}

export interface SyslogNodeFile {
  source_id: string;
  node_id: string;
  node_name?: string;
  file_path: string;
  status: 'matched' | 'needs_path' | 'excluded';
  updated_at?: string;
}

export interface SyslogSource {
  id: string;
  name: string;
  host: string;
  port: number;
  username: string;
  auth_method: 'password' | 'key';
  has_password: boolean;
  has_ssh_key: boolean;
  ssh_host_key_fingerprint?: string;
  base_dir: string;
  file_pattern: string;
  poll_interval_sec: number;
  enabled: boolean;
  last_status: string;
  last_error?: string;
  last_sync_at?: string;
  node_files?: SyslogNodeFile[];
}

export interface SyslogSourceInput {
  name: string;
  host: string;
  port: number;
  username: string;
  auth_method: 'password' | 'key';
  password?: string;
  ssh_key?: string;
  base_dir: string;
  file_pattern: string;
  poll_interval_sec: number;
  enabled: boolean;
}

export interface SyslogHostAlias {
  id: string;
  pattern: string;
  node_id: string;
  node_name?: string;
  created_at: string;
}

export interface SyslogEntry {
  id: number;
  received_at: string;
  event_ts: string;
  node_id?: string;
  node_name?: string;
  device_id?: string;
  device_name?: string;
  source_ip?: string;
  source_host?: string;
  facility: number;
  severity: number;
  app_name?: string;
  pid?: string;
  event_type?: string;
  message: string;
  raw_line?: string;
}

export interface NodeLogCounts {
  node_id: string;
  node_name: string;
  error_count: number;
  warning_count: number;
  total_count: number;
}

export interface SyslogSummary {
  window_hours: number;
  total_count: number;
  error_count: number;
  warning_count: number;
  by_node: NodeLogCounts[];
  recent_issues: SyslogEntry[];
}

export interface AlertChannelConfig {
  webhook_url?: string;
  username?: string;
  app_token?: string;
  user_key?: string;
  sound?: string;
  device?: string;
  server_url?: string;
  topic?: string;
  auth_token?: string;
  click_url?: string;
  url?: string;
  method?: string;
  headers?: Record<string, string>;
  body_template?: string;
}

export interface AlertChannel {
  id: string;
  name: string;
  provider: 'discord' | 'pushover' | 'ntfy' | 'webhook';
  config: AlertChannelConfig;
  min_severity: 'info' | 'warning' | 'critical';
  enabled: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface AlertRule {
  id: string;
  name: string;
  description?: string;
  category: 'syslog' | 'wan' | 'node' | 'dhcp' | 'device';
  severity: 'info' | 'warning' | 'critical';
  condition: Record<string, unknown>;
  channel_ids: string[];
  cooldown_sec: number;
  notify_recovery: boolean;
  enabled: boolean;
  is_builtin: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface RulePreviewResult {
  window_hours: number;
  match_count: number;
  samples: SyslogEntry[];
}

export interface AlertDelivery {
  id: string;
  alert_event_id: string;
  channel_id?: string;
  channel_name: string;
  status: 'pending' | 'sent' | 'failed';
  attempts: number;
  http_status?: number;
  error_message?: string;
  sent_at?: string;
}

export interface AlertEvent {
  id: string;
  rule_id?: string;
  rule_name: string;
  scope_key?: string;
  status: 'firing' | 'acknowledged' | 'resolved';
  severity: 'info' | 'warning' | 'critical';
  title: string;
  summary: string;
  context?: Record<string, unknown>;
  fired_at: string;
  last_triggered_at: string;
  acknowledged_at?: string;
  resolved_at?: string;
  deliveries?: AlertDelivery[];
}
