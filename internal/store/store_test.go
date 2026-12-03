package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jyeager/wrtpulse/internal/crypto"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	c, err := crypto.LoadOrCreateMasterKey(dir, "unit-test-master-key")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	s, err := Open(context.Background(), filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestNodeCRUDAndCredentialEncryption(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	pass := "router-secret-123"
	created, err := s.CreateNode(ctx, NodeInput{
		DisplayName:  "Main Gateway",
		Host:         "192.0.2.1",
		Transport:    TransportSSH,
		Username:     "root",
		Password:     &pass,
		RoleOverride: "gateway",
		Tags:         []string{"primary", "wan"},
		Notes:        "Primary OpenWRT router",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if created.Port != 22 {
		t.Errorf("default SSH port = %d, want 22", created.Port)
	}
	if !created.HasPassword || created.HasSSHKey {
		t.Errorf("HasPassword=%v HasSSHKey=%v, want true/false", created.HasPassword, created.HasSSHKey)
	}

	// Verify duplicate host returns ErrConflict.
	if _, err := s.CreateNode(ctx, NodeInput{Host: "192.0.2.1"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate CreateNode err = %v, want ErrConflict", err)
	}

	// Verify credentials are encrypted in raw SQLite column and decrypt cleanly.
	var rawPassEnc string
	if err := s.db.QueryRowContext(ctx, `SELECT password_enc FROM nodes WHERE id = ?`, created.ID).Scan(&rawPassEnc); err != nil {
		t.Fatalf("query raw password_enc: %v", err)
	}
	if rawPassEnc == pass {
		t.Fatal("password was stored in plaintext in SQLite")
	}
	creds, err := s.GetNodeCredentials(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetNodeCredentials: %v", err)
	}
	if creds.Password != pass {
		t.Errorf("decrypted password = %q, want %q", creds.Password, pass)
	}

	// Update display name without passing password -> existing password preserved.
	updated, err := s.UpdateNode(ctx, created.ID, NodeInput{
		DisplayName: "Main Router Renamed",
		Host:        "192.0.2.1",
		Transport:   TransportSSH,
		Port:        2222,
		Username:    "root",
	})
	if err != nil {
		t.Fatalf("UpdateNode: %v", err)
	}
	if updated.DisplayName != "Main Router Renamed" || updated.Port != 2222 || !updated.HasPassword {
		t.Errorf("unexpected updated node: %+v", updated)
	}

	// Hydrate full environment snapshot.
	env, err := s.LoadEnvironment(ctx)
	if err != nil {
		t.Fatalf("LoadEnvironment: %v", err)
	}
	if len(env.Nodes) != 1 || env.Nodes[0].ID != created.ID {
		t.Fatalf("LoadEnvironment nodes = %+v, want 1 node", env.Nodes)
	}

	// Delete node.
	if err := s.DeleteNode(ctx, created.ID); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}
	if _, err := s.GetNode(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetNode after delete err = %v, want ErrNotFound", err)
	}
}

func TestDiscoveryPersistenceDriftAndDumbDeviceInsertion(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	gw, err := s.CreateNode(ctx, NodeInput{DisplayName: "Gateway", Host: "192.0.2.1", Transport: TransportSSH})
	if err != nil {
		t.Fatalf("CreateNode gw: %v", err)
	}
	ap, err := s.CreateNode(ctx, NodeInput{DisplayName: "Office AP", Host: "192.0.2.2", Transport: TransportUbus})
	if err != nil {
		t.Fatalf("CreateNode ap: %v", err)
	}

	// First discovery run.
	_, err = s.SaveNodeDiscovery(ctx, NodeDiscoveryPayload{
		NodeID: gw.ID,
		Facts:  NodeFacts{Hostname: "gw-main", ReleaseVersion: "24.10.0"},
		VLANs: []VLAN{
			{VLANID: 10, Name: "lan", SubnetCIDR: "192.0.2.0/24", TrustedInternal: true},
			{VLANID: 50, Name: "guest", SubnetCIDR: "198.51.100.0/24", TrustedInternal: true},
		},
		DHCPServers: []DHCPServer{
			{VLANID: 10, ServerIP: "192.0.2.1", SourceType: "openwrt_managed", Expected: true},
		},
		WirelessVIFs: []WirelessVIF{
			{RadioName: "radio0", SSID: "HomeNet", Mode: "ap", VLANID: 10},
		},
	})
	if err != nil {
		t.Fatalf("SaveNodeDiscovery #1: %v", err)
	}

	// Mark Guest VLAN 50 as untrusted internal (PRD 0005 override) and ensure rescan preserves it.
	vlans, _ := s.ListVLANs(ctx)
	for _, v := range vlans {
		if v.VLANID == 50 {
			if err := s.UpdateVLANTrust(ctx, v.ID, false); err != nil {
				t.Fatalf("UpdateVLANTrust: %v", err)
			}
		}
	}

	// Second discovery run with firmware upgrade and added VLAN 30 -> drift recorded & Guest trust preserved.
	changes, err := s.SaveNodeDiscovery(ctx, NodeDiscoveryPayload{
		NodeID: gw.ID,
		Facts:  NodeFacts{Hostname: "gw-main", ReleaseVersion: "24.10.1"},
		VLANs: []VLAN{
			{VLANID: 10, Name: "lan", SubnetCIDR: "192.0.2.0/24", TrustedInternal: true},
			{VLANID: 30, Name: "iot", SubnetCIDR: "203.0.113.0/24", TrustedInternal: true},
			{VLANID: 50, Name: "guest", SubnetCIDR: "198.51.100.0/24", TrustedInternal: true},
		},
	})
	if err != nil {
		t.Fatalf("SaveNodeDiscovery #2: %v", err)
	}
	if len(changes) < 2 {
		t.Fatalf("expected drift changes (firmware + vlan_added), got %+v", changes)
	}
	trusted, untrusted, err := s.TrustedAndUntrustedVLANPrefixes(ctx)
	if err != nil {
		t.Fatalf("TrustedAndUntrustedVLANPrefixes: %v", err)
	}
	if len(trusted) != 2 || len(untrusted) != 1 || untrusted[0].String() != "198.51.100.0/24" {
		t.Fatalf("VLAN trust override lost on rescan: trusted=%v untrusted=%v", trusted, untrusted)
	}

	// Create inferred link gw -> ap carrying VLANs 10, 30, then insert a MoCA adapter into it!
	inferredLink, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind:     "node",
		SourceID:       gw.ID,
		SourcePort:     "lan2",
		TargetKind:     "node",
		TargetID:       ap.ID,
		TargetPort:     "lan1",
		Medium:         "wired",
		VLANIDs:        []int{10, 30},
		Confidence:     "medium",
		ManualOverride: false,
	})
	if err != nil {
		t.Fatalf("CreateTopologyLink: %v", err)
	}
	moca, err := s.CreateTopologyDevice(ctx, TopologyDeviceInput{
		Name:       "Office MoCA 2.5",
		DeviceType: "moca_adapter",
		Category:   "infrastructure",
		Location:   "Office",
		VLANIDs:    []int{10, 30},
	})
	if err != nil {
		t.Fatalf("CreateTopologyDevice: %v", err)
	}
	splitLinks, err := s.InsertIntermediateDevice(ctx, inferredLink.ID, moca.ID, "moca")
	if err != nil {
		t.Fatalf("InsertIntermediateDevice: %v", err)
	}
	if len(splitLinks) != 2 || len(splitLinks[0].VLANIDs) != 2 || splitLinks[0].Medium != "moca" {
		t.Fatalf("unexpected split links: %+v", splitLinks)
	}

	// Re-running topology inference must NOT resurrect the suppressed direct link or wipe the MoCA links.
	if err := s.ReconcileInferredLinks(ctx, []TopologyLink{
		{SourceKind: "node", SourceID: gw.ID, TargetKind: "node", TargetID: ap.ID, Medium: "wired", VLANIDs: []int{10, 30}, Confidence: "medium"},
	}); err != nil {
		t.Fatalf("ReconcileInferredLinks: %v", err)
	}
	allLinks, _ := s.ListTopologyLinks(ctx)
	activeCount := 0
	for _, l := range allLinks {
		if !l.Suppressed {
			activeCount++
		}
	}
	if activeCount != 2 {
		t.Fatalf("expected 2 active MoCA links (direct link suppressed), got %d active out of %d", activeCount, len(allLinks))
	}

	// Removing the MoCA device cleans up its links and allows rescanning to restore the discovered direct link.
	if err := s.DeleteTopologyDevice(ctx, moca.ID); err != nil {
		t.Fatalf("DeleteTopologyDevice: %v", err)
	}
	if err := s.ReconcileInferredLinks(ctx, []TopologyLink{
		{SourceKind: "node", SourceID: gw.ID, TargetKind: "node", TargetID: ap.ID, Medium: "wired", VLANIDs: []int{10, 30}, Confidence: "medium"},
	}); err != nil {
		t.Fatalf("ReconcileInferredLinks after device delete: %v", err)
	}
	restored, _ := s.ListTopologyLinks(ctx)
	if len(restored) != 1 || restored[0].ManualOverride {
		t.Fatalf("expected 1 restored inferred link after removing MoCA device, got %+v", restored)
	}
}

func TestDiscoveredLinksPreservedUntilManualPortOverride(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	gw, err := s.CreateNode(ctx, NodeInput{DisplayName: "Gateway", Host: "192.0.2.1", Transport: TransportSSH})
	if err != nil {
		t.Fatalf("CreateNode gw: %v", err)
	}
	ap, err := s.CreateNode(ctx, NodeInput{DisplayName: "Office AP", Host: "192.0.2.2", Transport: TransportSSH})
	if err != nil {
		t.Fatalf("CreateNode ap: %v", err)
	}
	mesh, err := s.CreateNode(ctx, NodeInput{DisplayName: "Garage Mesh", Host: "192.0.2.3", Transport: TransportSSH})
	if err != nil {
		t.Fatalf("CreateNode mesh: %v", err)
	}

	// Initial full discovery creates wired links gw<->ap, gw<->mesh, plus wireless_mesh ap<->mesh.
	if err := s.ReconcileInferredLinks(ctx, []TopologyLink{
		{SourceKind: "node", SourceID: gw.ID, TargetKind: "node", TargetID: ap.ID, Medium: "wired", VLANIDs: []int{10}, Confidence: "medium"},
		{SourceKind: "node", SourceID: gw.ID, TargetKind: "node", TargetID: mesh.ID, Medium: "inferred_l3", VLANIDs: []int{10}, Confidence: "low"},
		{SourceKind: "node", SourceID: ap.ID, TargetKind: "node", TargetID: mesh.ID, Medium: "wireless_mesh", VLANIDs: []int{10}, Confidence: "high"},
	}); err != nil {
		t.Fatalf("initial ReconcileInferredLinks: %v", err)
	}

	// Partial/empty reconcile (simulating single-node discovery after server restart) MUST keep all 3 discovered links.
	if err := s.ReconcileInferredLinks(ctx, nil); err != nil {
		t.Fatalf("empty ReconcileInferredLinks: %v", err)
	}
	links, _ := s.ListTopologyLinks(ctx)
	if len(links) != 3 {
		t.Fatalf("expected all 3 discovered links preserved across partial rescan, got %d: %+v", len(links), links)
	}

	// Attaching an unmanaged switch ONLY to gw must NOT remove discovered gw<->ap or gw<->mesh links.
	sw, err := s.CreateTopologyDevice(ctx, TopologyDeviceInput{
		Name:       "Core Switch",
		DeviceType: "unmanaged_switch",
		Category:   "infrastructure",
		PortCount:  8,
	})
	if err != nil {
		t.Fatalf("CreateTopologyDevice sw: %v", err)
	}
	if _, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind:     "node",
		SourceID:       gw.ID,
		SourcePort:     "lan2",
		TargetKind:     "topology_device",
		TargetID:       sw.ID,
		TargetPort:     "port1",
		Medium:         "wired",
		VLANIDs:        []int{10},
		ManualOverride: true,
	}); err != nil {
		t.Fatalf("CreateTopologyLink gw->sw: %v", err)
	}
	links, _ = s.ListTopologyLinks(ctx)
	if len(links) != 4 {
		t.Fatalf("expected 3 discovered + 1 manual gw->sw = 4 links, got %d", len(links))
	}

	// Connecting sw -> ap completes a manual physical path gw -> sw -> ap, superseding ONLY inferred gw<->ap.
	if _, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind:     "topology_device",
		SourceID:       sw.ID,
		SourcePort:     "port2",
		TargetKind:     "node",
		TargetID:       ap.ID,
		TargetPort:     "lan1",
		Medium:         "wired",
		VLANIDs:        []int{10},
		ManualOverride: true,
	}); err != nil {
		t.Fatalf("CreateTopologyLink sw->ap: %v", err)
	}
	links, _ = s.ListTopologyLinks(ctx)
	// Expected remaining: manual gw->sw, manual sw->ap, inferred gw<->mesh, inferred wireless_mesh ap<->mesh.
	if len(links) != 4 {
		t.Fatalf("expected 4 links (inferred gw<->ap superseded by manual path), got %d: %+v", len(links), links)
	}

	// Adding a direct port-specific manual link gw (lan3) <-> mesh (lan1) supersedes inferred gw<->mesh.
	if _, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind:     "node",
		SourceID:       gw.ID,
		SourcePort:     "lan3",
		TargetKind:     "node",
		TargetID:       mesh.ID,
		TargetPort:     "lan1",
		Medium:         "wired",
		VLANIDs:        []int{10, 20},
		ManualOverride: true,
	}); err != nil {
		t.Fatalf("CreateTopologyLink gw->mesh: %v", err)
	}
	links, _ = s.ListTopologyLinks(ctx)
	// Expected remaining: manual gw->sw, manual sw->ap, manual gw->mesh, inferred wireless_mesh ap<->mesh.
	if len(links) != 4 {
		t.Fatalf("expected 4 links (inferred gw<->mesh superseded by manual port link), got %d: %+v", len(links), links)
	}
	foundMesh := false
	foundManualGwMesh := false
	for _, l := range links {
		if l.Medium == "wireless_mesh" && !l.ManualOverride {
			foundMesh = true
		}
		if l.ManualOverride && l.SourcePort == "lan3" && l.TargetPort == "lan1" {
			foundManualGwMesh = true
		}
	}
	if !foundMesh || !foundManualGwMesh {
		t.Fatalf("expected wireless_mesh preserved (%v) and manual gw->mesh present (%v)", foundMesh, foundManualGwMesh)
	}

	// Verify device icon and topology layout persistence (Migration v3).
	updatedGW, err := s.UpdateNodeIcon(ctx, gw.ID, "router")
	if err != nil || updatedGW.Icon != "router" {
		t.Fatalf("UpdateNodeIcon = (%+v, %v), want icon=router", updatedGW, err)
	}
	savedLayout, err := s.SaveTopologyLayout(ctx, "node:"+gw.ID+",topology_device:"+sw.ID, map[string]TopologyPosition{
		"node:" + gw.ID:            {X: 320, Y: 180},
		"topology_device:" + sw.ID: {X: 540, Y: 310},
	})
	if err != nil || len(savedLayout.Positions) != 2 {
		t.Fatalf("SaveTopologyLayout = (%+v, %v)", savedLayout, err)
	}
	env, err := s.LoadEnvironment(ctx)
	if err != nil || env.TopologyLayout == nil || env.TopologyLayout.Positions["node:"+gw.ID].X != 320 {
		t.Fatalf("LoadEnvironment topology_layout = %+v, err = %v", env.TopologyLayout, err)
	}
	if err := s.ClearTopologyLayout(ctx); err != nil {
		t.Fatalf("ClearTopologyLayout: %v", err)
	}
	if cleared, err := s.GetTopologyLayout(ctx); err != nil || cleared != nil {
		t.Fatalf("GetTopologyLayout after clear = (%+v, %v), want nil", cleared, err)
	}
}

func TestPhysicalPortUniquenessAndSamePortDeduplication(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	gw, _ := s.CreateNode(ctx, NodeInput{DisplayName: "Gateway", Host: "192.0.2.1", Transport: TransportSSH})
	ap, _ := s.CreateNode(ctx, NodeInput{DisplayName: "Office AP", Host: "192.0.2.2", Transport: TransportSSH})
	sw, _ := s.CreateTopologyDevice(ctx, TopologyDeviceInput{Name: "Switch", DeviceType: "unmanaged_switch", Category: "infrastructure", PortCount: 8})

	// Connect gw (lan2) <-> sw (port1).
	l1, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind: "node", SourceID: gw.ID, SourcePort: "lan2",
		TargetKind: "topology_device", TargetID: sw.ID, TargetPort: "port1",
		Medium: "wired", VLANIDs: []int{10}, ManualOverride: true,
	})
	if err != nil {
		t.Fatalf("CreateTopologyLink l1: %v", err)
	}

	// Connecting sw (port1) <-> gw (lan2) again (even reversed!) must merge into the SAME single connection.
	l1Merged, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind: "topology_device", SourceID: sw.ID, SourcePort: "port1",
		TargetKind: "node", TargetID: gw.ID, TargetPort: "lan2",
		Medium: "wired", VLANIDs: []int{20}, ManualOverride: true,
	})
	if err != nil {
		t.Fatalf("CreateTopologyLink same-port merge: %v", err)
	}
	if l1Merged.ID != l1.ID || len(l1Merged.VLANIDs) != 2 {
		t.Fatalf("expected same single link ID %s with merged VLANs [10,20], got ID=%s VLANs=%v", l1.ID, l1Merged.ID, l1Merged.VLANIDs)
	}

	// Attempting to connect a DIFFERENT device (ap) onto gw (lan2) must fail with PortConflictError.
	_, err = s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind: "node", SourceID: gw.ID, SourcePort: "lan2",
		TargetKind: "node", TargetID: ap.ID, TargetPort: "lan1",
		Medium: "wired", VLANIDs: []int{10}, ManualOverride: true,
	})
	var conflictErr *PortConflictError
	if !errors.As(err, &conflictErr) || len(conflictErr.Conflicts) != 1 {
		t.Fatalf("expected PortConflictError with 1 conflict, got %v", err)
	}

	// Retrying with ReplaceConflicting=true must disconnect gw<->sw and connect gw<->ap cleanly.
	l2, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind: "node", SourceID: gw.ID, SourcePort: "lan2",
		TargetKind: "node", TargetID: ap.ID, TargetPort: "lan1",
		Medium: "wired", VLANIDs: []int{10}, ManualOverride: true, ReplaceConflicting: true,
	})
	if err != nil {
		t.Fatalf("CreateTopologyLink with ReplaceConflicting: %v", err)
	}
	allLinks, _ := s.ListTopologyLinks(ctx)
	if len(allLinks) != 1 || allLinks[0].ID != l2.ID {
		t.Fatalf("expected only replacement link %s remaining, got %+v", l2.ID, allLinks)
	}

	// MoCA adapters can connect via coax cable to ONE OR MORE other MoCA adapters with multiple VLANs!
	moca1, _ := s.CreateTopologyDevice(ctx, TopologyDeviceInput{Name: "MoCA Main", DeviceType: "moca_adapter", Category: "infrastructure", PortCount: 1})
	moca2, _ := s.CreateTopologyDevice(ctx, TopologyDeviceInput{Name: "MoCA Office", DeviceType: "moca_adapter", Category: "infrastructure", PortCount: 1})
	moca3, _ := s.CreateTopologyDevice(ctx, TopologyDeviceInput{Name: "MoCA Basement", DeviceType: "moca_adapter", Category: "infrastructure", PortCount: 1})

	c1, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind: "topology_device", SourceID: moca1.ID, SourcePort: "coax",
		TargetKind: "topology_device", TargetID: moca2.ID, TargetPort: "coax",
		Medium: "moca", VLANIDs: []int{10, 20, 30}, ManualOverride: true,
	})
	if err != nil {
		t.Fatalf("CreateTopologyLink moca1->moca2: %v", err)
	}
	c2, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind: "topology_device", SourceID: moca1.ID, SourcePort: "coax",
		TargetKind: "topology_device", TargetID: moca3.ID, TargetPort: "coax",
		Medium: "moca", VLANIDs: []int{10, 20}, ManualOverride: true,
	})
	if err != nil {
		t.Fatalf("CreateTopologyLink moca1->moca3 (shared coax bus): %v", err)
	}
	if c1.ID == c2.ID {
		t.Fatalf("expected distinct MoCA coax links for moca2 and moca3")
	}
	// Re-connecting moca1 <-> moca2 on coax must deduplicate into c1 and merge VLANs.
	c1Updated, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind: "topology_device", SourceID: moca2.ID, SourcePort: "coax",
		TargetKind: "topology_device", TargetID: moca1.ID, TargetPort: "coax",
		Medium: "moca", VLANIDs: []int{40}, ManualOverride: true,
	})
	if err != nil || c1Updated.ID != c1.ID || len(c1Updated.VLANIDs) != 4 {
		t.Fatalf("expected merged MoCA coax link %s with 4 VLANs, got (%+v, %v)", c1.ID, c1Updated, err)
	}
}
