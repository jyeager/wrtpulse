package devices

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestParseNLBWJSON(t *testing.T) {
	// Anonymized fixture using RFC 5737 documentation IPs and synthetic MACs.
	sample := `{
		"columns": ["family", "proto", "port", "mac", "ip", "conns", "rx_bytes", "rx_pkts", "tx_bytes", "tx_pkts", "layer7"],
		"data": [
			[4, "TCP", 443, "AA:BB:CC:11:22:33", "192.0.2.42", 12, 1048576, 800, 262144, 410, "HTTPS"],
			[4, "UDP", 53, "00:00:00:00:00:00", "192.0.2.55", 3, 2048, 10, 1024, 10, "DNS"],
			[4, "TCP", 80, "aa:bb:cc:11:22:33", "192.0.2.42", 2, 4096, 8, 512, 4, "HTTP"]
		]
	}`

	entries, err := ParseNLBWJSON(sample)
	if err != nil {
		t.Fatalf("ParseNLBWJSON: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	if entries[0].MAC != "aa:bb:cc:11:22:33" || entries[0].IP != "192.0.2.42" {
		t.Fatalf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[0].RXBytes != 1048576 || entries[0].TXBytes != 262144 || entries[0].RXPkts != 800 || entries[0].TXPkts != 410 {
		t.Fatalf("unexpected counters in entry[0]: %+v", entries[0])
	}
	if entries[1].MAC != "" || entries[1].IP != "192.0.2.55" {
		t.Fatalf("expected zero MAC to be cleared while keeping IP, got %+v", entries[1])
	}
}

func TestDeviceTrafficHistoryAndCompaction(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	c, err := crypto.LoadMasterKey(dir, "test-usage-key", "")
	if err != nil {
		t.Fatalf("LoadMasterKey: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Create a synthetic device via UpsertObservedInterface.
	now := time.Now().UTC().Truncate(time.Second)
	devID, err := st.UpsertObservedInterface(ctx, store.ObservedInterface{
		MAC:            "aa:bb:cc:dd:ee:01",
		Hostname:       "workstation-test",
		ConnectionType: "wired",
		ObservedAt:     now,
	})
	if err != nil {
		t.Fatalf("UpsertObservedInterface: %v", err)
	}

	// Insert two raw usage points and compact raw -> 5m -> 1h.
	pts := []store.DeviceTrafficPoint{
		{
			DeviceID: devID,
			Tier:     "raw",
			BucketTS: now.Add(-60 * time.Second),
			RXBytes:  150_000,
			TXBytes:  50_000,
			RXBps:    40_000,
			TXBps:    13_333,
			Source:   "nlbwmon",
		},
		{
			DeviceID: devID,
			Tier:     "raw",
			BucketTS: now.Add(-30 * time.Second),
			RXBytes:  300_000,
			TXBytes:  100_000,
			RXBps:    80_000,
			TXBps:    26_666,
			Source:   "nlbwmon",
		},
	}
	if err := st.InsertDeviceTrafficBatch(ctx, pts); err != nil {
		t.Fatalf("InsertDeviceTrafficBatch: %v", err)
	}
	if err := st.CompactAndPruneDeviceTraffic(ctx, now); err != nil {
		t.Fatalf("CompactAndPruneDeviceTraffic: %v", err)
	}

	svc := NewService(st, nil, nil)
	hist, err := svc.GetDeviceTrafficHistory(ctx, devID, "12h")
	if err != nil {
		t.Fatalf("GetDeviceTrafficHistory(12h): %v", err)
	}
	if len(hist.Series) != 2 || hist.TotalRXBytes != 450_000 || hist.TotalTXBytes != 150_000 {
		t.Fatalf("unexpected 12h history: %+v", hist)
	}

	hist7d, err := svc.GetDeviceTrafficHistory(ctx, devID, "7d")
	if err != nil {
		t.Fatalf("GetDeviceTrafficHistory(7d): %v", err)
	}
	if hist7d.Tier != "5m" || len(hist7d.Series) == 0 || hist7d.TotalRXBytes != 450_000 {
		t.Fatalf("unexpected 7d compacted history: %+v", hist7d)
	}
}
