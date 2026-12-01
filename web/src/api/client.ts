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
  tags: string[];
  notes?: string;
}

export interface EnvironmentSnapshot {
  loaded_at: string;
  nodes: OpenWRTNode[];
  vlans: unknown[];
  dhcp_servers: unknown[];
  dhcp_pools: unknown[];
  wireless_radios: unknown[];
  wireless_vifs: unknown[];
  topology_devices: unknown[];
  topology_links: unknown[];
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
    request<OpenWRTNode>('/api/v1/nodes', {
      method: 'POST',
      body: JSON.stringify(input),
    }),
  updateNode: (id: string, input: NodeInput) =>
    request<OpenWRTNode>(`/api/v1/nodes/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteNode: (id: string) =>
    request<void>(`/api/v1/nodes/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
};
