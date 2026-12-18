package alert

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/firmware"
	"github.com/jyeager/wrtpulse/internal/metrics"
	"github.com/jyeager/wrtpulse/internal/store"
	"github.com/jyeager/wrtpulse/internal/syslog"
)

// RulePreviewResult is returned by POST /api/v1/alerts/rules/preview.
type RulePreviewResult struct {
	WindowHours int                 `json:"window_hours"`
	MatchCount  int                 `json:"match_count"`
	Samples     []store.SyslogEntry `json:"samples"`
}

// Engine evaluates Syslog + PRD 0001–0003 alert rules with deduplication, cooldowns,
// recovery notifications, quiet hours, and async bounded-retry channel dispatch.
type Engine struct {
	store   *store.Store
	metrics *metrics.Service
	logger  *slog.Logger

	// Sliding window timestamps per (ruleID|scopeKey) for burst/rate syslog rules.
	burstMu sync.Mutex
	bursts  map[string][]time.Time

	// Track which device IDs have already been alerted for new_device.
	seenMu       sync.Mutex
	seenDevices  map[string]bool
	seenInitDone bool

	// Consecutive failure counters per (ruleID|scopeKey) for stateful hysteresis (e.g., WAN Down).
	streakMu sync.Mutex
	streaks  map[string]int
}

// NewEngine creates the Unified Alerting Engine.
func NewEngine(s *store.Store, metSvc *metrics.Service, logger *slog.Logger) *Engine {
	if logger == nil {
		logger = slog.Default()
	}
	return &Engine{
		store:       s,
		metrics:     metSvc,
		logger:      logger,
		bursts:      make(map[string][]time.Time),
		seenDevices: make(map[string]bool),
		streaks:     make(map[string]int),
	}
}

func (e *Engine) recordStreak(key string, bad bool, required int) (int, bool) {
	if required < 1 {
		required = 1
	}
	e.streakMu.Lock()
	defer e.streakMu.Unlock()
	if !bad {
		delete(e.streaks, key)
		return 0, false
	}
	e.streaks[key]++
	return e.streaks[key], e.streaks[key] >= required
}

// Start seeds built-in disabled starter rules and launches the periodic PRD 0001–0003 evaluator.
func (e *Engine) Start(ctx context.Context) {
	if err := e.store.EnsureBuiltinAlertRules(ctx); err != nil {
		e.logger.Warn("ensure builtin alert rules failed", "err", err)
	}
	go e.runPeriodicLoop(ctx)
}

// TestChannel dispatches a synthetic test notification and returns HTTP status + error diagnostics.
func (e *Engine) TestChannel(ctx context.Context, channelID string) (int, error) {
	ch, err := e.store.GetAlertChannel(ctx, channelID, true)
	if err != nil {
		return 0, err
	}
	payload := NotificationPayload{
		RuleName:  "Test Notification",
		Category:  "test",
		Severity:  "info",
		State:     "test",
		Title:     "wrtpulse Test Notification",
		Summary:   fmt.Sprintf("Your %s channel (%s) is configured and reachable from wrtpulse.", ch.Provider, ch.Name),
		Timestamp: time.Now().UTC(),
	}
	return SendToChannel(ctx, ch, payload)
}

// PreviewSyslogRule backtests a draft syslog rule condition against the last 24h of SQLite/FTS5 logs.
func (e *Engine) PreviewSyslogRule(ctx context.Context, cond map[string]any) (RulePreviewResult, error) {
	q := ConditionToSyslogQuery(cond)
	since := time.Now().UTC().Add(-24 * time.Hour)
	q.From = &since
	q.Limit = 500
	matches, err := e.store.QuerySyslogEntries(ctx, q)
	if err != nil {
		return RulePreviewResult{}, err
	}
	samples := matches
	if len(samples) > 15 {
		samples = samples[:15]
	}
	return RulePreviewResult{
		WindowHours: 24,
		MatchCount:  len(matches),
		Samples:     samples,
	}, nil
}

// EvaluateFirmwareStatus evaluates enabled `node_firmware_update` alert rules whenever
// the OpenWRT Firmware Tracker completes a check against official stable releases.
func (e *Engine) EvaluateFirmwareStatus(ctx context.Context, status firmware.StatusResponse) {
	rules, err := e.store.ListAlertRules(ctx)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, rule := range rules {
		if !rule.Enabled || rule.Category != "node" {
			continue
		}
		trig, _ := rule.Condition["trigger"].(string)
		if trig != "node_firmware_update" {
			continue
		}
		for _, n := range status.Nodes {
			scope := "fw:" + n.NodeID
			if n.UpdateAvailable {
				title := fmt.Sprintf("Firmware Update Available: %s (%s → %s)", n.NodeName, n.CurrentVersion, n.LatestVersion)
				summary := fmt.Sprintf("OpenWRT %s is available for %s (currently running %s).", n.LatestVersion, n.NodeName, n.CurrentVersion)
				if n.BranchUpdateAvailable && n.BranchLatest != "" && n.BranchLatest != n.LatestVersion {
					summary += fmt.Sprintf(" Point release %s is also available on your current branch.", n.BranchLatest)
				}
				if n.DownloadURL != "" {
					summary += " Firmware Selector: " + n.DownloadURL
				}
				e.FireOrUpdate(ctx, rule, scope, title, summary, n.NodeName, map[string]any{
					"node_id":         n.NodeID,
					"current_version": n.CurrentVersion,
					"latest_version":  n.LatestVersion,
					"download_url":    n.DownloadURL,
				}, now)
			} else if n.Status == "up_to_date" {
				e.ResolveIfActive(ctx, rule, scope,
					fmt.Sprintf("Firmware Up to Date: %s (%s)", n.NodeName, n.CurrentVersion),
					fmt.Sprintf("%s is now running the latest stable OpenWRT release (%s).", n.NodeName, n.CurrentVersion),
					n.NodeName, now)
			}
		}
	}
}

// EvaluateSyslogBatch evaluates all enabled syslog rules against a newly persisted batch of entries.
func (e *Engine) EvaluateSyslogBatch(ctx context.Context, entries []store.SyslogEntry) {
	if len(entries) == 0 {
		return
	}
	rules, err := e.store.ListAlertRules(ctx)
	if err != nil {
		return
	}
	for _, rule := range rules {
		if !rule.Enabled || rule.Category != "syslog" {
			continue
		}
		q := ConditionToSyslogQuery(rule.Condition)
		var compiledRE *regexp.Regexp
		if strings.TrimSpace(q.Regex) != "" {
			compiledRE, _ = regexp.Compile(q.Regex)
		}
		threshold := intFromMap(rule.Condition, "threshold_count", 1)
		if threshold < 1 {
			threshold = 1
		}
		windowMin := intFromMap(rule.Condition, "window_min", 5)
		if windowMin < 1 {
			windowMin = 5
		}

		for _, entry := range entries {
			if !syslog.MatchesQuery(entry, q, compiledRE) {
				continue
			}
			scopeKey := "syslog:" + entry.NodeID
			if entry.NodeID == "" {
				scopeKey = "syslog:" + entry.SourceHost
			}
			now := entry.ReceivedAt
			if now.IsZero() {
				now = time.Now().UTC()
			}
			if threshold > 1 {
				if !e.recordAndCheckBurst(rule.ID+"|"+scopeKey, now, threshold, time.Duration(windowMin)*time.Minute) {
					continue
				}
			}
			nodeLabel := entry.NodeName
			if nodeLabel == "" {
				nodeLabel = entry.SourceHost
			}
			title := rule.Name
			if nodeLabel != "" {
				title = fmt.Sprintf("%s (%s)", rule.Name, nodeLabel)
			}
			summary := fmt.Sprintf("[%s] %s", entry.AppName, entry.Message)
			if threshold > 1 {
				summary = fmt.Sprintf("%d matching logs in %dm — latest: %s", threshold, windowMin, summary)
			}
			e.FireOrUpdate(ctx, rule, scopeKey, title, summary, nodeLabel, map[string]any{
				"node_id":   entry.NodeID,
				"node_name": nodeLabel,
				"log_id":    entry.ID,
				"app_name":  entry.AppName,
			}, now)
		}
	}
}

func (e *Engine) recordAndCheckBurst(key string, now time.Time, threshold int, window time.Duration) bool {
	e.burstMu.Lock()
	defer e.burstMu.Unlock()
	cutoff := now.Add(-window)
	cur := e.bursts[key]
	pruned := cur[:0]
	for _, t := range cur {
		if !t.Before(cutoff) {
			pruned = append(pruned, t)
		}
	}
	pruned = append(pruned, now)
	e.bursts[key] = pruned
	return len(pruned) >= threshold
}

func (e *Engine) runPeriodicLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.evaluateUnifiedRules(ctx)
		}
	}
}

func (e *Engine) evaluateUnifiedRules(ctx context.Context) {
	rules, err := e.store.ListAlertRules(ctx)
	if err != nil {
		return
	}
	enabled := make([]store.AlertRule, 0)
	for _, r := range rules {
		if r.Enabled && r.Category != "syslog" {
			enabled = append(enabled, r)
		}
	}
	if len(enabled) == 0 {
		return
	}

	now := time.Now().UTC()
	env, _ := e.store.LoadEnvironment(ctx)
	var ov metrics.OverviewMetrics
	if e.metrics != nil {
		ov, _ = e.metrics.GetOverviewMetrics(ctx, "1h")
	}

	for _, rule := range enabled {
		trigger, _ := rule.Condition["trigger"].(string)
		switch rule.Category {
		case "wan":
			switch trigger {
			case "wan_down":
				required := intFromMap(rule.Condition, "consecutive_checks", 3)
				streakKey := rule.ID + "|wan:primary"
				if ov.WANReachability == "down" {
					if count, reached := e.recordStreak(streakKey, true, required); reached {
						e.FireOrUpdate(
							ctx, rule, "wan:primary", rule.Name,
							fmt.Sprintf("All configured WAN latency targets have been unreachable for %d consecutive checks (~%ds).", count, count*30),
							"", nil, now,
						)
					}
				} else if ov.WANReachability == "healthy" || ov.WANReachability == "degraded" {
					e.recordStreak(streakKey, false, required)
					e.ResolveIfActive(ctx, rule, "wan:primary", "WAN Recovered", "WAN connectivity and latency probes are reachable again.", "", now)
				}
			case "wan_degraded":
				maxRTT := floatFromMap(rule.Condition, "max_rtt_ms", 120)
				maxLoss := floatFromMap(rule.Condition, "max_loss_pct", 5)
				required := intFromMap(rule.Condition, "consecutive_checks", 3)
				streakKey := rule.ID + "|wan:latency"
				bad := false
				reason := ""
				for _, t := range ov.WANLatency {
					if t.CurrentRTTMS > maxRTT || t.PacketLossPct > maxLoss {
						bad = true
						reason = fmt.Sprintf("%s RTT %.1fms (limit %.0fms), loss %.0f%% (limit %.0f%%)", t.Label, t.CurrentRTTMS, maxRTT, t.PacketLossPct, maxLoss)
						break
					}
				}
				if bad {
					if count, reached := e.recordStreak(streakKey, true, required); reached {
						e.FireOrUpdate(ctx, rule, "wan:latency", rule.Name, fmt.Sprintf("%s (%d consecutive checks)", reason, count), "", nil, now)
					}
				} else if len(ov.WANLatency) > 0 {
					e.recordStreak(streakKey, false, required)
					e.ResolveIfActive(ctx, rule, "wan:latency", "WAN Latency Recovered", "WAN latency and packet loss returned within thresholds.", "", now)
				}
			}

		case "node":
			switch trigger {
			case "node_offline":
				for _, n := range env.Nodes {
					scope := "node:" + n.ID
					if n.Status == "error" {
						e.FireOrUpdate(ctx, rule, scope, fmt.Sprintf("%s Unreachable", n.DisplayName), n.LastError, n.DisplayName, map[string]any{"node_id": n.ID}, now)
					} else if n.Status == "connected" {
						e.ResolveIfActive(ctx, rule, scope, fmt.Sprintf("%s Back Online", n.DisplayName), "OpenWRT node is reachable again.", n.DisplayName, now)
					}
				}
			case "node_high_utilization":
				maxCPU := floatFromMap(rule.Condition, "max_cpu_pct", 85)
				maxMem := floatFromMap(rule.Condition, "max_mem_pct", 85)
				maxLoad := floatFromMap(rule.Condition, "max_load_1m", 3.0)
				healthPts, hErr := e.store.QueryNodeHealth(ctx, "", "raw", now.Add(-15*time.Minute))
				if hErr != nil {
					continue
				}
				latestByNode := make(map[string]store.NodeHealthPoint)
				for _, pt := range healthPts {
					if prev, ok := latestByNode[pt.NodeID]; !ok || pt.BucketTS.After(prev.BucketTS) {
						latestByNode[pt.NodeID] = pt
					}
				}
				for _, n := range env.Nodes {
					h, ok := latestByNode[n.ID]
					if !ok {
						continue
					}
					memPct := 0.0
					if h.MemTotalBytes > 0 {
						memPct = float64(h.MemUsedBytes) / float64(h.MemTotalBytes) * 100
					}
					var reasons []string
					if maxCPU > 0 && h.CPUPct >= maxCPU {
						reasons = append(reasons, fmt.Sprintf("CPU %.0f%% (limit %.0f%%)", h.CPUPct, maxCPU))
					}
					if maxMem > 0 && h.MemTotalBytes > 0 && memPct >= maxMem {
						reasons = append(reasons, fmt.Sprintf("RAM %.0f%% (limit %.0f%%)", memPct, maxMem))
					}
					if maxLoad > 0 && h.Load1m >= maxLoad {
						reasons = append(reasons, fmt.Sprintf("Load 1m %.2f (limit %.1f)", h.Load1m, maxLoad))
					}
					scope := "node_util:" + n.ID
					if len(reasons) > 0 {
						e.FireOrUpdate(
							ctx,
							rule,
							scope,
							fmt.Sprintf("%s High Utilization", n.DisplayName),
							strings.Join(reasons, ", "),
							n.DisplayName,
							map[string]any{
								"node_id":      n.ID,
								"cpu_pct":      h.CPUPct,
								"mem_used_pct": memPct,
								"load_1m":      h.Load1m,
							},
							now,
						)
					} else {
						e.ResolveIfActive(
							ctx,
							rule,
							scope,
							fmt.Sprintf("%s Utilization Normal", n.DisplayName),
							fmt.Sprintf("CPU %.0f%%, RAM %.0f%%, Load 1m %.2f returned within thresholds.", h.CPUPct, memPct, h.Load1m),
							n.DisplayName,
							now,
						)
					}
				}
			}

		case "dhcp":
			if trigger == "rogue_dhcp" {
				for _, d := range env.DHCPServers {
					if !d.Expected {
						scope := fmt.Sprintf("dhcp:%s:%d", d.ServerIP, d.VLANID)
						e.FireOrUpdate(ctx, rule, scope, rule.Name, fmt.Sprintf("Unexpected DHCP server %s detected on VLAN %d.", d.ServerIP, d.VLANID), "", map[string]any{"server_ip": d.ServerIP, "vlan_id": d.VLANID}, now)
					}
				}
			}

		case "device":
			if trigger == "new_device" {
				devs, _, dErr := e.store.ListDevices(ctx, store.DeviceFilter{IncludeArchived: false})
				if dErr != nil {
					continue
				}
				e.seenMu.Lock()
				if !e.seenInitDone {
					for _, d := range devs {
						e.seenDevices[d.ID] = true
					}
					e.seenInitDone = true
					e.seenMu.Unlock()
					continue
				}
				var newDevs []store.Device
				for _, d := range devs {
					if !e.seenDevices[d.ID] {
						e.seenDevices[d.ID] = true
						newDevs = append(newDevs, d)
					}
				}
				e.seenMu.Unlock()

				for _, d := range newDevs {
					scope := "device:" + d.ID
					mac := "unknown MAC"
					if len(d.Interfaces) > 0 && d.Interfaces[0].MAC != "" {
						mac = d.Interfaces[0].MAC
					}
					e.FireOrUpdate(ctx, rule, scope, fmt.Sprintf("New Device: %s", d.DisplayName), fmt.Sprintf("First seen on network (%s).", mac), "", map[string]any{"device_id": d.ID}, now)
				}
			} else if trigger == "watched_device_offline" {
				offlineMin := intFromMap(rule.Condition, "offline_minutes", 5)
				if offlineMin < 1 {
					offlineMin = 5
				}
				threshold := time.Duration(offlineMin) * time.Minute
				watchedDevs, _, wErr := e.store.ListDevices(ctx, store.DeviceFilter{IncludeArchived: false, WatchedOnly: true})
				if wErr != nil {
					continue
				}
				for _, d := range watchedDevs {
					scope := "watched-dev:" + d.ID
					if d.Status == "offline" && !d.LastSeenAt.IsZero() && now.Sub(d.LastSeenAt) >= threshold {
						downFor := now.Sub(d.LastSeenAt).Round(time.Minute)
						ipInfo := ""
						nodeName := ""
						if len(d.Interfaces) > 0 {
							nodeName = d.Interfaces[0].NodeName
							if len(d.Interfaces[0].Addresses) > 0 {
								ipInfo = " (" + d.Interfaces[0].Addresses[0].IPAddress + ")"
							}
						}
						e.FireOrUpdate(
							ctx, rule, scope,
							fmt.Sprintf("Watched Device Offline: %s", d.DisplayName),
							fmt.Sprintf("Watched device %s%s has been offline for %s (last seen %s).", d.DisplayName, ipInfo, downFor, d.LastSeenAt.Format(time.RFC822)),
							nodeName,
							map[string]any{"device_id": d.ID, "offline_minutes": int(downFor.Minutes())},
							now,
						)
					} else if d.Status == "online" {
						e.ResolveIfActive(
							ctx, rule, scope,
							fmt.Sprintf("Watched Device Back Online: %s", d.DisplayName),
							fmt.Sprintf("Watched device %s is back online.", d.DisplayName),
							"", now,
						)
					}
				}
			}
		}
	}
}

// FireOrUpdate applies deduplication & per-rule cooldowns, persists the AlertEvent, and dispatches notifications.
func (e *Engine) FireOrUpdate(ctx context.Context, rule store.AlertRule, scopeKey, title, summary, nodeName string, ctxData map[string]any, now time.Time) bool {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	latest, found, _ := e.store.FindLatestAlertEvent(ctx, rule.ID, scopeKey)
	if found && latest.Status != "resolved" {
		cooldown := time.Duration(rule.CooldownSec) * time.Second
		if now.Sub(latest.LastTriggeredAt) < cooldown {
			// Within cooldown window: suppress duplicate notification.
			return false
		}
		_ = e.store.TouchAlertEvent(ctx, latest.ID, summary, now)
		e.dispatchAsync(latest.ID, rule, NotificationPayload{
			EventID:   latest.ID,
			RuleName:  rule.Name,
			Category:  rule.Category,
			Severity:  rule.Severity,
			State:     "firing",
			Title:     title,
			Summary:   summary,
			NodeName:  nodeName,
			Timestamp: now,
			Context:   ctxData,
		})
		return true
	}

	// If previously resolved within cooldown, still respect cooldown before re-notifying.
	if found && latest.Status == "resolved" {
		cooldown := time.Duration(rule.CooldownSec) * time.Second
		if now.Sub(latest.LastTriggeredAt) < cooldown {
			return false
		}
	}

	ev, err := e.store.CreateAlertEvent(ctx, store.AlertEvent{
		RuleID:          rule.ID,
		RuleName:        rule.Name,
		ScopeKey:        scopeKey,
		Status:          "firing",
		Severity:        rule.Severity,
		Title:           title,
		Summary:         summary,
		Context:         ctxData,
		FiredAt:         now,
		LastTriggeredAt: now,
	})
	if err != nil {
		return false
	}

	e.dispatchAsync(ev.ID, rule, NotificationPayload{
		EventID:   ev.ID,
		RuleName:  rule.Name,
		Category:  rule.Category,
		Severity:  rule.Severity,
		State:     "firing",
		Title:     title,
		Summary:   summary,
		NodeName:  nodeName,
		Timestamp: now,
		Context:   ctxData,
	})
	return true
}

// ResolveIfActive resolves an active alert for (ruleID, scopeKey) and optionally sends a green recovery notice.
func (e *Engine) ResolveIfActive(ctx context.Context, rule store.AlertRule, scopeKey, title, summary, nodeName string, now time.Time) bool {
	latest, found, _ := e.store.FindLatestAlertEvent(ctx, rule.ID, scopeKey)
	if !found || latest.Status == "resolved" {
		return false
	}
	_ = e.store.ResolveAlertEvent(ctx, latest.ID)
	if rule.NotifyRecovery {
		e.dispatchAsync(latest.ID, rule, NotificationPayload{
			EventID:   latest.ID,
			RuleName:  rule.Name,
			Category:  rule.Category,
			Severity:  rule.Severity,
			State:     "resolved",
			Title:     title,
			Summary:   summary,
			NodeName:  nodeName,
			Timestamp: now,
		})
	}
	return true
}

func (e *Engine) dispatchAsync(eventID string, rule store.AlertRule, payload NotificationPayload) {
	go func() {
		ctx := context.Background()
		cfg, _ := e.store.GetSyslogSettings(ctx)
		if IsQuietHours(cfg, payload.Severity, time.Now()) {
			return
		}

		channels, err := e.store.ListAlertChannels(ctx, true)
		if err != nil || len(channels) == 0 {
			return
		}
		targetSet := map[string]bool{}
		for _, id := range rule.ChannelIDs {
			targetSet[id] = true
		}
		for _, ch := range channels {
			if !ch.Enabled {
				continue
			}
			// If rule specifies target channels, match them; if empty, dispatch to all enabled channels meeting min_severity.
			if len(targetSet) > 0 && !targetSet[ch.ID] {
				continue
			}
			if !severityMeetsMinimum(payload.Severity, ch.MinSeverity) && payload.State != "resolved" {
				continue
			}
			e.deliverWithRetry(ctx, eventID, ch, payload)
		}
	}()
}

func (e *Engine) deliverWithRetry(ctx context.Context, eventID string, ch store.AlertChannel, payload NotificationPayload) {
	backoffs := []time.Duration{0, 1 * time.Second, 3 * time.Second}
	var lastStatus int
	var lastErr error
	attempts := 0

	for i, wait := range backoffs {
		if wait > 0 {
			time.Sleep(wait)
		}
		attempts = i + 1
		lastStatus, lastErr = SendToChannel(ctx, ch, payload)
		if lastErr == nil {
			now := time.Now().UTC()
			_ = e.store.RecordAlertDelivery(ctx, store.AlertDelivery{
				AlertEventID: eventID,
				ChannelID:    ch.ID,
				ChannelName:  ch.Name,
				Status:       "sent",
				Attempts:     attempts,
				HTTPStatus:   lastStatus,
				SentAt:       &now,
			})
			return
		}
	}
	errMsg := ""
	if lastErr != nil {
		errMsg = lastErr.Error()
	}
	_ = e.store.RecordAlertDelivery(ctx, store.AlertDelivery{
		AlertEventID: eventID,
		ChannelID:    ch.ID,
		ChannelName:  ch.Name,
		Status:       "failed",
		Attempts:     attempts,
		HTTPStatus:   lastStatus,
		ErrorMessage: errMsg,
	})
}

// IsQuietHours reports whether notifications should be suppressed at localTime under cfg.
func IsQuietHours(cfg store.SyslogSettings, severity string, localTime time.Time) bool {
	if !cfg.QuietHoursEnabled {
		return false
	}
	if cfg.QuietAllowCritical && strings.EqualFold(severity, "critical") {
		return false
	}
	startMin, ok1 := parseHHMM(cfg.QuietHoursStart)
	endMin, ok2 := parseHHMM(cfg.QuietHoursEnd)
	if !ok1 || !ok2 {
		return false
	}
	curMin := localTime.Hour()*60 + localTime.Minute()
	if startMin <= endMin {
		return curMin >= startMin && curMin < endMin
	}
	// Overnight window (e.g., 22:00 -> 07:00)
	return curMin >= startMin || curMin < endMin
}

func parseHHMM(raw string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, false
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil || h < 0 || h > 23 {
		return 0, false
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func severityRank(s string) int {
	switch strings.ToLower(s) {
	case "critical":
		return 3
	case "warning":
		return 2
	default:
		return 1
	}
}

func severityMeetsMinimum(actual, minimum string) bool {
	return severityRank(actual) >= severityRank(minimum)
}

// ConditionToSyslogQuery translates an AlertRule's JSON condition map into a structured SyslogQuery.
func ConditionToSyslogQuery(cond map[string]any) store.SyslogQuery {
	var q store.SyslogQuery
	if cond == nil {
		return q
	}
	if s, ok := cond["q"].(string); ok {
		q.Q = s
	}
	if s, ok := cond["regex"].(string); ok {
		q.Regex = s
	}
	if s, ok := cond["exclude"].(string); ok {
		q.Exclude = s
	}
	if s, ok := cond["device_id"].(string); ok {
		q.DeviceID = s
	}
	if b, ok := cond["include_unassigned"].(bool); ok {
		q.IncludeUnowned = b
	}
	if v, ok := numberFromAny(cond["severity_max"]); ok {
		iv := int(v)
		q.SeverityMax = &iv
	}
	q.NodeIDs = stringSliceFromAny(cond["node_ids"])
	q.AppNames = stringSliceFromAny(cond["app_names"])
	for _, raw := range anySlice(cond["severities"]) {
		if v, ok := numberFromAny(raw); ok {
			q.Severities = append(q.Severities, int(v))
		}
	}
	return q
}

func numberFromAny(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func intFromMap(m map[string]any, key string, def int) int {
	if m == nil {
		return def
	}
	if v, ok := numberFromAny(m[key]); ok {
		return int(v)
	}
	return def
}

func floatFromMap(m map[string]any, key string, def float64) float64 {
	if m == nil {
		return def
	}
	if v, ok := numberFromAny(m[key]); ok {
		return v
	}
	return def
}

func anySlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func stringSliceFromAny(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok && strings.TrimSpace(str) != "" {
				out = append(out, strings.TrimSpace(str))
			}
		}
		return out
	default:
		return nil
	}
}
