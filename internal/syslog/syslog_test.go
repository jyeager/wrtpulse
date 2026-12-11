package syslog

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestParseLineRFC3164RFC5424AndExtractors(t *testing.T) {
	ref := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)

	// RFC 3164 dnsmasq-dhcp DHCPACK (anonymized RFC 5737 TEST-NET-1 IP + test MAC)
	l1 := ParseLine(`<30>Jun 15 13:55:10 gw-test dnsmasq-dhcp[1234]: DHCPACK(br-lan) 192.0.2.50 02:11:22:33:44:55 test-laptop`, "192.0.2.1", ref)
	if l1.Facility != 3 || l1.Severity != 6 || l1.SourceHost != "gw-test" || l1.AppName != "dnsmasq-dhcp" || l1.PID != "1234" {
		t.Fatalf("unexpected RFC 3164 parse: %+v", l1)
	}
	if l1.Event.EventType != "dhcp_ack" || l1.Event.IP != "192.0.2.50" || l1.Event.MAC != "02:11:22:33:44:55" || l1.Event.Hostname != "test-laptop" || l1.Event.Interface != "br-lan" {
		t.Fatalf("unexpected dhcp_ack extraction: %+v", l1.Event)
	}

	// RFC 3164 hostapd AP-STA-CONNECTED
	l2 := ParseLine(`<29>Jun 15 13:56:00 ap-test hostapd: phy0-ap0: AP-STA-CONNECTED 02:aa:bb:cc:dd:ee`, "192.0.2.2", ref)
	if l2.Event.EventType != "wifi_connect" || l2.Event.MAC != "02:aa:bb:cc:dd:ee" || l2.Event.Interface != "phy0-ap0" {
		t.Fatalf("unexpected hostapd extraction: %+v", l2.Event)
	}

	// RFC 5424 dropbear auth failure
	l3 := ParseLine(`<35>1 2026-06-15T13:57:00Z gw-test dropbear 567 - [meta sequenceId="1"] Bad password attempt for 'root' from 198.51.100.77:54321`, "192.0.2.1", ref)
	if l3.Facility != 4 || l3.Severity != 3 || l3.AppName != "dropbear" || l3.Event.EventType != "ssh_auth_fail" {
		t.Fatalf("unexpected RFC 5424 parse: %+v", l3)
	}

	// ISO rsyslog file line without <PRI>
	l4 := ParseLine(`2026-06-15T13:58:00Z ap-test kernel: Out of memory: Killed process 999`, "198.51.100.2", ref)
	if l4.Severity != 2 || l4.Event.EventType != "kernel_oom" {
		t.Fatalf("expected critical kernel_oom severity=2, got sev=%d ev=%+v", l4.Severity, l4.Event)
	}
}

func TestComputeRotationReadRange(t *testing.T) {
	// First attach to large file -> caps at initial tail window
	off, rot := ComputeRotationReadRange(0, 0, false, 1001, 200000, 65536)
	if off != 200000-65536 || rot {
		t.Fatalf("initial tail mismatch: off=%d rot=%v", off, rot)
	}

	// Normal append (same inode, larger size)
	off, rot = ComputeRotationReadRange(1001, 5000, true, 1001, 7500, 65536)
	if off != 5000 || rot {
		t.Fatalf("normal append mismatch: off=%d rot=%v", off, rot)
	}

	// Logrotate rename (inode changed) -> reset to 0
	off, rot = ComputeRotationReadRange(1001, 5000, true, 1002, 1200, 65536)
	if off != 0 || !rot {
		t.Fatalf("inode rotation mismatch: off=%d rot=%v", off, rot)
	}

	// Copytruncate (same inode, smaller size) -> reset to 0
	off, rot = ComputeRotationReadRange(1001, 5000, true, 1001, 400, 65536)
	if off != 0 || !rot {
		t.Fatalf("truncate rotation mismatch: off=%d rot=%v", off, rot)
	}
}

func TestSyslogFTS5SearchAndRetentionPruning(t *testing.T) {
	ctx := context.Background()
	c, err := crypto.NewFromKey(make([]byte, 32))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "syslog_test.db"), c)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)
	old := now.Add(-20 * 24 * time.Hour)

	_, err = st.InsertSyslogEntries(ctx, []store.SyslogEntry{
		{ReceivedAt: old, EventTS: old, SourceHost: "gw-test", Severity: 6, AppName: "dnsmasq-dhcp", Message: "old expired lease"},
		{ReceivedAt: now.Add(-2 * time.Minute), EventTS: now.Add(-2 * time.Minute), SourceHost: "gw-test", Severity: 3, AppName: "dropbear", Message: "Bad password attempt for root"},
		{ReceivedAt: now.Add(-1 * time.Minute), EventTS: now.Add(-1 * time.Minute), SourceHost: "ap-test", Severity: 4, AppName: "hostapd", Message: "WPA handshake timeout"},
	})
	if err != nil {
		t.Fatalf("insert syslog entries: %v", err)
	}

	// FTS5 full-text search
	res, err := st.QuerySyslogEntries(ctx, store.SyslogQuery{Q: "password"})
	if err != nil || len(res) != 1 || res[0].AppName != "dropbear" {
		t.Fatalf("FTS5 search mismatch: err=%v res=%+v", err, res)
	}

	// Prune entries older than 14 days (should delete the 20d-old row and keep 2 rows)
	deleted, err := st.PruneSyslogEntries(ctx, now, 14, 500000)
	if err != nil || deleted != 1 {
		t.Fatalf("expected 1 pruned row, got deleted=%d err=%v", deleted, err)
	}

	// Verify FTS5 index stayed synchronized after delete
	oldRes, err := st.QuerySyslogEntries(ctx, store.SyslogQuery{Q: "expired"})
	if err != nil || len(oldRes) != 0 {
		t.Fatalf("expected expired row absent from FTS5, got %+v", oldRes)
	}
}
