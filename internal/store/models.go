package store

import "time"

// TransportType identifies how wrtpulse communicates with an OpenWRT node.
type TransportType string

const (
	TransportSSH  TransportType = "ssh"
	TransportUbus TransportType = "ubus"
)

// Node is a registered OpenWRT router/AP. Secrets are never populated on API outputs.
type Node struct {
	ID                     string        `json:"id"`
	DisplayName            string        `json:"display_name"`
	Host                   string        `json:"host"`
	Transport              TransportType `json:"transport"`
	Port                   int           `json:"port"`
	UseTLS                 bool          `json:"use_tls"`
	TLSSkipVerify          bool          `json:"tls_skip_verify"`
	Username               string        `json:"username"`
	AuthMethod             string        `json:"auth_method"` // "password" or "key"
	HasPassword            bool          `json:"has_password"`
	HasSSHKey              bool          `json:"has_ssh_key"`
	SSHHostKeyFingerprint  string        `json:"ssh_host_key_fingerprint,omitempty"`
	RoleOverride           string        `json:"role_override,omitempty"`
	PortCount              int           `json:"port_count"`
	Icon                   string        `json:"icon,omitempty"`
	Tags                   []string      `json:"tags"`
	Notes                  string        `json:"notes,omitempty"`
	Source                 string        `json:"source"` // "ui" or "seed"
	Status                 string        `json:"status"` // "pending", "online", "offline", "error"
	LastError              string        `json:"last_error,omitempty"`
	LastDiscoveredAt       *time.Time    `json:"last_discovered_at,omitempty"`
	CreatedAt              time.Time     `json:"created_at"`
	UpdatedAt              time.Time     `json:"updated_at"`
	Facts                  *NodeFacts    `json:"facts,omitempty"`
}

// NodeInput carries create/update fields including plaintext credentials before encryption.
type NodeInput struct {
	DisplayName   string        `json:"display_name"`
	Host          string        `json:"host"`
	Transport     TransportType `json:"transport"`
	Port          int           `json:"port"`
	UseTLS        bool          `json:"use_tls"`
	TLSSkipVerify bool          `json:"tls_skip_verify"`
	Username      string        `json:"username"`
	AuthMethod    string        `json:"auth_method"`
	Password      *string       `json:"password,omitempty"`
	SSHKey        *string       `json:"ssh_key,omitempty"`
	RoleOverride  string        `json:"role_override"`
	PortCount     int           `json:"port_count"`
	Icon          string        `json:"icon,omitempty"`
	Tags          []string      `json:"tags"`
	Notes         string        `json:"notes"`
	Source        string        `json:"-"`
}

// NodeCredentials holds decrypted router credentials for internal collector use only.
type NodeCredentials struct {
	Username string
	Password string
	SSHKey   string
}

// NodeFacts stores discovered OpenWRT hardware, OS, and telemetry capability flags.
type NodeFacts struct {
	NodeID           string    `json:"node_id"`
	Hostname         string    `json:"hostname"`
	Model            string    `json:"model"`
	BoardName        string    `json:"board_name"`
	Target           string    `json:"target"`
	ReleaseVersion   string    `json:"release_version"`
	ReleaseRevision  string    `json:"release_revision"`
	KernelVersion    string    `json:"kernel_version"`
	UptimeSec        int64     `json:"uptime_sec"`
	InferredRole     string    `json:"inferred_role"`
	MACAddresses     []string  `json:"mac_addresses"`
	NFConntrackAcct  *bool     `json:"nf_conntrack_acct,omitempty"`
	FlowOffloading   *bool     `json:"flow_offloading,omitempty"`
	Warnings         []string  `json:"warnings"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// VLAN represents a discovered VLAN configuration on an OpenWRT node.
type VLAN struct {
	ID              string     `json:"id"`
	NodeID          string     `json:"node_id"`
	VLANID          int        `json:"vlan_id"`
	Name            string     `json:"name"`
	BridgeName      string     `json:"bridge_name,omitempty"`
	InterfaceName   string     `json:"interface_name,omitempty"`
	SubnetCIDR      string     `json:"subnet_cidr,omitempty"`
	GatewayIP       string     `json:"gateway_ip,omitempty"`
	FirewallZone    string     `json:"firewall_zone,omitempty"`
	TrustedInternal bool       `json:"trusted_internal"`
	Ports           []VLANPort `json:"ports"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// VLANPort captures tagged/untagged port membership for a VLAN.
type VLANPort struct {
	PortName string `json:"port_name"`
	Tagged   bool   `json:"tagged"`
	PVID     bool   `json:"pvid"`
}

// DHCPServer represents a detected OpenWRT-hosted or external DHCP server.
type DHCPServer struct {
	ID         string    `json:"id"`
	NodeID     string    `json:"node_id,omitempty"`
	VLANID     int       `json:"vlan_id,omitempty"`
	SubnetCIDR string    `json:"subnet_cidr,omitempty"`
	ServerIP   string    `json:"server_ip"`
	ServerMAC  string    `json:"server_mac,omitempty"`
	SourceType string    `json:"source_type"`
	Expected   bool      `json:"expected"`
	Notes      string    `json:"notes,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// DHCPPool captures an OpenWRT dnsmasq/odhcpd pool configuration.
type DHCPPool struct {
	ID                string    `json:"id"`
	NodeID            string    `json:"node_id"`
	VLANID            int       `json:"vlan_id,omitempty"`
	InterfaceName     string    `json:"interface_name"`
	Enabled           bool      `json:"enabled"`
	StartOffset       int       `json:"start_offset"`
	LimitCount        int       `json:"limit_count"`
	LeaseTime         string    `json:"lease_time"`
	DHCPv6Mode        string    `json:"dhcpv6_mode,omitempty"`
	RAMode            string    `json:"ra_mode,omitempty"`
	StaticLeasesCount int       `json:"static_leases_count"`
	RelayTarget       string    `json:"relay_target,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// WirelessRadio represents a physical OpenWRT Wi-Fi radio.
type WirelessRadio struct {
	ID           string    `json:"id"`
	NodeID       string    `json:"node_id"`
	Name         string    `json:"name"`
	Band         string    `json:"band"`
	HWMode       string    `json:"hw_mode,omitempty"`
	Channel      string    `json:"channel,omitempty"`
	ChannelWidth string    `json:"channel_width,omitempty"`
	TXPowerDBm   int       `json:"tx_power_dbm,omitempty"`
	Country      string    `json:"country,omitempty"`
	Disabled     bool      `json:"disabled"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// WirelessVIF represents a virtual wireless interface / SSID on a radio.
type WirelessVIF struct {
	ID             string    `json:"id"`
	NodeID         string    `json:"node_id"`
	RadioName      string    `json:"radio_name"`
	Ifname         string    `json:"ifname,omitempty"`
	SSID           string    `json:"ssid"`
	BSSID          string    `json:"bssid,omitempty"`
	Mode           string    `json:"mode"`
	Encryption     string    `json:"encryption,omitempty"`
	Hidden         bool      `json:"hidden"`
	Disabled       bool      `json:"disabled"`
	NetworkName    string    `json:"network_name,omitempty"`
	VLANID         int       `json:"vlan_id,omitempty"`
	Roaming80211r  bool      `json:"roaming_80211r"`
	MeshID         string    `json:"mesh_id,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// TopologyDevice represents a user-added unmanaged/"dumb" infrastructure device
// (e.g., MoCA adapter, unmanaged switch, ONT) or manually pinned wired endpoint.
type TopologyDevice struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	DeviceType     string    `json:"device_type"`
	Category       string    `json:"category"` // "infrastructure" or "wired_endpoint"
	LinkedDeviceID string    `json:"linked_device_id,omitempty"`
	Manufacturer   string    `json:"manufacturer,omitempty"`
	Model          string    `json:"model,omitempty"`
	PortCount      int       `json:"port_count,omitempty"`
	Icon           string    `json:"icon,omitempty"`
	IPAddress      string    `json:"ip_address,omitempty"`
	MACAddress     string    `json:"mac_address,omitempty"`
	Location       string    `json:"location,omitempty"`
	VLANIDs        []int     `json:"vlan_ids"`
	Notes          string    `json:"notes,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// TopologyLink connects two endpoints (OpenWRT nodes or unmanaged topology devices).
type TopologyLink struct {
	ID             string    `json:"id"`
	SourceKind     string    `json:"source_kind"` // "node" or "topology_device"
	SourceID       string    `json:"source_id"`
	SourcePort     string    `json:"source_port,omitempty"`
	TargetKind     string    `json:"target_kind"` // "node" or "topology_device"
	TargetID       string    `json:"target_id"`
	TargetPort     string    `json:"target_port,omitempty"`
	Medium         string    `json:"medium"` // wired, moca, powerline, fiber, wireless_mesh, wireless_backhaul, inferred_l3, indirect
	VLANIDs        []int     `json:"vlan_ids"`
	SpeedMbps      int       `json:"speed_mbps,omitempty"`
	PathRole       string    `json:"path_role"`  // primary, backup, mesh_peer
	Confidence     string    `json:"confidence"` // high, medium, low, manual
	Evidence       string    `json:"evidence,omitempty"`
	ManualOverride bool      `json:"manual_override"`
	Suppressed     bool      `json:"suppressed"`
	Label          string    `json:"label,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// TopologyPosition stores a user-dragged (x, y) coordinate for one topology vertex.
type TopologyPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// TopologyLayout persists user-arranged map coordinates keyed by the sorted device
// roster signature so layout automatically resets if a device is added or removed.
type TopologyLayout struct {
	RosterSignature string                      `json:"roster_signature"`
	Positions       map[string]TopologyPosition `json:"positions"`
	UpdatedAt       time.Time                   `json:"updated_at"`
}

// EnvironmentSnapshot is the hydrated, reusable environment model loaded on startup
// and consumed by both the Web UI and downstream epics (Devices, Metrics, Syslog, Auth).
type EnvironmentSnapshot struct {
	LoadedAt        time.Time        `json:"loaded_at"`
	Nodes           []Node           `json:"nodes"`
	VLANs           []VLAN           `json:"vlans"`
	DHCPServers     []DHCPServer     `json:"dhcp_servers"`
	DHCPPools       []DHCPPool       `json:"dhcp_pools"`
	WirelessRadios  []WirelessRadio  `json:"wireless_radios"`
	WirelessVIFs    []WirelessVIF    `json:"wireless_vifs"`
	TopologyDevices []TopologyDevice `json:"topology_devices"`
	TopologyLinks   []TopologyLink   `json:"topology_links"`
	TopologyLayout  *TopologyLayout  `json:"topology_layout,omitempty"`
}

// AuthSettings stores persisted zone/proxy/auth configuration for PRD 0005.
type AuthSettings struct {
	AuthConfigured   bool      `json:"auth_configured"`
	TrustedProxies   []string  `json:"trusted_proxies"`
	InternalCIDRs    []string  `json:"internal_cidrs"`
	UntrustedVLANIDs []int     `json:"untrusted_vlan_ids"`
	ExternalURL      string    `json:"external_url,omitempty"`
	SessionIdleSec   int       `json:"session_idle_sec"`
	SessionMaxSec    int       `json:"session_max_sec"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// AuthSession represents a validated server-side user session.
type AuthSession struct {
	TokenHash  string
	UserEmail  string
	UserName   string
	Provider   string
	Role       string // "admin" or "viewer"
	CreatedIP  string
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}
