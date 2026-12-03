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
  user_email?: string;
  user_name?: string;
  provider?: string;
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
};
