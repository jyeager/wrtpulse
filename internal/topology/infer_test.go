package topology

import (
	"testing"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestInferFDBVLANsAndMeshAlternatePath(t *testing.T) {
	nodes := []store.Node{
		{ID: "node_gw", DisplayName: "Main Router", Host: "192.0.2.1"},
		{ID: "node_ap1", DisplayName: "Office AP", Host: "192.0.2.2"},
		{ID: "node_ap2", DisplayName: "Garage AP", Host: "192.0.2.3"},
	}

	snapshots := map[string]collector.NodeSnapshot{
		"node_gw": {
			NodeID: "node_gw",
			Facts: store.NodeFacts{
				Hostname:     "gw-main",
				MACAddresses: []string{"02:00:00:00:01:01"},
			},
			VLANs: []store.VLAN{
				{VLANID: 10, Ports: []store.VLANPort{{PortName: "lan2", Tagged: true}}},
				{VLANID: 20, Ports: []store.VLANPort{{PortName: "lan2", Tagged: true}}},
			},
			FDBEntries: []collector.FDBEntry{
				// Both APs behind lan2 -> indirect/intermediate device (e.g. MoCA/switch)
				{MAC: "02:00:00:00:02:01", Port: "lan2", VLANID: 10},
				{MAC: "02:00:00:00:03:01", Port: "lan2", VLANID: 10},
			},
		},
		"node_ap1": {
			NodeID: "node_ap1",
			Facts: store.NodeFacts{
				Hostname:     "ap-office",
				MACAddresses: []string{"02:00:00:00:02:01"},
			},
			WirelessVIFs: []store.WirelessVIF{
				{Ifname: "phy0-mesh0", Mode: "mesh", MeshID: "home-mesh", BSSID: "02:00:00:00:02:11", VLANID: 10},
			},
			MeshPeers: []collector.MeshPeer{
				{LocalIfname: "phy0-mesh0", PeerMAC: "02:00:00:00:03:11", SignalDBm: -60},
			},
		},
		"node_ap2": {
			NodeID: "node_ap2",
			Facts: store.NodeFacts{
				Hostname:     "ap-garage",
				MACAddresses: []string{"02:00:00:00:03:01"},
			},
			WirelessVIFs: []store.WirelessVIF{
				{Ifname: "phy0-mesh0", Mode: "mesh", MeshID: "home-mesh", BSSID: "02:00:00:00:03:11", VLANID: 10},
			},
		},
	}

	links := Infer(nodes, snapshots)
	if len(links) != 3 {
		t.Fatalf("len(links) = %d, want 3 (2 indirect FDB + 1 wireless_mesh): %+v", len(links), links)
	}

	foundIndirect := 0
	foundMesh := 0
	for _, l := range links {
		if l.Medium == "indirect" {
			foundIndirect++
			if len(l.VLANIDs) != 2 || l.VLANIDs[0] != 10 || l.VLANIDs[1] != 20 {
				t.Errorf("expected VLANs [10 20] on indirect link, got %v", l.VLANIDs)
			}
		}
		if l.Medium == "wireless_mesh" {
			foundMesh++
			if l.Confidence != "high" || l.PathRole != "mesh_peer" {
				t.Errorf("unexpected mesh link metadata: %+v", l)
			}
		}
	}
	if foundIndirect != 2 || foundMesh != 1 {
		t.Errorf("foundIndirect=%d foundMesh=%d, want 2 and 1", foundIndirect, foundMesh)
	}
}

func TestInferMeshCarryingMultipleVLANs(t *testing.T) {
	nodes := []store.Node{
		{ID: "node_a", DisplayName: "Router A", Host: "192.0.2.1"},
		{ID: "node_b", DisplayName: "Mesh B", Host: "192.0.2.2"},
	}
	snapshots := map[string]collector.NodeSnapshot{
		"node_a": {
			NodeID: "node_a",
			Facts:  store.NodeFacts{MACAddresses: []string{"02:00:00:00:10:01"}},
			VLANs: []store.VLAN{
				{VLANID: 10, Ports: []store.VLANPort{{PortName: "phy0-mesh0", Tagged: true}}},
				{VLANID: 20, Ports: []store.VLANPort{{PortName: "phy0-mesh0", Tagged: true}}},
				{VLANID: 30, Ports: []store.VLANPort{{PortName: "phy0-mesh0", Tagged: true}}},
			},
			WirelessVIFs: []store.WirelessVIF{
				{Ifname: "phy0-mesh0", Mode: "mesh", MeshID: "home-mesh", BSSID: "02:00:00:00:10:11"},
			},
			MeshPeers: []collector.MeshPeer{
				{LocalIfname: "phy0-mesh0", PeerMAC: "02:00:00:00:20:11", SignalDBm: -55},
			},
		},
		"node_b": {
			NodeID: "node_b",
			Facts:  store.NodeFacts{MACAddresses: []string{"02:00:00:00:20:01"}},
			VLANs: []store.VLAN{
				{VLANID: 10}, {VLANID: 20}, {VLANID: 30},
			},
			WirelessVIFs: []store.WirelessVIF{
				{Ifname: "phy0-mesh0", Mode: "mesh", MeshID: "home-mesh", BSSID: "02:00:00:00:20:11"},
			},
		},
	}

	links := Infer(nodes, snapshots)
	if len(links) != 1 || links[0].Medium != "wireless_mesh" {
		t.Fatalf("expected 1 wireless_mesh link, got %+v", links)
	}
	if len(links[0].VLANIDs) != 3 || links[0].VLANIDs[0] != 10 || links[0].VLANIDs[1] != 20 || links[0].VLANIDs[2] != 30 {
		t.Fatalf("expected mesh link VLANs [10 20 30], got %v", links[0].VLANIDs)
	}
}
