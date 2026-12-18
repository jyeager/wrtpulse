package wifi

import (
	"strings"
	"testing"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestParseIWSurveyAndInfo(t *testing.T) {
	rawSurvey := `Survey data from phy0-ap0
	frequency:			2412 MHz [in use]
	noise:				-92 dBm
	channel active time:		10000 ms
	channel busy time:		3500 ms
	channel receive time:		2100 ms
	channel transmit time:		900 ms
Survey data from phy0-ap0
	frequency:			2437 MHz
	noise:				-95 dBm
`
	s := collector.ParseIWSurveyDump("phy0-ap0", rawSurvey)
	if !s.InUse || s.FrequencyMHz != 2412 || s.NoiseDBm != -92 || s.ActiveTimeMS != 10000 || s.BusyTimeMS != 3500 {
		t.Fatalf("unexpected survey sample: %+v", s)
	}

	rawInfo := `Interface phy1-ap0
	ifindex 12
	type AP
	channel 36 (5180 MHz), width: 80 MHz, center1: 5210 MHz
	txpower 20.00 dBm
`
	info := collector.ParseIWDevInfo("phy1-ap0", rawInfo)
	if info.Channel != "36" || info.ChannelWidth != "80 MHz" || info.TXPowerDBm != 20 {
		t.Fatalf("unexpected iw info: %+v", info)
	}
}

func TestAnalyzeWiFiHealthRecommendations(t *testing.T) {
	radios := []RadioHealthSummary{
		{NodeID: "n1", NodeName: "GatewayAP", RadioName: "radio0", Band: "2.4 GHz", Channel: "6", ChannelWidth: "40 MHz", TXPowerDBm: 20, NoiseDBm: -90, BusyPct: 52, HasTelemetry: true},
		{NodeID: "n1", NodeName: "GatewayAP", RadioName: "radio1", Band: "5 GHz", Channel: "36", ChannelWidth: "80 MHz", TXPowerDBm: 20, NoiseDBm: -95, BusyPct: 14, HasTelemetry: true},
		{NodeID: "n2", NodeName: "FamilyAP", RadioName: "radio0", Band: "2.4 GHz", Channel: "6", ChannelWidth: "20 MHz", TXPowerDBm: 13, NoiseDBm: -93, BusyPct: 18, HasTelemetry: true},
		{NodeID: "n2", NodeName: "FamilyAP", RadioName: "radio1", Band: "5 GHz", Channel: "44", ChannelWidth: "80 MHz", TXPowerDBm: 20, NoiseDBm: -96, BusyPct: 10, HasTelemetry: true},
	}
	vifs := []store.WirelessVIF{
		{NodeID: "n1", RadioName: "radio1", Mode: "ap", SSID: "HomeNet", Encryption: "sae-mixed", Roaming80211r: true, MobilityDomain: "aaaa", FTPSKGenerateLocal: false},
		{NodeID: "n2", RadioName: "radio1", Mode: "ap", SSID: "HomeNet", Encryption: "sae-mixed", Roaming80211r: true, MobilityDomain: "bbbb", FTPSKGenerateLocal: false},
		{NodeID: "n1", RadioName: "radio0", Mode: "ap", SSID: "HomeIoT", Encryption: "psk2", Roaming80211r: false},
		{NodeID: "n2", RadioName: "radio0", Mode: "ap", SSID: "HomeIoT", Encryption: "psk2", Roaming80211r: false},
	}
	nodeNames := map[string]string{"n1": "GatewayAP", "n2": "FamilyAP"}

	recs := AnalyzeWiFiHealth(radios, vifs, nodeNames, nil)

	hasTitle := func(substr string) bool {
		for _, r := range recs {
			if strings.Contains(r.Title, substr) {
				return true
			}
		}
		return false
	}

	if !hasTitle("2.4 GHz Channel Plan") {
		t.Errorf("expected 2.4 GHz Channel Plan recommendation, got %+v", recs)
	}
	if !hasTitle("5 GHz Channel Plan") {
		t.Errorf("expected 5 GHz Channel Plan recommendation, got %+v", recs)
	}
	if !hasTitle("40 MHz width on 2.4 GHz") {
		t.Errorf("expected 40 MHz 2.4 GHz width warning, got %+v", recs)
	}
	if !hasTitle("2.4 GHz TX power (20 dBm) is too close to 5 GHz") {
		t.Errorf("expected 2.4/5 GHz TX power balance recommendation, got %+v", recs)
	}
	if !hasTitle("Mismatched 802.11r mobility_domain") {
		t.Errorf("expected mismatched mobility_domain critical recommendation, got %+v", recs)
	}
	if !hasTitle("Enable ft_psk_generate_local") {
		t.Errorf("expected ft_psk_generate_local warning, got %+v", recs)
	}
	if !hasTitle("802.11r disabled (recommended for IoT compatibility)") {
		t.Errorf("expected IoT 802.11r guidance, got %+v", recs)
	}

	// Same-mesh peers sharing a channel must NOT be flagged as co-channel overlap.
	meshRadios := []RadioHealthSummary{
		{NodeID: "m1", NodeName: "IOTCore", RadioName: "radio1", Band: "5 GHz", Channel: "149", ChannelWidth: "80 MHz", TXPowerDBm: 20, IsMesh: true, MeshID: "IOTMesh"},
		{NodeID: "m2", NodeName: "IOTKitchen", RadioName: "radio1", Band: "5 GHz", Channel: "149", ChannelWidth: "80 MHz", TXPowerDBm: 20, IsMesh: true, MeshID: "IOTMesh"},
	}
	meshRecs := AnalyzeWiFiHealth(meshRadios, nil, nil, nil)
	for _, r := range meshRecs {
		if strings.Contains(r.Title, "overlap") {
			t.Errorf("mesh peers on same channel should not trigger overlap warning, got: %+v", r)
		}
	}

	// Tri-band 5 GHz Low-only radio (ch 36-64) must NEVER be recommended ch 149.
	freqOut := `  5.180 GHz (Channel 36)
  5.200 GHz (Channel 40)
  5.260 GHz (Channel 52)
  5.745 GHz (Channel 149) (disabled)
`
	sup := collector.ParseIWInfoFreqList(freqOut)
	if len(sup) != 3 || sup[0] != 36 || sup[2] != 52 {
		t.Fatalf("unexpected ParseIWInfoFreqList: %+v", sup)
	}
	ch, free := pickBest5Channel(map[string]bool{"36-48 (UNII-1)": true}, nil, sup, "36-48 (UNII-1)")
	if ch != 52 || !free {
		t.Fatalf("expected channel 52 (free=true) for 5GHz-Low radio, got %d (free=%v)", ch, free)
	}

	// 4 APs balanced across 2.4 GHz channels 1, 6, 6, 11 must NOT trigger a ping-pong overlap warning.
	balanced24 := []RadioHealthSummary{
		{NodeID: "a1", NodeName: "AP1", RadioName: "radio0", Band: "2.4 GHz", Channel: "1", ChannelWidth: "20 MHz"},
		{NodeID: "a2", NodeName: "AP2", RadioName: "radio0", Band: "2.4 GHz", Channel: "6", ChannelWidth: "20 MHz"},
		{NodeID: "a3", NodeName: "AP3", RadioName: "radio0", Band: "2.4 GHz", Channel: "6", ChannelWidth: "20 MHz"},
		{NodeID: "a4", NodeName: "AP4", RadioName: "radio0", Band: "2.4 GHz", Channel: "11", ChannelWidth: "20 MHz"},
	}
	balRecs := AnalyzeWiFiHealth(balanced24, nil, nil, nil)
	for _, r := range balRecs {
		if strings.Contains(r.Title, "co-channel overlap") {
			t.Errorf("balanced 4-AP 2.4 GHz plan (1/6/6/11) should not trigger ping-pong overlap warning, got: %+v", r)
		}
	}
}

func TestNeighborDrivenRecommendations(t *testing.T) {
	radios := []RadioHealthSummary{
		{NodeID: "n1", NodeName: "LivingRoom", RadioName: "radio0", Band: "2.4 GHz", Channel: "6", ChannelWidth: "20 MHz", BusyPct: 52, NoiseDBm: -92, HasTelemetry: true},
		{NodeID: "n2", NodeName: "Office", RadioName: "radio0", Band: "2.4 GHz", Channel: "1", ChannelWidth: "20 MHz", BusyPct: 12, NoiseDBm: -94, HasTelemetry: true},
	}

	// Without neighbor scan: busy radio recommends scanning neighbors with Action="scan_neighbors".
	recsNoScan := AnalyzeWiFiHealth(radios, nil, nil, nil)
	foundAction := false
	for _, r := range recsNoScan {
		if r.Action == "scan_neighbors" && r.NodeName == "LivingRoom" {
			foundAction = true
		}
	}
	if !foundAction {
		t.Fatalf("expected scan_neighbors action on busy radio before scan, got %+v", recsNoScan)
	}

	// With neighbor scan showing heavy crowding on Ch 6 and Ch 1, while Ch 11 is empty:
	neighbors := []collector.WiFiNeighborAP{
		{NodeID: "n1", NodeName: "LivingRoom", SSID: "NeighborA", BSSID: "00:11:22:33:44:01", Band: "2.4 GHz", Channel: 6, SignalDBm: -58},
		{NodeID: "n1", NodeName: "LivingRoom", SSID: "NeighborB", BSSID: "00:11:22:33:44:02", Band: "2.4 GHz", Channel: 6, SignalDBm: -64},
		{NodeID: "n2", NodeName: "Office", SSID: "NeighborC", BSSID: "00:11:22:33:44:03", Band: "2.4 GHz", Channel: 1, SignalDBm: -56},
	}
	recsWithScan := AnalyzeWiFiHealth(radios, nil, nil, neighbors)
	foundPlan24 := false
	for _, r := range recsWithScan {
		if r.ID == "ch-plan-24" && strings.Contains(r.Summary, "0 overlapping external neighbors") && len(r.UCISnippet) > 0 && r.Action == "" {
			foundPlan24 = true
		}
	}
	if !foundPlan24 {
		t.Errorf("expected unified 2.4 GHz channel plan eliminating external neighbor crowding after scan, got %+v", recsWithScan)
	}
}

func TestJointCoordinatedSwapAndMesh5GHz(t *testing.T) {
	// Coordinated 2.4 GHz swap: FamilyRoom on Ch 1 hears loud neighbors on Ch 1 (clean on 11),
	// Router on Ch 11 hears loud neighbors on Ch 11 (clean on 1).
	// Optimizer should emit ONE unified coordinated plan swapping 1 <-> 11 with zero conflicts.
	radios24 := []RadioHealthSummary{
		{NodeID: "fam", NodeName: "FamilyRoom", RadioName: "radio1", Band: "2.4 GHz", Channel: "1", ChannelWidth: "20 MHz", HasTelemetry: true},
		{NodeID: "rtr", NodeName: "Router", RadioName: "radio1", Band: "2.4 GHz", Channel: "11", ChannelWidth: "20 MHz", HasTelemetry: true},
		{NodeID: "iot1", NodeName: "IOTCore", RadioName: "radio0", Band: "2.4 GHz", Channel: "6", ChannelWidth: "20 MHz", HasTelemetry: true},
	}
	nbs := []collector.WiFiNeighborAP{
		{NodeID: "fam", NodeName: "FamilyRoom", SSID: "Ext1", BSSID: "00:11:22:33:55:01", Band: "2.4 GHz", Channel: 1, SignalDBm: -55},
		{NodeID: "fam", NodeName: "FamilyRoom", SSID: "Ext2", BSSID: "00:11:22:33:55:02", Band: "2.4 GHz", Channel: 1, SignalDBm: -59},
		{NodeID: "rtr", NodeName: "Router", SSID: "Ext3", BSSID: "00:11:22:33:55:03", Band: "2.4 GHz", Channel: 11, SignalDBm: -55},
		{NodeID: "rtr", NodeName: "Router", SSID: "Ext4", BSSID: "00:11:22:33:55:04", Band: "2.4 GHz", Channel: 11, SignalDBm: -59},
	}
	recs := AnalyzeWiFiHealth(radios24, nil, nil, nbs)
	planCount := 0
	var planRec Recommendation
	for _, r := range recs {
		if r.Category == "channel" && r.Band == "2.4 GHz" {
			planCount++
			planRec = r
		}
	}
	if planCount != 1 || planRec.ID != "ch-plan-24" {
		t.Fatalf("expected exactly 1 unified 2.4 GHz channel plan recommendation, got %d (%+v)", planCount, recs)
	}
	if !strings.Contains(planRec.Title, "FamilyRoom (radio1) → Ch 11") || !strings.Contains(planRec.Title, "Router (radio1) → Ch 1") {
		t.Errorf("expected coordinated swap FamilyRoom -> 11 and Router -> 1, got title: %s", planRec.Title)
	}

	// 5 GHz joint plan: Low-only radios (36..64) occupy 36 and 52, while 2 mesh peers (full 5 GHz)
	// overlap on Ch 36 -> optimizer moves mesh peers together to Ch 149 (non-DFS free block).
	radios5 := []RadioHealthSummary{
		{NodeID: "rtr", NodeName: "Router", RadioName: "radio0", Band: "5 GHz", Channel: "36", ChannelWidth: "80 MHz", SupportedChannels: []int{36, 40, 44, 48, 52, 56, 60, 64}},
		{NodeID: "fam", NodeName: "FamilyRoom", RadioName: "radio0", Band: "5 GHz", Channel: "52", ChannelWidth: "80 MHz", SupportedChannels: []int{36, 40, 44, 48, 52, 56, 60, 64}},
		{NodeID: "iot1", NodeName: "IOTCore", RadioName: "radio1", Band: "5 GHz", Channel: "36", ChannelWidth: "80 MHz", IsMesh: true, MeshID: "IOTMesh", SupportedChannels: []int{36, 52, 100, 149}},
		{NodeID: "iot2", NodeName: "IOTKitchen", RadioName: "radio1", Band: "5 GHz", Channel: "36", ChannelWidth: "80 MHz", IsMesh: true, MeshID: "IOTMesh", SupportedChannels: []int{36, 52, 100, 149}},
	}
	recs5 := AnalyzeWiFiHealth(radios5, nil, nil, nil)
	foundMesh149 := false
	for _, r := range recs5 {
		if r.ID == "ch-plan-5" && strings.Contains(r.Title, "Mesh IOTMesh") && strings.Contains(r.Title, "Ch 149") {
			foundMesh149 = true
		}
	}
	if !foundMesh149 {
		t.Errorf("expected 5 GHz joint plan to move Mesh IOTMesh peers together to Ch 149, got %+v", recs5)
	}
}
