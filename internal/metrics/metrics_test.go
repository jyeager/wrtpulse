package metrics

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/geoip"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestComputeSafeByteDelta(t *testing.T) {
	// Normal increment
	delta, bps := ComputeSafeByteDelta(1000, 2000, 10)
	if delta != 1000 || math.Abs(bps-800) > 0.01 {
		t.Fatalf("normal delta mismatch: delta=%d bps=%v", delta, bps)
	}

	// 32-bit unsigned counter wrap
	prev := uint64((1 << 32) - 500)
	cur := uint64(1500)
	delta, bps = ComputeSafeByteDelta(prev, cur, 10)
	if delta != 2000 || math.Abs(bps-1600) > 0.01 {
		t.Fatalf("32-bit wrap mismatch: delta=%d bps=%v", delta, bps)
	}

	// Router reboot / 64-bit counter reset (prev > 2^32, cur small)
	delta, bps = ComputeSafeByteDelta(10_000_000_000, 500, 30)
	if delta != 0 || bps != 0 {
		t.Fatalf("expected 0 on reboot reset, got delta=%d bps=%v", delta, bps)
	}

	// Spike guard (> 100 Gbps)
	delta, bps = ComputeSafeByteDelta(0, 50_000_000_000, 1)
	if delta != 0 || bps != 0 {
		t.Fatalf("expected spike guard to return 0, got delta=%d bps=%v", delta, bps)
	}
}

func TestIsPublicIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"192.168.1.10", false},
		{"10.0.0.1", false},
		{"172.16.5.4", false},
		{"127.0.0.1", false},
		{"169.254.1.1", false},
		{"100.64.12.34", false},
		{"224.0.0.251", false},
		{"fe80::1", false},
		{"fd12:3456:789a::1", false},
		{"198.51.100.44", true},
		{"203.0.113.10", true},
		{"2001:4860:4860::8888", true},
	}
	for _, tc := range cases {
		if got := IsPublicIP(tc.ip); got != tc.want {
			t.Errorf("IsPublicIP(%q) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestReconcileExternalFlowsLifecycle(t *testing.T) {
	state := make(map[string]*extConnEntry)
	devByIP := map[string]ExternalSourceDevice{
		"192.168.10.25": {DeviceID: "dev-1", DisplayName: "Test Laptop", IP: "192.168.10.25"},
	}
	geoLookup := func(ip string) geoip.GeoResult {
		return geoip.GeoResult{
			CountryCode: "US",
			CountryName: "United States",
			City:        "Ashburn",
			Lat:         39.0438,
			Lon:         -77.4874,
			HasCoords:   true,
			ASN:         64512,
			ASOrg:       "Example Net",
		}
	}
	ptrLookup := func(ip string) string { return "edge.example.net" }

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	fadeTTL := 120 * time.Second

	// 1. Active flow appears (with RFC 1918 local flow that must be ignored)
	flows := []collector.ConntrackFlow{
		{Protocol: "tcp", State: "ESTABLISHED", SrcIP: "192.168.10.25", DstIP: "198.51.100.44", DstPort: 443, TXBytes: 1000, RXBytes: 4000},
		{Protocol: "tcp", State: "ESTABLISHED", SrcIP: "192.168.10.25", DstIP: "192.168.10.1", DstPort: 22, TXBytes: 500, RXBytes: 500},
	}
	conns, activeN, fadingN := ReconcileExternalFlows(state, flows, devByIP, geoLookup, ptrLookup, t0, fadeTTL)
	if len(conns) != 1 || activeN != 1 || fadingN != 0 {
		t.Fatalf("step 1: expected 1 active, got len=%d active=%d fading=%d", len(conns), activeN, fadingN)
	}
	if conns[0].State != "active" || conns[0].RemoteIP != "198.51.100.44" || len(conns[0].SourceDevices) != 1 || conns[0].SourceDevices[0].DeviceID != "dev-1" {
		t.Fatalf("step 1: unexpected conn: %+v", conns[0])
	}

	// 2. Flow disappears -> transitions to fading (gray decay)
	t1 := t0.Add(30 * time.Second)
	conns, activeN, fadingN = ReconcileExternalFlows(state, nil, devByIP, geoLookup, ptrLookup, t1, fadeTTL)
	if len(conns) != 1 || activeN != 0 || fadingN != 1 {
		t.Fatalf("step 2: expected 1 fading, got len=%d active=%d fading=%d", len(conns), activeN, fadingN)
	}
	if conns[0].State != "fading" || conns[0].FadingSince == nil {
		t.Fatalf("step 2: expected fading state, got %+v", conns[0])
	}

	// 3. Halfway through fade TTL (60s after t1) -> fade_progress ~ 0.5
	t2 := t1.Add(60 * time.Second)
	conns, activeN, fadingN = ReconcileExternalFlows(state, nil, devByIP, geoLookup, ptrLookup, t2, fadeTTL)
	if len(conns) != 1 || fadingN != 1 || math.Abs(conns[0].FadeProgress-0.5) > 0.02 || conns[0].ClosedAgoSec != 60 {
		t.Fatalf("step 3: expected fade_progress=0.5 closed=60s, got %+v", conns[0])
	}

	// 4. Past fade TTL -> expired and pruned
	t3 := t1.Add(125 * time.Second)
	conns, activeN, fadingN = ReconcileExternalFlows(state, nil, devByIP, geoLookup, ptrLookup, t3, fadeTTL)
	if len(conns) != 0 || activeN != 0 || fadingN != 0 {
		t.Fatalf("step 4: expected expired connection pruned, got len=%d", len(conns))
	}
}

func TestTieredMetricsRollupAndPruning(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "metrics_test.db")
	c, err := crypto.NewFromKey(make([]byte, 32))
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	st, err := store.Open(ctx, dbPath, c)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Date(2026, 6, 15, 12, 10, 0, 0, time.UTC)

	// Insert two raw health points in the same 5m bucket and one expired raw point (>24h old).
	recent1 := now.Add(-10 * time.Minute)
	recent2 := recent1.Add(30 * time.Second)
	expiredRaw := now.Add(-26 * time.Hour)

	for _, pt := range []store.NodeHealthPoint{
		{NodeID: "node-1", Tier: "raw", BucketTS: recent1, Load1m: 0.4, CPUPct: 20, MemUsedBytes: 100, MemTotalBytes: 400, UptimeSec: 1000, TempC: 45, ClientsWiFi: 4, ClientsWired: 2},
		{NodeID: "node-1", Tier: "raw", BucketTS: recent2, Load1m: 0.6, CPUPct: 40, MemUsedBytes: 200, MemTotalBytes: 400, UptimeSec: 1030, TempC: 50, ClientsWiFi: 6, ClientsWired: 2},
		{NodeID: "node-1", Tier: "raw", BucketTS: expiredRaw, Load1m: 0.1, CPUPct: 5, MemUsedBytes: 50, MemTotalBytes: 400, UptimeSec: 100, TempC: 40},
	} {
		if err := st.InsertNodeHealth(ctx, pt); err != nil {
			t.Fatalf("insert node health: %v", err)
		}
	}

	// Insert WAN latency raw points + expired 1h point (>30d old).
	if err := st.InsertWANLatency(ctx, store.WANLatencyPoint{
		Target: "1.1.1.1", Label: "Cloudflare", Tier: "raw", BucketTS: recent1,
		RTTAvgMS: 12, RTTMinMS: 10, RTTMaxMS: 15, JitterMS: 1.5, PacketLossPct: 0, Samples: 3,
	}); err != nil {
		t.Fatalf("insert wan latency: %v", err)
	}
	if err := st.InsertWANLatency(ctx, store.WANLatencyPoint{
		Target: "1.1.1.1", Label: "Cloudflare", Tier: "1h", BucketTS: now.Add(-35 * 24 * time.Hour),
		RTTAvgMS: 11, RTTMinMS: 9, RTTMaxMS: 14, JitterMS: 1, PacketLossPct: 0, Samples: 3,
	}); err != nil {
		t.Fatalf("insert expired 1h wan latency: %v", err)
	}

	if err := st.CompactAndPruneMetrics(ctx, now); err != nil {
		t.Fatalf("CompactAndPruneMetrics: %v", err)
	}

	// Raw expired point should be pruned, leaving only the 2 recent raw points.
	rawHealth, err := st.QueryNodeHealth(ctx, "node-1", "raw", now.Add(-48*time.Hour))
	if err != nil {
		t.Fatalf("query raw health: %v", err)
	}
	if len(rawHealth) != 2 {
		t.Fatalf("expected 2 remaining raw health points after pruning, got %d", len(rawHealth))
	}

	// 5m rollup should contain 1 averaged bucket (CPU avg = 30, max temp = 50).
	m5Health, err := st.QueryNodeHealth(ctx, "node-1", "5m", now.Add(-2*time.Hour))
	if err != nil {
		t.Fatalf("query 5m health: %v", err)
	}
	if len(m5Health) != 1 || math.Abs(m5Health[0].CPUPct-30) > 0.01 || math.Abs(m5Health[0].TempC-50) > 0.01 {
		t.Fatalf("unexpected 5m rollup: %+v", m5Health)
	}

	// 1h rollup should also be populated from 5m, and the 35-day-old 1h WAN latency row should be pruned.
	h1Lat, err := st.QueryWANLatency(ctx, "1h", now.Add(-40*24*time.Hour))
	if err != nil {
		t.Fatalf("query 1h wan latency: %v", err)
	}
	if len(h1Lat) != 1 || h1Lat[0].BucketTS.Before(now.Add(-24*time.Hour)) {
		t.Fatalf("expected only 1 fresh 1h latency bucket after pruning 35d row, got %+v", h1Lat)
	}
}
