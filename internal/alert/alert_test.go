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
		RuleName:  "WAN Down",
		Severity:  "critical",
		State:     "firing",
		Title:     "WAN Down (gw-test)",
		Summary:   "All latency targets unreachable",
		NodeName:  "gw-test",
		Timestamp: time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC),
	}

	// Discord rich embed
	raw, err := FormatDiscordBody(store.AlertChannelConfig{Username: "wrtpulse-bot"}, p)
	if err != nil {
		t.Fatalf("FormatDiscordBody: %v", err)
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
	if vals.Get("priority") != "1" || !strings.Contains(vals.Get("message"), "[gw-test]") {
		t.Fatalf("unexpected pushover form: %v", vals)
	}

	// ntfy headers
	hdrs := BuildNtfyHeaders(store.AlertChannelConfig{AuthToken: "tk_test", ClickURL: "https://router.example.com"}, p)
	if hdrs["Priority"] != "5" || hdrs["Tags"] != "rotating_light" || hdrs["Authorization"] != "Bearer tk_test" {
		t.Fatalf("unexpected ntfy headers: %+v", hdrs)
	}

	// Generic webhook template
	wb, err := FormatWebhookBody(store.AlertChannelConfig{
		BodyTemplate: `{"sev":"{{.Severity}}","msg":"{{.Title}}"}`,
	}, p)
	if err != nil || string(wb) != `{"sev":"critical","msg":"WAN Down (gw-test)"}` {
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
