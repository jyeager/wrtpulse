package devices

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/oui"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestMergeSplitArchiveAndMultiCriteriaFilter(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	c, err := crypto.LoadOrCreateMasterKey(dir, "devices-test-key")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	s, err := store.Open(ctx, filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = s.Close() }()

	ouiDB, err := oui.Open(dir)
	if err != nil {
		t.Fatalf("oui.Open: %v", err)
	}
	svc := NewService(s, ouiDB, nil)

	now := time.Now().UTC()
	old40d := now.Add(-40 * 24 * time.Hour)
	old10d := now.Add(-10 * 24 * time.Hour)

	// Insert wired + wireless interfaces belonging to the same laptop.
	devWired, err := s.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:            "dc:a6:32:00:00:01",
		OUIVendor:      "Raspberry Pi Trading Ltd",
		Hostname:       "work-laptop",
		ConnectionType: "wired",
		VLANID:         10,
		VLANName:       "LAN",
		Online:         true,
		ObservedAt:     now.Add(-2 * time.Hour),
		Addresses:      []store.ObservedAddress{{IPAddress: "192.0.2.20", AddressMode: "dhcp_static", IsActive: true, LastSeenAt: now}},
	})
	if err != nil {
		t.Fatalf("upsert wired: %v", err)
	}
	devWiFi, err := s.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:            "dc:a6:32:00:00:02",
		OUIVendor:      "Raspberry Pi Trading Ltd",
		Hostname:       "work-laptop",
		ConnectionType: "wireless",
		VLANID:         10,
		VLANName:       "LAN",
		SSID:           "HomeNet",
		Band:           "5 GHz",
		SignalDBm:      -55,
		Online:         true,
		ObservedAt:     now,
		Addresses:      []store.ObservedAddress{{IPAddress: "192.0.2.21", AddressMode: "dhcp_dynamic", IsActive: true, LastSeenAt: now}},
	})
	if err != nil {
		t.Fatalf("upsert wifi: %v", err)
	}

	// Verify ListPendingMergeSuggestions does not deadlock on single-conn SQLite.
	if err := s.UpsertMergeSuggestion(ctx, devWired, devWiFi, "Matching hostname"); err != nil {
		t.Fatalf("UpsertMergeSuggestion: %v", err)
	}
	sugs, err := s.ListPendingMergeSuggestions(ctx)
	if err != nil || len(sugs) != 1 {
		t.Fatalf("ListPendingMergeSuggestions = (%d, %v), want 1", len(sugs), err)
	}

	// Merge them into one multi-MAC device.
	merged, err := s.MergeDevices(ctx, devWired, []string{devWiFi})
	if err != nil {
		t.Fatalf("MergeDevices: %v", err)
	}
	if len(merged.Interfaces) != 2 {
		t.Fatalf("merged interfaces = %d, want 2", len(merged.Interfaces))
	}

	// Multi-criteria filter: multi_mac + wireless + VLAN 10 + SSID HomeNet.
	found, _, err := s.ListDevices(ctx, store.DeviceFilter{
		MultiMACOnly:    true,
		ConnectionTypes: []string{"wireless"},
		VLANIDs:         []int{10},
		SSIDs:           []string{"HomeNet"},
	})
	if err != nil || len(found) != 1 || found[0].ID != merged.ID {
		t.Fatalf("ListDevices multi-criteria = (%d, %v), want 1 merged device", len(found), err)
	}

	// Split one interface back out.
	splitDev, err := s.SplitDeviceInterface(ctx, merged.ID, merged.Interfaces[1].ID)
	if err != nil {
		t.Fatalf("SplitDeviceInterface: %v", err)
	}
	if len(splitDev.Interfaces) != 1 {
		t.Fatalf("split device interfaces = %d, want 1", len(splitDev.Interfaces))
	}

	// Age-based archiving: 40d normal offline -> archived; 10d randomized offline -> archived (7d threshold).
	oldNormalID, _ := s.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:        "00:11:22:33:44:55",
		Hostname:   "old-printer",
		Online:     false,
		ObservedAt: old40d,
	})
	oldRandID, _ := s.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:             "da:11:22:33:44:55",
		IsRandomizedMAC: true,
		Hostname:        "guest-phone",
		Online:          false,
		ObservedAt:      old10d,
	})

	archivedN, err := s.ArchiveAgedDevices(ctx, now)
	if err != nil || archivedN != 2 {
		t.Fatalf("ArchiveAgedDevices = (%d, %v), want (2, nil)", archivedN, err)
	}

	// Archived devices hidden by default, counted in archivedTotal.
	activeList, archTotal, err := s.ListDevices(ctx, store.DeviceFilter{})
	if err != nil || archTotal != 2 {
		t.Fatalf("ListDevices default archivedTotal = (%d, %v), want 2", archTotal, err)
	}
	for _, d := range activeList {
		if d.ID == oldNormalID || d.ID == oldRandID {
			t.Errorf("archived device %s leaked into default list", d.ID)
		}
	}

	// Activity event auto-reactivates archived device to online.
	if err := svc.RecordActivity(ctx, ActivityEvent{
		MAC:        "00:11:22:33:44:55",
		IPAddress:  "192.0.2.99",
		EventType:  "dhcp_ack",
		ObservedAt: now,
	}); err != nil {
		t.Fatalf("RecordActivity: %v", err)
	}
	reactivated, err := s.GetDevice(ctx, oldNormalID)
	if err != nil || reactivated.Status != "online" || reactivated.ArchivedAt != nil {
		t.Fatalf("expected archived device to auto-reactivate to online, got %+v", reactivated)
	}
}

func TestComputeWANPathWithIntermediateAndMeshAlternate(t *testing.T) {
	env := store.EnvironmentSnapshot{
		Nodes: []store.Node{
			{ID: "node-gw", DisplayName: "Main Gateway", RoleOverride: "gateway"},
			{ID: "node-ap", DisplayName: "Upstairs AP", RoleOverride: "ap"},
		},
		TopologyDevices: []store.TopologyDevice{
			{ID: "td-moca", Name: "MoCA Adapter", DeviceType: "moca_adapter", Category: "infrastructure"},
		},
		TopologyLinks: []store.TopologyLink{
			{ID: "lnk-1", SourceKind: "node", SourceID: "node-ap", TargetKind: "topology_device", TargetID: "td-moca", Medium: "wired"},
			{ID: "lnk-2", SourceKind: "topology_device", SourceID: "td-moca", TargetKind: "node", TargetID: "node-gw", Medium: "moca"},
			{ID: "lnk-mesh", SourceKind: "node", SourceID: "node-ap", TargetKind: "node", TargetID: "node-gw", Medium: "wireless_mesh"},
		},
	}
	dev := store.Device{
		ID:          "dev-1",
		DisplayName: "Living Room Laptop",
		Interfaces: []store.DeviceInterface{
			{ID: "dif-1", MAC: "02:aa:bb:cc:dd:10", ConnectionType: "wireless", NodeID: "node-ap", SSID: "HomeNet", Band: "5 GHz", SignalDBm: -52},
		},
	}

	res := ComputeWANPathFromSnapshot(dev, env)
	if len(res.Paths) != 1 || !res.Paths[0].Complete {
		t.Fatalf("expected complete WAN path, got %+v", res)
	}
	p := res.Paths[0]
	// Primary wired/MoCA path: Device -> Upstairs AP -> MoCA Adapter -> Main Gateway -> WAN
	if len(p.Hops) != 5 {
		t.Fatalf("expected 5 hops (device + ap + moca + gw + wan), got %d: %+v", len(p.Hops), p.Hops)
	}
	if len(p.AlternateLinkIDs) != 1 || p.AlternateLinkIDs[0] != "lnk-mesh" {
		t.Errorf("expected alternate mesh link lnk-mesh, got %+v", p.AlternateLinkIDs)
	}
}

func TestL3ARPFallbackPreservesL2Attachment(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	c, err := crypto.LoadOrCreateMasterKey(dir, "devices-test-key")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	gw, err := st.CreateNode(ctx, store.NodeInput{DisplayName: "Gateway", Host: "192.0.2.1", Transport: store.TransportSSH, Username: "root"})
	if err != nil {
		t.Fatalf("CreateNode gw: %v", err)
	}
	ap, err := st.CreateNode(ctx, store.NodeInput{DisplayName: "Family AP", Host: "192.0.2.2", Transport: store.TransportSSH, Username: "root"})
	if err != nil {
		t.Fatalf("CreateNode ap: %v", err)
	}

	now := time.Now().UTC()
	// 1. Device initially observed via L2 bridge FDB on AP port lan2.
	devID, err := st.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:              "02:aa:bb:cc:dd:99",
		ConnectionType:   "wired",
		NodeID:           ap.ID,
		InterfaceName:    "lan2",
		AttachmentFromL3: false,
		VLANID:           38,
		Online:           true,
		ObservedAt:       now.Add(-5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("initial upsert: %v", err)
	}

	// 2. Later, device ages out of AP's FDB and only gateway's STALE ARP on br-lan.38 sees it.
	if _, err := st.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:              "02:aa:bb:cc:dd:99",
		ConnectionType:   "wired",
		NodeID:           gw.ID,
		InterfaceName:    "br-lan.38",
		AttachmentFromL3: true,
		VLANID:           38,
		Online:           false,
		ObservedAt:       now,
	}); err != nil {
		t.Fatalf("l3 fallback upsert: %v", err)
	}

	dev, err := st.GetDevice(ctx, devID)
	if err != nil {
		t.Fatalf("GetDevice: %v", err)
	}
	if len(dev.Interfaces) != 1 {
		t.Fatalf("expected 1 interface, got %d", len(dev.Interfaces))
	}
	if dev.Interfaces[0].NodeID != ap.ID || dev.Interfaces[0].InterfaceName != "lan2" {
		t.Fatalf("expected L2 attachment %s/lan2 preserved, got %s/%s", ap.ID, dev.Interfaces[0].NodeID, dev.Interfaces[0].InterfaceName)
	}
}
