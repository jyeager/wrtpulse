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
	VLANID             int       `json:"vlan_id,omitempty"`
	Roaming80211r      bool      `json:"roaming_80211r"`
	MobilityDomain     string    `json:"mobility_domain,omitempty"`
	FTOverDS           bool      `json:"ft_over_ds"`
	FTPSKGenerateLocal bool      `json:"ft_psk_generate_local"`
	IEEE80211k         bool      `json:"ieee80211k"`
	IEEE80211v         bool      `json:"ieee80211v"`
	MeshID             string    `json:"mesh_id,omitempty"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// WiFiRadioMetric captures one periodic RF health snapshot for an OpenWRT radio.
type WiFiRadioMetric struct {
	NodeID          string    `json:"node_id"`
	RadioName       string    `json:"radio_name"`
	Ifname          string    `json:"ifname,omitempty"`
	Band            string    `json:"band"`
	Channel         string    `json:"channel,omitempty"`
	ChannelWidth    string    `json:"channel_width,omitempty"`
	TXPowerDBm      int       `json:"tx_power_dbm"`
	NoiseDBm        int       `json:"noise_dbm"`
	BusyPct         float64   `json:"busy_pct"`
	RXBusyPct       float64   `json:"rx_busy_pct"`
	TXBusyPct       float64   `json:"tx_busy_pct"`
	ClientCount     int       `json:"client_count"`
	AvgSignalDBm    float64   `json:"avg_signal_dbm"`
	WeakClientCount int       `json:"weak_client_count"`
	BucketTS        time.Time `json:"bucket_ts"`
}

// WiFiRoamingEvent records a wireless client transitioning between APs/BSSIDs on the same SSID.
type WiFiRoamingEvent struct {
	ID            string    `json:"id"`
	DeviceID      string    `json:"device_id,omitempty"`
	MAC           string    `json:"mac"`
	DisplayName   string    `json:"display_name,omitempty"`
	SSID          string    `json:"ssid"`
	FromNodeID    string    `json:"from_node_id,omitempty"`
	FromNodeName  string    `json:"from_node_name,omitempty"`
	FromBSSID     string    `json:"from_bssid,omitempty"`
	FromBand      string    `json:"from_band,omitempty"`
	FromChannel   string    `json:"from_channel,omitempty"`
	FromSignalDBm int       `json:"from_signal_dbm,omitempty"`
	ToNodeID      string    `json:"to_node_id,omitempty"`
	ToNodeName    string    `json:"to_node_name,omitempty"`
	ToBSSID       string    `json:"to_bssid,omitempty"`
	ToBand        string    `json:"to_band,omitempty"`
	ToChannel     string    `json:"to_channel,omitempty"`
	ToSignalDBm   int       `json:"to_signal_dbm,omitempty"`
	RoamType      string    `json:"roam_type,omitempty"` // "ft_80211r", "standard", or ""
	RoamedAt      time.Time `json:"roamed_at"`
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
	ManagementURL  string    `json:"management_url,omitempty"`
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
// Encrypted secrets and password hashes are intentionally omitted from JSON serialization.
type AuthSettings struct {
	AuthConfigured     bool      `json:"auth_configured"`
	TrustedProxies     []string  `json:"trusted_proxies"`
	InternalCIDRs      []string  `json:"internal_cidrs"`
	UntrustedVLANIDs   []int     `json:"untrusted_vlan_ids"`
	ExternalURL        string    `json:"external_url,omitempty"`
	SessionIdleSec     int       `json:"session_idle_sec"`
	SessionMaxSec      int       `json:"session_max_sec"`
	OIDCEnabled        bool      `json:"oidc_enabled"`
	OIDCIssuerURL      string    `json:"oidc_issuer_url,omitempty"`
	OIDCClientID       string    `json:"oidc_client_id,omitempty"`
	OIDCHasSecret      bool      `json:"oidc_has_secret"`
	OIDCScopes         string    `json:"oidc_scopes,omitempty"`
	OIDCGroupsClaim    string    `json:"oidc_groups_claim,omitempty"`
	GitHubEnabled      bool      `json:"github_enabled"`
	GitHubClientID     string    `json:"github_client_id,omitempty"`
	GitHubHasSecret    bool      `json:"github_has_secret"`
	BreakGlassEnabled  bool      `json:"breakglass_enabled"`
	BreakGlassUsername string    `json:"breakglass_username,omitempty"`
	BreakGlassHasPass  bool      `json:"breakglass_has_password"`
	UpdatedAt          time.Time `json:"updated_at"`

	// Internal decrypted/hashed fields never serialized over HTTP.
	OIDCClientSecret       string `json:"-"`
	GitHubClientSecret     string `json:"-"`
	BreakGlassPasswordHash string `json:"-"`
}

// AuthSettingsUpdate carries mutable fields from PUT /api/v1/settings/auth.
// Secret fields use *string so nil preserves the existing encrypted secret while "" clears it.
type AuthSettingsUpdate struct {
	TrustedProxies     []string `json:"trusted_proxies"`
	InternalCIDRs      []string `json:"internal_cidrs"`
	UntrustedVLANIDs   []int    `json:"untrusted_vlan_ids"`
	ExternalURL        string   `json:"external_url"`
	SessionIdleSec     int      `json:"session_idle_sec"`
	SessionMaxSec      int      `json:"session_max_sec"`
	OIDCEnabled        bool     `json:"oidc_enabled"`
	OIDCIssuerURL      string   `json:"oidc_issuer_url"`
	OIDCClientID       string   `json:"oidc_client_id"`
	OIDCClientSecret   *string  `json:"oidc_client_secret,omitempty"`
	OIDCScopes         string   `json:"oidc_scopes"`
	OIDCGroupsClaim    string   `json:"oidc_groups_claim"`
	GitHubEnabled      bool     `json:"github_enabled"`
	GitHubClientID     string   `json:"github_client_id"`
	GitHubClientSecret *string  `json:"github_client_secret,omitempty"`
	BreakGlassEnabled  bool     `json:"breakglass_enabled"`
	BreakGlassUsername string   `json:"breakglass_username"`
	BreakGlassPassword *string  `json:"breakglass_password,omitempty"`
}

// AuthAllowlistEntry represents one explicitly permitted external identity or group.
type AuthAllowlistEntry struct {
	ID         string    `json:"id"`
	Provider   string    `json:"provider"`    // "any", "oidc", "github"
	MatchType  string    `json:"match_type"`  // "email", "subject", "username", "group"
	MatchValue string    `json:"match_value"` // normalized email, sub, github login, or group
	Role       string    `json:"role"`        // "viewer" (default) or "admin"
	Notes      string    `json:"notes,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// AuthSession represents a validated server-side user session.
type AuthSession struct {
	TokenHash  string    `json:"-"`
	ID         string    `json:"id"` // short non-sensitive prefix of token_hash for display/revocation
	UserEmail  string    `json:"user_email"`
	UserName   string    `json:"user_name,omitempty"`
	Provider   string    `json:"provider"`
	Role       string    `json:"role"` // "admin" or "viewer"
	CreatedIP  string    `json:"created_ip,omitempty"`
	UserAgent  string    `json:"user_agent,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Current    bool      `json:"current,omitempty"`
}

// AuthAuditEntry represents one row in auth_audit_log.
type AuthAuditEntry struct {
	ID        string    `json:"id"`
	TS        time.Time `json:"ts"`
	EventType string    `json:"event_type"`
	ClientIP  string    `json:"client_ip,omitempty"`
	Zone      string    `json:"zone,omitempty"`
	Actor     string    `json:"actor,omitempty"`
	Details   string    `json:"details,omitempty"`
}

// ReverseProxyConfig stores the PRD 0005 OpenWRT Nginx + TLS + DDNS configuration.
// Sensitive credentials (ACME DNS API tokens, custom PEM private key, DDNS tokens) are
// stored encrypted at rest and never serialized in API responses.
type ReverseProxyConfig struct {
	NodeID           string     `json:"node_id"`
	DNSHostname      string     `json:"dns_hostname"`
	ExternalPort     int        `json:"external_port"`
	UpstreamURL      string     `json:"upstream_url"`
	TLSMode          string     `json:"tls_mode"` // "acme_dns" or "custom_pem"
	ACMEStaging      bool       `json:"acme_staging"`
	ACMEDNSProvider  string     `json:"acme_dns_provider,omitempty"`
	HasACMEDNSEnv    bool       `json:"has_acme_dns_env"`
	HasCustomCert    bool       `json:"has_custom_cert"`
	HasCustomKey     bool       `json:"has_custom_key"`
	TLSCertExpiresAt *time.Time `json:"tls_cert_expires_at,omitempty"`
	DDNSEnabled      bool       `json:"ddns_enabled"`
	DDNSProvider     string     `json:"ddns_provider,omitempty"`
	DDNSServiceName  string     `json:"ddns_service_name,omitempty"`
	HasDDNSConfig    bool       `json:"has_ddns_config"`
	DeployStatus     string     `json:"deploy_status"` // not_deployed, deployed, error, removed
	LastDeployedAt   *time.Time `json:"last_deployed_at,omitempty"`
	LastCheckedAt    *time.Time `json:"last_checked_at,omitempty"`
	LastError        string     `json:"last_error,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`

	// Decrypted secret fields (never serialized over JSON).
	ACMEDNSEnv    string `json:"-"` // KEY=VALUE lines for acme.sh DNS-01 API
	CustomCertPEM string `json:"-"`
	CustomKeyPEM  string `json:"-"`
	DDNSConfig    string `json:"-"` // JSON map: username, password, domain, lookup_host, update_url
}

// ReverseProxyConfigUpdate carries mutable fields from PUT /api/v1/reverse-proxy/config.
type ReverseProxyConfigUpdate struct {
	NodeID          string  `json:"node_id"`
	DNSHostname     string  `json:"dns_hostname"`
	ExternalPort    int     `json:"external_port"`
	UpstreamURL     string  `json:"upstream_url"`
	TLSMode         string  `json:"tls_mode"`
	ACMEStaging     bool    `json:"acme_staging"`
	ACMEDNSProvider string  `json:"acme_dns_provider"`
	ACMEDNSEnv      *string `json:"acme_dns_env,omitempty"`
	CustomCertPEM   *string `json:"custom_cert_pem,omitempty"`
	CustomKeyPEM    *string `json:"custom_key_pem,omitempty"`
	DDNSEnabled     bool    `json:"ddns_enabled"`
	DDNSProvider    string  `json:"ddns_provider"`
	DDNSServiceName string  `json:"ddns_service_name"`
	DDNSConfig      *string `json:"ddns_config,omitempty"`
}

// Device represents a logical connected client device (PRD 0002), owning one or more
// network interfaces (MACs) and their associated IPv4/IPv6 addresses.
type Device struct {
	ID            string            `json:"id"`
	CustomName    string            `json:"custom_name,omitempty"`
	DisplayName   string            `json:"display_name"`
	Category      string            `json:"category"` // phone, laptop, desktop, server, iot, camera, tv, printer, gaming, network, other
	Notes         string            `json:"notes,omitempty"`
	ManagementURL string            `json:"management_url,omitempty"`
	Status        string            `json:"status"` // online, offline, archived
	ArchiveExempt            bool              `json:"archive_exempt"`
	Watched                  bool              `json:"watched"`
	WatchSuggestionDismissed bool              `json:"watch_suggestion_dismissed,omitempty"`
	FirstSeenAt   time.Time         `json:"first_seen_at"`
	LastSeenAt    time.Time         `json:"last_seen_at"`
	ArchivedAt    *time.Time        `json:"archived_at,omitempty"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
	Interfaces    []DeviceInterface `json:"interfaces"`
}

// DeviceInterface represents one network interface (keyed by normalized MAC) on a logical Device.
type DeviceInterface struct {
	ID              string          `json:"id"`
	DeviceID        string          `json:"device_id"`
	MAC             string          `json:"mac"`
	OUIVendor       string          `json:"oui_vendor,omitempty"`
	IsRandomizedMAC bool            `json:"is_randomized_mac"`
	Hostname        string          `json:"hostname,omitempty"`
	ConnectionType  string          `json:"connection_type"` // wired, wireless, unknown
	NodeID          string          `json:"node_id,omitempty"`
	NodeName        string          `json:"node_name,omitempty"`
	InterfaceName   string          `json:"interface_name,omitempty"`
	VLANID          int             `json:"vlan_id,omitempty"`
	VLANName        string          `json:"vlan_name,omitempty"`
	WirelessVIFID   string          `json:"wireless_vif_id,omitempty"`
	SSID            string          `json:"ssid,omitempty"`
	BSSID           string          `json:"bssid,omitempty"`
	SignalDBm       int             `json:"signal_dbm,omitempty"`
	Band            string          `json:"band,omitempty"`
	Channel         string          `json:"channel,omitempty"`
	TXRateMbps      float64         `json:"tx_rate_mbps,omitempty"`
	RXRateMbps      float64         `json:"rx_rate_mbps,omitempty"`
	InactiveMS      int             `json:"inactive_ms,omitempty"`
	Status          string          `json:"status"` // online, offline
	FirstSeenAt     time.Time       `json:"first_seen_at"`
	LastSeenAt      time.Time       `json:"last_seen_at"`
	LastSyncedAt    time.Time       `json:"last_synced_at"`
	Addresses       []DeviceAddress `json:"addresses"`
}

// DeviceAddress represents one IPv4 or IPv6 address associated with a DeviceInterface.
type DeviceAddress struct {
	ID                  string     `json:"id"`
	DeviceInterfaceID   string     `json:"device_interface_id"`
	IPAddress           string     `json:"ip_address"`
	IPVersion           int        `json:"ip_version"` // 4 or 6
	AddressMode         string     `json:"address_mode"` // dhcp_dynamic, dhcp_static, static_manual, external_dhcp, unknown
	DHCPServerID        string     `json:"dhcp_server_id,omitempty"`
	LeaseStartAt        *time.Time `json:"lease_start_at,omitempty"`
	LeaseEndAt          *time.Time `json:"lease_end_at,omitempty"`
	LeaseStartEstimated bool       `json:"lease_start_estimated"`
	IsActive            bool       `json:"is_active"`
	LastSeenAt          time.Time  `json:"last_seen_at"`
}

// DeviceMergeSuggestion surfaces a safe candidate pair of logical devices that may be the same physical machine.
type DeviceMergeSuggestion struct {
	ID          string    `json:"id"`
	DeviceAID   string    `json:"device_a_id"`
	DeviceAName string    `json:"device_a_name,omitempty"`
	DeviceBID   string    `json:"device_b_id"`
	DeviceBName string    `json:"device_b_name,omitempty"`
	Reason      string    `json:"reason"`
	Status      string    `json:"status"` // pending, dismissed, merged
	CreatedAt   time.Time `json:"created_at"`
}

// DeviceSettings stores configurable sync, archiving, and live traffic polling intervals.
type DeviceSettings struct {
	SyncIntervalSec       int       `json:"sync_interval_sec"`
	ArchiveAfterDays      int       `json:"archive_after_days"`
	ArchiveRandomizedDays int       `json:"archive_randomized_days"`
	TrafficPollSec        int       `json:"traffic_poll_sec"`
	AutoUpdateOUI         bool      `json:"auto_update_oui"`
	OUIUpdateDays         int       `json:"oui_update_days"`
	WatchKeywords         []string  `json:"watch_keywords"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// DeviceFilter captures multi-criteria query parameters for GET /api/v1/devices.
type DeviceFilter struct {
	Query           string
	Statuses        []string // online, offline, archived
	IncludeArchived bool
	ArchivedOnly    bool
	ConnectionTypes []string // wired, wireless, unknown
	VLANIDs         []int
	SSIDs           []string
	Bands           []string
	NodeIDs         []string
	AddressModes    []string
	Vendors         []string
	Categories      []string
	RandomizedOnly  bool
	MultiMACOnly    bool
	WatchedOnly     bool
	FirstSeenAfter  *time.Time
	LastSeenAfter   *time.Time
	Sort            string // last_seen, first_seen, name, status
	Order           string // asc, desc
}

// DeviceUpdateInput carries mutable user fields for PATCH /api/v1/devices/{id}.
type DeviceUpdateInput struct {
	CustomName    *string `json:"custom_name,omitempty"`
	Category      *string `json:"category,omitempty"`
	Notes         *string `json:"notes,omitempty"`
	ManagementURL *string `json:"management_url,omitempty"`
	ArchiveExempt            *bool   `json:"archive_exempt,omitempty"`
	Watched                  *bool   `json:"watched,omitempty"`
	WatchSuggestionDismissed *bool   `json:"watch_suggestion_dismissed,omitempty"`
	Action        string  `json:"action,omitempty"` // "", "archive", "unarchive"
}

// WatchedDeviceSuggestion recommends a critical/always-on device to mark as Watched.
type WatchedDeviceSuggestion struct {
	Device  Device   `json:"device"`
	Score   int      `json:"score"`
	Reasons []string `json:"reasons"`
}

// LatencyTarget configures one external WAN probe destination (e.g. 1.1.1.1, 8.8.8.8).
type LatencyTarget struct {
	Target  string `json:"target"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
}

// MetricsSettings stores polling cadence, WAN probe targets, fade TTL, and optional home map origin.
type MetricsSettings struct {
	PollIntervalSec int             `json:"poll_interval_sec"`
	LatencyTargets  []LatencyTarget `json:"latency_targets"`
	ExternalFadeSec int             `json:"external_fade_sec"`
	HomeLat         float64         `json:"home_lat"`
	HomeLon         float64         `json:"home_lon"`
	HomeLabel       string          `json:"home_label,omitempty"`
	AutoUpdateGeoIP bool            `json:"auto_update_geoip"`
	GeoIPUpdateDays int             `json:"geoip_update_days"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// InterfaceCounterState persists the previous counter sample for wrap/reboot-safe deltas.
type InterfaceCounterState struct {
	NodeID    string
	Ifname    string
	RXBytes   uint64
	TXBytes   uint64
	RXPackets uint64
	TXPackets uint64
	RXErrors  uint64
	TXErrors  uint64
	CPUTotal  uint64
	CPUIdle   uint64
	SampledAt time.Time
}

// NodeHealthPoint represents one time-series sample of an OpenWRT node's load, CPU, RAM, temp, and clients.
type NodeHealthPoint struct {
	NodeID        string    `json:"node_id"`
	Tier          string    `json:"tier"`
	BucketTS      time.Time `json:"bucket_ts"`
	Load1m        float64   `json:"load_1m"`
	Load5m        float64   `json:"load_5m"`
	Load15m       float64   `json:"load_15m"`
	CPUPct        float64   `json:"cpu_pct"`
	MemUsedBytes  uint64    `json:"mem_used_bytes"`
	MemTotalBytes uint64    `json:"mem_total_bytes"`
	UptimeSec     int64     `json:"uptime_sec"`
	TempC         float64   `json:"temp_c,omitempty"`
	ClientsWiFi   int       `json:"clients_wifi"`
	ClientsWired  int       `json:"clients_wired"`
}

// InterfaceTrafficPoint represents one time-series sample of an interface's RX/TX throughput and byte volume.
type InterfaceTrafficPoint struct {
	NodeID     string    `json:"node_id"`
	Ifname     string    `json:"ifname"`
	Kind       string    `json:"kind"` // wan, vlan, wifi, wired, trunk, other
	VLANID     int       `json:"vlan_id,omitempty"`
	SSID       string    `json:"ssid,omitempty"`
	Tier       string    `json:"tier"`
	BucketTS   time.Time `json:"bucket_ts"`
	RXBpsAvg   float64   `json:"rx_bps_avg"`
	TXBpsAvg   float64   `json:"tx_bps_avg"`
	RXBpsMax   float64   `json:"rx_bps_max"`
	TXBpsMax   float64   `json:"tx_bps_max"`
	RXBytesSum uint64    `json:"rx_bytes_sum"`
	TXBytesSum uint64    `json:"tx_bytes_sum"`
	RXErrors   uint64    `json:"rx_errors,omitempty"`
	TXErrors   uint64    `json:"tx_errors,omitempty"`
}

// WANStatusSnapshot stores the latest observed WAN link status and public IPs on a gateway node.
type WANStatusSnapshot struct {
	NodeID    string    `json:"node_id"`
	WANIfname string    `json:"wan_ifname"`
	Status    string    `json:"status"` // up, down, degraded
	Proto     string    `json:"proto,omitempty"`
	IPv4      string    `json:"ipv4,omitempty"`
	IPv6      string    `json:"ipv6,omitempty"`
	GatewayIP string    `json:"gateway_ip,omitempty"`
	UptimeSec int64     `json:"uptime_sec"`
	UpdatedAt time.Time `json:"updated_at"`
}

// WANLatencyPoint represents one time-series sample of external WAN latency & packet loss for one target.
type WANLatencyPoint struct {
	Target        string    `json:"target"`
	Label         string    `json:"label,omitempty"`
	Tier          string    `json:"tier"`
	BucketTS      time.Time `json:"bucket_ts"`
	RTTAvgMS      float64   `json:"rtt_avg_ms"`
	RTTMinMS      float64   `json:"rtt_min_ms"`
	RTTMaxMS      float64   `json:"rtt_max_ms"`
	JitterMS      float64   `json:"jitter_ms"`
	PacketLossPct float64   `json:"packet_loss_pct"`
	Samples       int       `json:"samples"`
}

// --- PRD 0004: Syslog Ingestion, Log Explorer & Unified Alerting ---

// SyslogSettings stores direct listener configuration (off by default), retention, and quiet hours.
type SyslogSettings struct {
	ListenerEnabled    bool      `json:"listener_enabled"`
	ListenerUDPEnabled bool      `json:"listener_udp_enabled"`
	ListenerTCPEnabled bool      `json:"listener_tcp_enabled"`
	ListenerPort       int       `json:"listener_port"`
	RateLimitPerSec    int       `json:"rate_limit_per_sec"`
	RetentionDays      int       `json:"retention_days"`
	MaxRows            int       `json:"max_rows"`
	QuietHoursEnabled  bool      `json:"quiet_hours_enabled"`
	QuietHoursStart    string    `json:"quiet_hours_start"`
	QuietHoursEnd      string    `json:"quiet_hours_end"`
	QuietAllowCritical bool      `json:"quiet_allow_critical"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// SyslogSource represents an external Linux rsyslog/syslog-ng server polled over SSH.
type SyslogSource struct {
	ID                    string           `json:"id"`
	Name                  string           `json:"name"`
	Host                  string           `json:"host"`
	Port                  int              `json:"port"`
	Username              string           `json:"username"`
	AuthMethod            string           `json:"auth_method"` // password, key
	HasPassword           bool             `json:"has_password"`
	HasSSHKey             bool             `json:"has_ssh_key"`
	SSHHostKeyFingerprint string           `json:"ssh_host_key_fingerprint,omitempty"`
	BaseDir               string           `json:"base_dir"`
	FilePattern           string           `json:"file_pattern"`
	PollIntervalSec       int              `json:"poll_interval_sec"`
	Enabled               bool             `json:"enabled"`
	LastStatus            string           `json:"last_status"`
	LastError             string           `json:"last_error,omitempty"`
	LastSyncAt            *time.Time       `json:"last_sync_at,omitempty"`
	NodeFiles             []SyslogNodeFile `json:"node_files,omitempty"`
	CreatedAt             time.Time        `json:"created_at"`
	UpdatedAt             time.Time        `json:"updated_at"`
}

// SyslogSourceInput holds create/update fields including plaintext credentials (encrypted before storage).
type SyslogSourceInput struct {
	Name            string `json:"name"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	AuthMethod      string `json:"auth_method"`
	Password        string `json:"password,omitempty"`
	SSHKey          string `json:"ssh_key,omitempty"`
	BaseDir         string `json:"base_dir"`
	FilePattern     string `json:"file_pattern"`
	PollIntervalSec int    `json:"poll_interval_sec"`
	Enabled         bool   `json:"enabled"`
}

// SyslogNodeFile maps one PRD 0001 OpenWRT node to its per-node log file on an external syslog server.
type SyslogNodeFile struct {
	SourceID  string    `json:"source_id"`
	NodeID    string    `json:"node_id"`
	NodeName  string    `json:"node_name,omitempty"`
	FilePath  string    `json:"file_path"`
	Status    string    `json:"status"` // matched, needs_path, excluded
	UpdatedAt time.Time `json:"updated_at"`
}

// SyslogCheckpoint persists rotation-safe inode + byte offset per tailed log file.
type SyslogCheckpoint struct {
	SourceID   string
	NodeID     string
	FilePath   string
	Inode      uint64
	ByteOffset int64
	UpdatedAt  time.Time
}

// SyslogHostAlias maps an unrecognized syslog source IP or hostname to a PRD 0001 OpenWRT node.
type SyslogHostAlias struct {
	ID        string    `json:"id"`
	Pattern   string    `json:"pattern"`
	NodeID    string    `json:"node_id"`
	NodeName  string    `json:"node_name,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// SyslogEntry represents one parsed, normalized syslog message stored in SQLite + FTS5.
type SyslogEntry struct {
	ID         int64     `json:"id"`
	ReceivedAt time.Time `json:"received_at"`
	EventTS    time.Time `json:"event_ts"`
	NodeID     string    `json:"node_id,omitempty"`
	NodeName   string    `json:"node_name,omitempty"`
	DeviceID   string    `json:"device_id,omitempty"`
	DeviceName string    `json:"device_name,omitempty"`
	SourceIP   string    `json:"source_ip,omitempty"`
	SourceHost string    `json:"source_host,omitempty"`
	Facility   int       `json:"facility"`
	Severity   int       `json:"severity"` // 0 Emergency .. 7 Debug
	AppName    string    `json:"app_name,omitempty"`
	PID        string    `json:"pid,omitempty"`
	EventType  string    `json:"event_type,omitempty"`
	Message    string    `json:"message"`
	RawLine    string    `json:"raw_line,omitempty"`
}

// SyslogQuery defines multi-criteria + FTS5 search filters shared by Log Explorer and Syslog Alert Rules.
type SyslogQuery struct {
	Q              string     `json:"q,omitempty"`
	Regex          string     `json:"regex,omitempty"`
	Exclude        string     `json:"exclude,omitempty"`
	NodeIDs        []string   `json:"node_ids,omitempty"`
	IncludeUnowned bool       `json:"include_unassigned,omitempty"`
	SeverityMax    *int       `json:"severity_max,omitempty"`
	Severities     []int      `json:"severities,omitempty"`
	AppNames       []string   `json:"app_names,omitempty"`
	DeviceID       string     `json:"device_id,omitempty"`
	HideSelfSSH    bool       `json:"hide_self_ssh,omitempty"`
	From           *time.Time `json:"from,omitempty"`
	To             *time.Time `json:"to,omitempty"`
	BeforeID       int64      `json:"before_id,omitempty"`
	Limit          int        `json:"limit,omitempty"`
}

// NodeLogCounts summarizes 24h warning and error counts for one OpenWRT node.
type NodeLogCounts struct {
	NodeID       string `json:"node_id"`
	NodeName     string `json:"node_name"`
	ErrorCount   int    `json:"error_count"`   // severity <= 3 (Emergency..Error)
	WarningCount int    `json:"warning_count"` // severity == 4 (Warning)
	TotalCount   int    `json:"total_count"`
}

// SyslogSummary is returned by GET /api/v1/logs/summary.
type SyslogSummary struct {
	WindowHours  int             `json:"window_hours"`
	TotalCount   int             `json:"total_count"`
	ErrorCount   int             `json:"error_count"`
	WarningCount int             `json:"warning_count"`
	ByNode       []NodeLogCounts `json:"by_node"`
	RecentIssues []SyslogEntry   `json:"recent_issues"`
}

// AlertChannelConfig holds provider-specific settings (encrypted at rest in alert_channels.config_encrypted).
type AlertChannelConfig struct {
	// Discord
	WebhookURL string `json:"webhook_url,omitempty"`
	Username   string `json:"username,omitempty"`
	// Pushover
	AppToken string `json:"app_token,omitempty"`
	UserKey  string `json:"user_key,omitempty"`
	Sound    string `json:"sound,omitempty"`
	Device   string `json:"device,omitempty"`
	// ntfy
	ServerURL string `json:"server_url,omitempty"`
	Topic     string `json:"topic,omitempty"`
	AuthToken string `json:"auth_token,omitempty"`
	ClickURL  string `json:"click_url,omitempty"`
	// Generic Webhook
	URL          string            `json:"url,omitempty"`
	Method       string            `json:"method,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	BodyTemplate string            `json:"body_template,omitempty"`
}

// AlertChannel represents one configured notification destination (with secrets masked in API views).
type AlertChannel struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Provider    string             `json:"provider"` // discord, pushover, ntfy, webhook
	Config      AlertChannelConfig `json:"config"`
	MinSeverity string             `json:"min_severity"` // info, warning, critical
	Enabled     bool               `json:"enabled"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

// AlertRule defines a unified alerting rule across syslog, wan, node, dhcp, and device domains.
type AlertRule struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	Category       string         `json:"category"` // syslog, wan, node, dhcp, device
	Severity       string         `json:"severity"` // info, warning, critical
	Condition      map[string]any `json:"condition"`
	ChannelIDs     []string       `json:"channel_ids"`
	CooldownSec    int            `json:"cooldown_sec"`
	NotifyRecovery bool           `json:"notify_recovery"`
	Enabled        bool           `json:"enabled"`
	IsBuiltin      bool           `json:"is_builtin"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// AlertEvent represents a fired, acknowledged, or resolved alert instance.
type AlertEvent struct {
	ID              string          `json:"id"`
	RuleID          string          `json:"rule_id,omitempty"`
	RuleName        string          `json:"rule_name"`
	ScopeKey        string          `json:"scope_key,omitempty"`
	Status          string          `json:"status"` // firing, acknowledged, resolved
	Severity        string          `json:"severity"`
	Title           string          `json:"title"`
	Summary         string          `json:"summary"`
	Context         map[string]any  `json:"context,omitempty"`
	FiredAt         time.Time       `json:"fired_at"`
	LastTriggeredAt time.Time       `json:"last_triggered_at"`
	AcknowledgedAt  *time.Time      `json:"acknowledged_at,omitempty"`
	ResolvedAt      *time.Time      `json:"resolved_at,omitempty"`
	Deliveries      []AlertDelivery `json:"deliveries,omitempty"`
}

// AlertDelivery tracks per-channel notification dispatch status and diagnostics.
type AlertDelivery struct {
	ID           string     `json:"id"`
	AlertEventID string     `json:"alert_event_id"`
	ChannelID    string     `json:"channel_id,omitempty"`
	ChannelName  string     `json:"channel_name"`
	Status       string     `json:"status"` // pending, sent, failed
	Attempts     int        `json:"attempts"`
	HTTPStatus   int        `json:"http_status,omitempty"`
	ErrorMessage string     `json:"error_message,omitempty"`
	SentAt       *time.Time `json:"sent_at,omitempty"`
}
