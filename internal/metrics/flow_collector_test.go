package metrics

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestParseAggregatedGatewayFlowsAndClassify(t *testing.T) {
	raw := `
TCP 192.168.10.25 198.51.100.10 443 524288 65536
UDP 192.168.10.25 203.0.113.53 53 2048 1024
UDP 192.168.20.14 198.51.100.44 443 1048576 32768
`
	flows := ParseAggregatedGatewayFlows(raw)
	if len(flows) != 3 {
		t.Fatalf("expected 3 flows, got %d", len(flows))
	}
	if got := ClassifyAppLabel(flows[0].Proto, flows[0].DstPort); got != "HTTPS (443)" {
		t.Fatalf("ClassifyAppLabel(TCP, 443) = %q", got)
	}
	if got := ClassifyAppLabel(flows[1].Proto, flows[1].DstPort); got != "DNS (53)" {
		t.Fatalf("ClassifyAppLabel(UDP, 53) = %q", got)
	}
	if got := ClassifyAppLabel(flows[2].Proto, flows[2].DstPort); got != "QUIC / HTTP3 (UDP/443)" {
		t.Fatalf("ClassifyAppLabel(UDP, 443) = %q", got)
	}
}

func TestTrafficAnalysisCrossFilteringAndCompaction(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	c, err := crypto.LoadMasterKey(dir, "traffic-analysis-test-key", "")
	if err != nil {
		t.Fatalf("LoadMasterKey: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC().Truncate(5 * time.Minute)
	devA, _ := st.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:            "aa:bb:cc:00:00:01",
		Hostname:       "laptop-alpha",
		ConnectionType: "wireless",
		VLANID:         10,
		SSID:           "HomeWiFi",
		ObservedAt:     now,
	})
	devB, _ := st.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:            "aa:bb:cc:00:00:02",
		Hostname:       "nas-beta",
		ConnectionType: "wired",
		VLANID:         20,
		ObservedAt:     now,
	})

	batch := []store.TrafficFlowBucket{
		{
			Tier: "5m", BucketTS: now.Add(-10 * time.Minute),
			DeviceID: devA, VLANID: 10, SSID: "HomeWiFi", ConnectionType: "wireless",
			DstIP: "198.51.100.10", DstHost: "cdn.example.net", ASNOrg: "Cloudflare, Inc.",
			CountryCode: "US", CountryName: "United States", Proto: "TCP", DstPort: 443, AppLabel: "HTTPS (443)",
			RXBytes: 1_000_000, TXBytes: 100_000,
		},
		{
			Tier: "5m", BucketTS: now.Add(-5 * time.Minute),
			DeviceID: devB, VLANID: 20, ConnectionType: "wired",
			DstIP: "203.0.113.88", ASNOrg: "Backblaze, Inc.",
			CountryCode: "US", CountryName: "United States", Proto: "TCP", DstPort: 443, AppLabel: "HTTPS (443)",
			RXBytes: 200_000, TXBytes: 5_000_000,
		},
	}
	if err := st.UpsertTrafficFlowBatch(ctx, batch); err != nil {
		t.Fatalf("UpsertTrafficFlowBatch: %v", err)
	}

	// Outbound top device should be devB (nas-beta with 5MB TX).
	resOut, err := st.QueryTrafficAnalysis(ctx, store.TrafficAnalysisQuery{
		Tier: "5m", Start: now.Add(-1 * time.Hour), End: now,
		GroupBy: "device", Direction: "outbound",
	})
	if err != nil {
		t.Fatalf("QueryTrafficAnalysis(outbound): %v", err)
	}
	if len(resOut.Breakdown) != 2 || resOut.Breakdown[0].DeviceID != devB {
		t.Fatalf("expected devB first in outbound breakdown, got %+v", resOut.Breakdown)
	}

	// Cross-filter by VLAN 10 -> group by ASN should return only Cloudflare.
	resVlan, err := st.QueryTrafficAnalysis(ctx, store.TrafficAnalysisQuery{
		Tier: "5m", Start: now.Add(-1 * time.Hour), End: now,
		GroupBy: "asn", VLANID: 10,
	})
	if err != nil {
		t.Fatalf("QueryTrafficAnalysis(vlan=10, asn): %v", err)
	}
	if len(resVlan.Breakdown) != 1 || resVlan.Breakdown[0].Key != "Cloudflare, Inc." {
		t.Fatalf("expected only Cloudflare in VLAN 10 ASN breakdown, got %+v", resVlan.Breakdown)
	}

	// Verify 5m -> 1h compaction.
	if err := st.CompactAndPruneTrafficFlows(ctx, now); err != nil {
		t.Fatalf("CompactAndPruneTrafficFlows: %v", err)
	}
	res1h, err := st.QueryTrafficAnalysis(ctx, store.TrafficAnalysisQuery{
		Tier: "1h", Start: now.Add(-2 * time.Hour), End: now.Add(time.Hour),
		GroupBy: "app",
	})
	if err != nil {
		t.Fatalf("QueryTrafficAnalysis(1h): %v", err)
	}
	if len(res1h.Breakdown) != 1 || res1h.TotalBytes != 6_300_000 {
		t.Fatalf("expected compacted 1h total 6300000, got %+v", res1h)
	}
}
