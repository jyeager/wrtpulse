package alert

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestProviderPayloadFormatting(t *testing.T) {
	p := NotificationPayload{
		RuleName:   "WAN Down",
		Severity:   "critical",
		State:      "firing",
		Title:      "WAN Down (gw-test)",
		Summary:    "All latency targets unreachable",
		NodeName:   "gw-test",
		SourceHost: "monitor-box",
		Timestamp:  time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC),
	}

	// Discord rich embed
	raw, err := FormatDiscordBody(store.AlertChannelConfig{Username: "wrtpulse-bot"}, p)
	if err != nil {
		t.Fatalf("FormatDiscordBody: %v", err)
	}
	if !strings.Contains(string(raw), "monitor-box") {
		t.Fatalf("expected source host in discord payload: %s", string(raw))
	}
	var disc map[string]any
	if err := json.Unmarshal(raw, &disc); err != nil {
		t.Fatalf("discord json: %v", err)
	}
	if disc["username"] != "wrtpulse-bot" {
		t.Fatalf("unexpected discord username: %v", disc["username"])
	}

	// Pushover form + priority mapping
	vals, err := FormatPushoverForm(store.AlertChannelConfig{AppToken: "app-tok", UserKey: "usr-key"}, p)
	if err != nil {
		t.Fatalf("FormatPushoverForm: %v", err)
	}
	if vals.Get("priority") != "1" || !strings.Contains(vals.Get("message"), "[gw-test]") || !strings.Contains(vals.Get("message"), "Host: monitor-box") {
		t.Fatalf("unexpected pushover form: %v", vals)
	}

	// ntfy headers
	hdrs := BuildNtfyHeaders(store.AlertChannelConfig{AuthToken: "tk_test", ClickURL: "https://router.example.com"}, p)
	if hdrs["Priority"] != "5" || hdrs["Tags"] != "rotating_light" || hdrs["Authorization"] != "Bearer tk_test" {
		t.Fatalf("unexpected ntfy headers: %+v", hdrs)
	}

	// Generic webhook template
	wb, err := FormatWebhookBody(store.AlertChannelConfig{
		BodyTemplate: `{"sev":"{{.Severity}}","msg":"{{.Title}}","host":"{{.SourceHost}}"}`,
	}, p)
	if err != nil || string(wb) != `{"sev":"critical","msg":"WAN Down (gw-test)","host":"monitor-box"}` {
		t.Fatalf("unexpected webhook template body: %s err=%v", string(wb), err)
	}
}

func TestQuietHoursAndAlertCooldownRecoveryStateMachine(t *testing.T) {
	cfg := store.SyslogSettings{
		QuietHoursEnabled:  true,
		QuietHoursStart:    "22:00",
		QuietHoursEnd:      "07:00",
		QuietAllowCritical: true,
	}
	night := time.Date(2026, 6, 15, 23, 30, 0, 0, time.UTC)
	day := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)
	if !IsQuietHours(cfg, "warning", night) {
		t.Fatalf("expected warning suppressed during 22:00-07:00 quiet hours")
	}
	if IsQuietHours(cfg, "critical", night) {
		t.Fatalf("expected critical allowed when QuietAllowCritical=true")
	}
	if IsQuietHours(cfg, "warning", day) {
		t.Fatalf("expected warning allowed during daytime")
	}

	ctx := context.Background()
	c, _ := crypto.NewFromKey(make([]byte, 32))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "alerts_test.db"), c)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.EnsureBuiltinAlertRules(ctx); err != nil {
		t.Fatalf("EnsureBuiltinAlertRules: %v", err)
	}
	rules, err := st.ListAlertRules(ctx)
	if err != nil || len(rules) < 5 {
		t.Fatalf("expected builtin starter rules seeded, got %d err=%v", len(rules), err)
	}
	for _, r := range rules {
		if r.Enabled {
			t.Fatalf("expected builtin starter rule %s to start disabled", r.ID)
		}
	}

	eng := NewEngine(st, nil, nil)
	rule := rules[0]
	rule.CooldownSec = 900
	rule.NotifyRecovery = true

	t0 := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	if !eng.FireOrUpdate(ctx, rule, "wan:primary", "WAN Down", "Down", "", nil, t0) {
		t.Fatalf("first fire should succeed")
	}
	// Duplicate within 15m cooldown must be suppressed
	if eng.FireOrUpdate(ctx, rule, "wan:primary", "WAN Down", "Still down", "", nil, t0.Add(2*time.Minute)) {
		t.Fatalf("duplicate within cooldown should be suppressed")
	}
	// Resolve transitions active alert to resolved
	if !eng.ResolveIfActive(ctx, rule, "wan:primary", "WAN Recovered", "Healthy", "", t0.Add(5*time.Minute)) {
		t.Fatalf("expected active alert to resolve")
	}
	// Second resolve is a no-op
	if eng.ResolveIfActive(ctx, rule, "wan:primary", "WAN Recovered", "Healthy", "", t0.Add(6*time.Minute)) {
		t.Fatalf("already-resolved alert should not resolve twice")
	}
}

func TestNodeHighUtilizationAlertRule(t *testing.T) {
	ctx := context.Background()
	c, _ := crypto.NewFromKey(make([]byte, 32))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "node_util_test.db"), c)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.EnsureBuiltinAlertRules(ctx); err != nil {
		t.Fatalf("EnsureBuiltinAlertRules: %v", err)
	}
	// Calling again should be idempotent
	if err := st.EnsureBuiltinAlertRules(ctx); err != nil {
		t.Fatalf("EnsureBuiltinAlertRules (2nd): %v", err)
	}

	rules, err := st.ListAlertRules(ctx)
	if err != nil {
		t.Fatalf("ListAlertRules: %v", err)
	}
	var utilRule *store.AlertRule
	for i := range rules {
		if rules[i].ID == "builtin-node-high-utilization" {
			utilRule = &rules[i]
			break
		}
	}
	if utilRule == nil {
		t.Fatalf("expected builtin-node-high-utilization rule to be seeded")
	}
	if utilRule.Enabled {
		t.Fatalf("expected builtin-node-high-utilization to start disabled")
	}

	// Enable the rule
	utilRule.Enabled = true
	if _, err := st.UpdateAlertRule(ctx, utilRule.ID, *utilRule); err != nil {
		t.Fatalf("enable rule: %v", err)
	}

	// Create a test node (RFC 5737 IP)
	node, err := st.CreateNode(ctx, store.NodeInput{
		DisplayName: "ap-office",
		Host:        "192.0.2.10",
		Transport:   store.TransportSSH,
		Username:    "root",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	now := time.Now().UTC()
	// Insert high utilization sample (CPU 92%, Mem 70%, Load 3.5)
	if err := st.InsertNodeHealth(ctx, store.NodeHealthPoint{
		NodeID:        node.ID,
		Tier:          "raw",
		BucketTS:      now.Add(-30 * time.Second),
		CPUPct:        92,
		MemUsedBytes:  70_000_000,
		MemTotalBytes: 100_000_000,
		Load1m:        3.5,
		Load5m:        2.1,
		Load15m:       1.4,
	}); err != nil {
		t.Fatalf("InsertNodeHealth (high): %v", err)
	}

	eng := NewEngine(st, nil, nil)
	eng.evaluateUnifiedRules(ctx)

	events, err := st.ListAlertEvents(ctx, "firing", "", "", 10)
	if err != nil {
		t.Fatalf("ListAlertEvents (firing): %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 firing alert event, got %d", len(events))
	}
	if events[0].RuleID != "builtin-node-high-utilization" || !strings.Contains(events[0].Title, "ap-office") {
		t.Fatalf("unexpected alert event: %+v", events[0])
	}
	if !strings.Contains(events[0].Summary, "CPU 92%") || !strings.Contains(events[0].Summary, "Load 1m 3.50") {
		t.Fatalf("expected CPU and Load breaches in summary, got: %s", events[0].Summary)
	}

	// Insert normal utilization sample -> should auto-resolve
	if err := st.InsertNodeHealth(ctx, store.NodeHealthPoint{
		NodeID:        node.ID,
		Tier:          "raw",
		BucketTS:      now,
		CPUPct:        25,
		MemUsedBytes:  40_000_000,
		MemTotalBytes: 100_000_000,
		Load1m:        0.45,
		Load5m:        0.50,
		Load15m:       0.55,
	}); err != nil {
		t.Fatalf("InsertNodeHealth (normal): %v", err)
	}

	eng.evaluateUnifiedRules(ctx)

	firing, err := st.ListAlertEvents(ctx, "firing", "", "", 10)
	if err != nil {
		t.Fatalf("ListAlertEvents (after recovery): %v", err)
	}
	if len(firing) != 0 {
		t.Fatalf("expected 0 firing events after recovery, got %d", len(firing))
	}
	resolved, err := st.ListAlertEvents(ctx, "resolved", "", "", 10)
	if err != nil || len(resolved) != 1 {
		t.Fatalf("expected 1 resolved event after recovery, got %d err=%v", len(resolved), err)
	}
}

func TestWANDownHysteresisIgnoresSingleBlip(t *testing.T) {
	eng := NewEngine(nil, nil, nil)
	key := "builtin-wan-down|wan:primary"

	// 1st and 2nd consecutive blips must not trigger (required=3)
	if c, ok := eng.recordStreak(key, true, 3); ok || c != 1 {
		t.Fatalf("1st blip: got count=%d reached=%v, want 1/false", c, ok)
	}
	if c, ok := eng.recordStreak(key, true, 3); ok || c != 2 {
		t.Fatalf("2nd blip: got count=%d reached=%v, want 2/false", c, ok)
	}
	// A healthy check resets the streak
	if c, ok := eng.recordStreak(key, false, 3); ok || c != 0 {
		t.Fatalf("reset: got count=%d reached=%v, want 0/false", c, ok)
	}
	// Now 3 consecutive failures must trigger on the 3rd
	eng.recordStreak(key, true, 3)
	eng.recordStreak(key, true, 3)
	if c, ok := eng.recordStreak(key, true, 3); !ok || c != 3 {
		t.Fatalf("3rd consecutive failure: got count=%d reached=%v, want 3/true", c, ok)
	}
}
