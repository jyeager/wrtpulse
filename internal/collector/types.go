package collector

import (
	"context"

	"github.com/jyeager/wrtpulse/internal/store"
)

// DiscoveryAdapter abstracts SSH and ubus HTTP/HTTPS router transports.
type DiscoveryAdapter interface {
	TestConnection(ctx context.Context, node store.Node, creds store.NodeCredentials) (TestResult, error)
	Discover(ctx context.Context, node store.Node, creds store.NodeCredentials) (NodeSnapshot, error)
}

// CapabilityEnabler is implemented by transports that support explicit,
// user-confirmed telemetry capability setup (e.g., SSH sysctl helper).
type CapabilityEnabler interface {
	EnableConntrackAcct(ctx context.Context, node store.Node, creds store.NodeCredentials, persist bool) error
}

// TestResult summarizes a connectivity check against an OpenWRT node.
type TestResult struct {
	Reachable             bool   `json:"reachable"`
	Hostname              string `json:"hostname,omitempty"`
	Model                 string `json:"model,omitempty"`
	ReleaseVersion        string `json:"release_version,omitempty"`
	SSHHostKeyFingerprint string `json:"ssh_host_key_fingerprint,omitempty"`
	LatencyMS             int64  `json:"latency_ms"`
}

// NodeSnapshot is the normalized, transport-agnostic discovery output for one OpenWRT node.
type NodeSnapshot struct {
	NodeID                string
	SSHHostKeyFingerprint string
	Facts                 store.NodeFacts
	Interfaces            []InterfaceInfo
	VLANs                 []store.VLAN
	DHCPServers           []store.DHCPServer
	DHCPPools             []store.DHCPPool
	WirelessRadios        []store.WirelessRadio
	WirelessVIFs          []store.WirelessVIF
	FDBEntries            []FDBEntry
	LLDPNeighbors         []LLDPNeighbor
	MeshPeers             []MeshPeer
	Neighbors             []NeighborHint
	Routes                []RouteHint
	Warnings              []string
}

// InterfaceInfo captures an OpenWRT L3 network interface from network.interface dump.
type InterfaceInfo struct {
	Name        string
	Device      string
	Proto       string
	MAC         string
	IPv4        []string
	IPv6        []string
	GatewayIP   string
	DHCPServer  string
	Up          bool
	UptimeSec   int64
}

// FDBEntry represents one learned MAC entry from `bridge fdb show`.
type FDBEntry struct {
	MAC       string
	Port      string
	VLANID    int
	Permanent bool
	Self      bool
}

// LLDPNeighbor captures an adjacent node reported by `lldpctl -f json`.
type LLDPNeighbor struct {
	LocalPort      string
	RemoteSysName  string
	RemoteChassis  string // MAC if available
	RemotePort     string
	RemoteMgmtIPs  []string
}

// MeshPeer captures a connected 802.11s/WDS wireless mesh neighbor from `iw station dump`.
type MeshPeer struct {
	LocalIfname string
	PeerMAC     string
	SignalDBm   int
}

// NeighborHint captures an ARP/NDP neighbor entry from `ip -j neigh show`.
type NeighborHint struct {
	IP     string
	MAC    string
	Device string
	State  string
}

// RouteHint captures a routing entry from `ip -j route show`.
type RouteHint struct {
	Destination string
	Gateway     string
	Device      string
}
