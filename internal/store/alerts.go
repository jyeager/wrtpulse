package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const secretMask = "••••••••"

func maskChannelConfig(cfg AlertChannelConfig) AlertChannelConfig {
	out := cfg
	if out.WebhookURL != "" {
		out.WebhookURL = secretMask
	}
	if out.AppToken != "" {
		out.AppToken = secretMask
	}
	if out.UserKey != "" {
		out.UserKey = secretMask
	}
	if out.AuthToken != "" {
		out.AuthToken = secretMask
	}
	if len(out.Headers) > 0 {
		masked := make(map[string]string, len(out.Headers))
		for k, v := range out.Headers {
			lower := strings.ToLower(k)
			if strings.Contains(lower, "auth") || strings.Contains(lower, "token") || strings.Contains(lower, "key") || strings.Contains(lower, "secret") {
				masked[k] = secretMask
			} else {
				masked[k] = v
			}
		}
		out.Headers = masked
	}
	return out
}

func mergeChannelSecrets(cur, next AlertChannelConfig) AlertChannelConfig {
	out := next
	if out.WebhookURL == "" || out.WebhookURL == secretMask {
		out.WebhookURL = cur.WebhookURL
	}
	if out.AppToken == "" || out.AppToken == secretMask {
		out.AppToken = cur.AppToken
	}
	if out.UserKey == "" || out.UserKey == secretMask {
		out.UserKey = cur.UserKey
	}
	if out.AuthToken == "" || out.AuthToken == secretMask {
		out.AuthToken = cur.AuthToken
	}
	if len(out.Headers) > 0 && len(cur.Headers) > 0 {
		for k, v := range out.Headers {
			if v == secretMask {
				if orig, ok := cur.Headers[k]; ok {
					out.Headers[k] = orig
				}
			}
		}
	}
	return out
}

// ListAlertChannels returns all notification channels (with secrets masked unless unmask is true).
func (s *Store) ListAlertChannels(ctx context.Context, unmask bool) ([]AlertChannel, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, provider, config_encrypted, min_severity, enabled, created_at, updated_at
FROM alert_channels ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AlertChannel, 0)
	for rows.Next() {
		ch, err := s.scanAlertChannel(rows, unmask)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

// GetAlertChannel loads a single notification channel by ID.
func (s *Store) GetAlertChannel(ctx context.Context, id string, unmask bool) (AlertChannel, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, provider, config_encrypted, min_severity, enabled, created_at, updated_at
FROM alert_channels WHERE id = ?`, id)
	ch, err := s.scanAlertChannel(row, unmask)
	if errors.Is(err, sql.ErrNoRows) {
		return AlertChannel{}, ErrNotFound
	}
	return ch, err
}

func (s *Store) scanAlertChannel(sc scanner, unmask bool) (AlertChannel, error) {
	var (
		ch               AlertChannel
		cfgEnc           string
		enabled          int
		created, updated string
	)
	if err := sc.Scan(&ch.ID, &ch.Name, &ch.Provider, &cfgEnc, &ch.MinSeverity, &enabled, &created, &updated); err != nil {
		return AlertChannel{}, err
	}
	ch.Enabled = enabled != 0
	ch.CreatedAt = parseTime(created)
	ch.UpdatedAt = parseTime(updated)
	if cfgEnc != "" {
		plain, err := s.cipher.Decrypt(cfgEnc)
		if err != nil {
			return AlertChannel{}, fmt.Errorf("decrypt alert channel config: %w", err)
		}
		_ = json.Unmarshal([]byte(plain), &ch.Config)
		if !unmask {
			ch.Config = maskChannelConfig(ch.Config)
		}
	}
	return ch, nil
}

// CreateAlertChannel encrypts provider secrets and persists a new notification channel.
func (s *Store) CreateAlertChannel(ctx context.Context, ch AlertChannel) (AlertChannel, error) {
	if strings.TrimSpace(ch.Name) == "" {
		return AlertChannel{}, fmt.Errorf("channel name is required")
	}
	switch ch.Provider {
	case "discord", "pushover", "ntfy", "webhook":
	default:
		return AlertChannel{}, fmt.Errorf("unsupported provider %q", ch.Provider)
	}
	if ch.MinSeverity == "" {
		ch.MinSeverity = "warning"
	}
	raw, err := json.Marshal(ch.Config)
	if err != nil {
		return AlertChannel{}, err
	}
	enc, err := s.cipher.Encrypt(string(raw))
	if err != nil {
		return AlertChannel{}, err
	}
	id := newID("chan")
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
INSERT INTO alert_channels (id, name, provider, config_encrypted, min_severity, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, strings.TrimSpace(ch.Name), ch.Provider, enc, ch.MinSeverity,
		boolToInt(ch.Enabled), formatTime(now), formatTime(now),
	)
	if err != nil {
		return AlertChannel{}, err
	}
	return s.GetAlertChannel(ctx, id, false)
}

// UpdateAlertChannel updates an alert channel while preserving existing masked secrets.
func (s *Store) UpdateAlertChannel(ctx context.Context, id string, ch AlertChannel) (AlertChannel, error) {
	existing, err := s.GetAlertChannel(ctx, id, true)
	if err != nil {
		return AlertChannel{}, err
	}
	merged := mergeChannelSecrets(existing.Config, ch.Config)
	raw, err := json.Marshal(merged)
	if err != nil {
		return AlertChannel{}, err
	}
	enc, err := s.cipher.Encrypt(string(raw))
	if err != nil {
		return AlertChannel{}, err
	}
	if ch.MinSeverity == "" {
		ch.MinSeverity = existing.MinSeverity
	}
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
UPDATE alert_channels SET name = ?, provider = ?, config_encrypted = ?, min_severity = ?, enabled = ?, updated_at = ?
WHERE id = ?`,
		strings.TrimSpace(ch.Name), ch.Provider, enc, ch.MinSeverity, boolToInt(ch.Enabled), formatTime(now), id,
	)
	if err != nil {
		return AlertChannel{}, err
	}
	return s.GetAlertChannel(ctx, id, false)
}

// DeleteAlertChannel deletes a notification channel.
func (s *Store) DeleteAlertChannel(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM alert_channels WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// EnsureBuiltinAlertRules seeds curated starter alert rules in a disabled state (PRD 0004).
// Uses INSERT OR IGNORE by stable builtin ID so newly added builtin rules appear cleanly on upgrade
// without modifying or duplicating existing rules.
func (s *Store) EnsureBuiltinAlertRules(ctx context.Context) error {

	builtins := []AlertRule{
		{
			ID:             "builtin-wan-down",
			Name:           "WAN Down or Unreachable",
			Description:    "Fires when all WAN latency targets remain unreachable for 3 consecutive checks (~90s).",
			Category:       "wan",
			Severity:       "critical",
			Condition:      map[string]any{"trigger": "wan_down", "consecutive_checks": 3},
			CooldownSec:    900,
			NotifyRecovery: true,
			Enabled:        false,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-wan-high-latency",
			Name:           "WAN High Latency or Packet Loss",
			Description:    "Fires when WAN latency exceeds 120 ms or packet loss exceeds 5% for 3 consecutive checks (~90s).",
			Category:       "wan",
			Severity:       "warning",
			Condition:      map[string]any{"trigger": "wan_degraded", "max_rtt_ms": 120, "max_loss_pct": 5, "consecutive_checks": 3},
			CooldownSec:    900,
			NotifyRecovery: true,
			Enabled:        false,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-node-offline",
			Name:           "OpenWRT Node Unreachable",
			Description:    "Fires when an OpenWRT router or AP fails telemetry polling.",
			Category:       "node",
			Severity:       "critical",
			Condition:      map[string]any{"trigger": "node_offline"},
			CooldownSec:    900,
			NotifyRecovery: true,
			Enabled:        false,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-node-high-utilization",
			Name:           "OpenWRT Node High Utilization",
			Description:    "Fires when an OpenWRT node exceeds CPU (85%), RAM (85%), or 1-minute load average (3.0) thresholds.",
			Category:       "node",
			Severity:       "warning",
			Condition:      map[string]any{"trigger": "node_high_utilization", "max_cpu_pct": 85, "max_mem_pct": 85, "max_load_1m": 3.0},
			CooldownSec:    900,
			NotifyRecovery: true,
			Enabled:        false,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-node-firmware-update",
			Name:           "OpenWRT Firmware Update Available",
			Description:    "Fires when an OpenWRT node is running an older release than the latest official stable OpenWRT firmware.",
			Category:       "node",
			Severity:       "info",
			Condition:      map[string]any{"trigger": "node_firmware_update"},
			CooldownSec:    86400,
			NotifyRecovery: true,
			Enabled:        true,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-watched-device-offline",
			Name:           "Watched Device Offline",
			Description:    "Fires when any device marked as Watched stays offline for more than 5 minutes, and resolves automatically when it comes back online.",
			Category:       "device",
			Severity:       "warning",
			Condition:      map[string]any{"trigger": "watched_device_offline", "offline_minutes": 5},
			CooldownSec:    1800,
			NotifyRecovery: true,
			Enabled:        true,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-syslog-critical",
			Name:           "Critical / Error Syslog Events",
			Description:    "Fires when any OpenWRT node logs an Error, Critical, Alert, or Emergency syslog message.",
			Category:       "syslog",
			Severity:       "warning",
			Condition:      map[string]any{"severity_max": 3, "threshold_count": 1, "window_min": 5},
			CooldownSec:    900,
			NotifyRecovery: false,
			Enabled:        false,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-ssh-auth-burst",
			Name:           "Repeated SSH Auth Failures (dropbear)",
			Description:    "Fires when dropbear logs 5 or more failed SSH login attempts within 5 minutes.",
			Category:       "syslog",
			Severity:       "warning",
			Condition:      map[string]any{"app_names": []string{"dropbear"}, "q": "Bad password", "threshold_count": 5, "window_min": 5},
			CooldownSec:    900,
			NotifyRecovery: false,
			Enabled:        false,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-rogue-dhcp",
			Name:           "Rogue / Unexpected DHCP Server Detected",
			Description:    "Fires when discovery detects an unexpected DHCP server on a VLAN.",
			Category:       "dhcp",
			Severity:       "critical",
			Condition:      map[string]any{"trigger": "rogue_dhcp"},
			CooldownSec:    1800,
			NotifyRecovery: false,
			Enabled:        false,
			IsBuiltin:      true,
		},
		{
			ID:             "builtin-new-device",
			Name:           "New Unknown Device Joined Network",
			Description:    "Fires when a previously unseen client MAC joins the LAN.",
			Category:       "device",
			Severity:       "info",
			Condition:      map[string]any{"trigger": "new_device"},
			CooldownSec:    300,
			NotifyRecovery: false,
			Enabled:        false,
			IsBuiltin:      true,
		},
	}

	now := formatTime(time.Now().UTC())
	for _, r := range builtins {
		condJSON, _ := json.Marshal(r.Condition)
		_, err := s.db.ExecContext(ctx, `
INSERT OR IGNORE INTO alert_rules (
	id, name, description, category, severity, condition_json, channel_ids_json,
	cooldown_sec, notify_recovery, enabled, is_builtin, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, '[]', ?, ?, 0, 1, ?, ?)`,
			r.ID, r.Name, r.Description, r.Category, r.Severity, string(condJSON),
			r.CooldownSec, boolToInt(r.NotifyRecovery), now, now,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// ListAlertRules returns all configured alert rules (builtin and custom).
func (s *Store) ListAlertRules(ctx context.Context) ([]AlertRule, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, description, category, severity, condition_json, channel_ids_json,
       cooldown_sec, notify_recovery, enabled, is_builtin, created_at, updated_at
FROM alert_rules ORDER BY is_builtin DESC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AlertRule, 0)
	for rows.Next() {
		r, err := scanAlertRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetAlertRule loads a single alert rule by ID.
func (s *Store) GetAlertRule(ctx context.Context, id string) (AlertRule, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, description, category, severity, condition_json, channel_ids_json,
       cooldown_sec, notify_recovery, enabled, is_builtin, created_at, updated_at
FROM alert_rules WHERE id = ?`, id)
	r, err := scanAlertRule(row)
	if errors.Is(err, sql.ErrNoRows) {
		return AlertRule{}, ErrNotFound
	}
	return r, err
}

func scanAlertRule(sc scanner) (AlertRule, error) {
	var (
		r                           AlertRule
		condJSON, chanJSON          string
		notifyRec, enabled, builtin int
		created, updated            string
	)
	if err := sc.Scan(
		&r.ID, &r.Name, &r.Description, &r.Category, &r.Severity, &condJSON, &chanJSON,
		&r.CooldownSec, &notifyRec, &enabled, &builtin, &created, &updated,
	); err != nil {
		return AlertRule{}, err
	}
	r.NotifyRecovery = notifyRec != 0
	r.Enabled = enabled != 0
	r.IsBuiltin = builtin != 0
	r.CreatedAt = parseTime(created)
	r.UpdatedAt = parseTime(updated)
	r.Condition = map[string]any{}
	_ = json.Unmarshal([]byte(condJSON), &r.Condition)
	r.ChannelIDs = []string{}
	_ = json.Unmarshal([]byte(chanJSON), &r.ChannelIDs)
	return r, nil
}

// CreateAlertRule inserts a new alert rule.
func (s *Store) CreateAlertRule(ctx context.Context, r AlertRule) (AlertRule, error) {
	if strings.TrimSpace(r.Name) == "" {
		return AlertRule{}, fmt.Errorf("rule name is required")
	}
	if r.Category == "" {
		r.Category = "syslog"
	}
	if r.Severity == "" {
		r.Severity = "warning"
	}
	if r.CooldownSec <= 0 {
		r.CooldownSec = 900
	}
	if r.Condition == nil {
		r.Condition = map[string]any{}
	}
	if r.ChannelIDs == nil {
		r.ChannelIDs = []string{}
	}
	condJSON, _ := json.Marshal(r.Condition)
	chanJSON, _ := json.Marshal(r.ChannelIDs)
	id := newID("rule")
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO alert_rules (
	id, name, description, category, severity, condition_json, channel_ids_json,
	cooldown_sec, notify_recovery, enabled, is_builtin, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		id, strings.TrimSpace(r.Name), strings.TrimSpace(r.Description), r.Category, r.Severity,
		string(condJSON), string(chanJSON), r.CooldownSec, boolToInt(r.NotifyRecovery),
		boolToInt(r.Enabled), formatTime(now), formatTime(now),
	)
	if err != nil {
		return AlertRule{}, err
	}
	return s.GetAlertRule(ctx, id)
}

// UpdateAlertRule updates an existing alert rule.
func (s *Store) UpdateAlertRule(ctx context.Context, id string, r AlertRule) (AlertRule, error) {
	if _, err := s.GetAlertRule(ctx, id); err != nil {
		return AlertRule{}, err
	}
	if r.CooldownSec < 0 {
		r.CooldownSec = 0
	}
	if r.Condition == nil {
		r.Condition = map[string]any{}
	}
	if r.ChannelIDs == nil {
		r.ChannelIDs = []string{}
	}
	condJSON, _ := json.Marshal(r.Condition)
	chanJSON, _ := json.Marshal(r.ChannelIDs)
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
UPDATE alert_rules SET
	name = ?, description = ?, category = ?, severity = ?, condition_json = ?,
	channel_ids_json = ?, cooldown_sec = ?, notify_recovery = ?, enabled = ?, updated_at = ?
WHERE id = ?`,
		strings.TrimSpace(r.Name), strings.TrimSpace(r.Description), r.Category, r.Severity,
		string(condJSON), string(chanJSON), r.CooldownSec, boolToInt(r.NotifyRecovery),
		boolToInt(r.Enabled), formatTime(now), id,
	)
	if err != nil {
		return AlertRule{}, err
	}
	return s.GetAlertRule(ctx, id)
}

// DeleteAlertRule removes an alert rule.
func (s *Store) DeleteAlertRule(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM alert_rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FindLatestAlertEvent finds the most recent alert event for (ruleID, scopeKey).
func (s *Store) FindLatestAlertEvent(ctx context.Context, ruleID, scopeKey string) (AlertEvent, bool, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, COALESCE(rule_id, ''), rule_name, scope_key, status, severity, title, summary,
       context_json, fired_at, last_triggered_at, acknowledged_at, resolved_at
FROM alert_events
WHERE rule_id = ? AND scope_key = ?
ORDER BY last_triggered_at DESC LIMIT 1`, ruleID, scopeKey)
	ev, err := scanAlertEvent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return AlertEvent{}, false, nil
	}
	if err != nil {
		return AlertEvent{}, false, err
	}
	return ev, true, nil
}

func scanAlertEvent(sc scanner) (AlertEvent, error) {
	var (
		ev               AlertEvent
		ctxJSON          string
		fired, lastTrig  string
		acked, resolved  sql.NullString
	)
	if err := sc.Scan(
		&ev.ID, &ev.RuleID, &ev.RuleName, &ev.ScopeKey, &ev.Status, &ev.Severity,
		&ev.Title, &ev.Summary, &ctxJSON, &fired, &lastTrig, &acked, &resolved,
	); err != nil {
		return AlertEvent{}, err
	}
	ev.FiredAt = parseTime(fired)
	ev.LastTriggeredAt = parseTime(lastTrig)
	if acked.Valid && acked.String != "" {
		t := parseTime(acked.String)
		ev.AcknowledgedAt = &t
	}
	if resolved.Valid && resolved.String != "" {
		t := parseTime(resolved.String)
		ev.ResolvedAt = &t
	}
	if ctxJSON != "" {
		_ = json.Unmarshal([]byte(ctxJSON), &ev.Context)
	}
	return ev, nil
}

// CreateAlertEvent inserts a new firing alert event.
func (s *Store) CreateAlertEvent(ctx context.Context, ev AlertEvent) (AlertEvent, error) {
	if ev.ID == "" {
		ev.ID = newID("alrt")
	}
	if ev.Status == "" {
		ev.Status = "firing"
	}
	now := time.Now().UTC()
	if ev.FiredAt.IsZero() {
		ev.FiredAt = now
	}
	if ev.LastTriggeredAt.IsZero() {
		ev.LastTriggeredAt = now
	}
	ctxJSON, _ := json.Marshal(ev.Context)
	var ruleID any
	if ev.RuleID != "" {
		ruleID = ev.RuleID
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO alert_events (
	id, rule_id, rule_name, scope_key, status, severity, title, summary,
	context_json, fired_at, last_triggered_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ruleID, ev.RuleName, ev.ScopeKey, ev.Status, ev.Severity,
		ev.Title, ev.Summary, string(ctxJSON), formatTime(ev.FiredAt), formatTime(ev.LastTriggeredAt),
	)
	if err != nil {
		return AlertEvent{}, err
	}
	return ev, nil
}

// TouchAlertEvent updates an active alert event's last_triggered_at and summary.
func (s *Store) TouchAlertEvent(ctx context.Context, id, summary string, ts time.Time) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE alert_events SET last_triggered_at = ?, summary = ? WHERE id = ?`,
		formatTime(ts.UTC()), summary, id)
	return err
}

// AcknowledgeAlertEvent marks an alert event as acknowledged.
func (s *Store) AcknowledgeAlertEvent(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE alert_events SET status = 'acknowledged', acknowledged_at = ? WHERE id = ?`,
		formatTime(time.Now().UTC()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ResolveAlertEvent marks an alert event as resolved.
func (s *Store) ResolveAlertEvent(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE alert_events SET status = 'resolved', resolved_at = ? WHERE id = ?`,
		formatTime(time.Now().UTC()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListAlertEvents returns alert history with optional status/severity/rule filters and attached deliveries.
func (s *Store) ListAlertEvents(ctx context.Context, status, severity, ruleID string, limit int) ([]AlertEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	query := `
SELECT id, COALESCE(rule_id, ''), rule_name, scope_key, status, severity, title, summary,
       context_json, fired_at, last_triggered_at, acknowledged_at, resolved_at
FROM alert_events WHERE 1=1`
	args := make([]any, 0, 4)
	if status != "" && status != "all" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	if severity != "" && severity != "all" {
		query += ` AND severity = ?`
		args = append(args, severity)
	}
	if ruleID != "" {
		query += ` AND rule_id = ?`
		args = append(args, ruleID)
	}
	query += ` ORDER BY last_triggered_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	events := make([]AlertEvent, 0)
	for rows.Next() {
		ev, err := scanAlertEvent(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		events = append(events, ev)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// Attach delivery receipts after closing rows (SQLite MaxOpenConns=1).
	for i := range events {
		delivs, err := s.ListAlertDeliveries(ctx, events[i].ID)
		if err == nil {
			events[i].Deliveries = delivs
		}
	}
	return events, nil
}

// RecordAlertDelivery persists a channel notification delivery receipt.
func (s *Store) RecordAlertDelivery(ctx context.Context, d AlertDelivery) error {
	if d.ID == "" {
		d.ID = newID("dlv")
	}
	var chID any
	if d.ChannelID != "" {
		chID = d.ChannelID
	}
	var sentAt any
	if d.SentAt != nil {
		sentAt = formatTime(d.SentAt.UTC())
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO alert_deliveries (id, alert_event_id, channel_id, channel_name, status, attempts, http_status, error_message, sent_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.AlertEventID, chID, d.ChannelName, d.Status, d.Attempts, d.HTTPStatus, d.ErrorMessage, sentAt,
	)
	return err
}

// ListAlertDeliveries returns delivery receipts for one alert event.
func (s *Store) ListAlertDeliveries(ctx context.Context, eventID string) ([]AlertDelivery, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, alert_event_id, COALESCE(channel_id, ''), channel_name, status, attempts, http_status, error_message, sent_at
FROM alert_deliveries WHERE alert_event_id = ? ORDER BY rowid ASC`, eventID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AlertDelivery, 0)
	for rows.Next() {
		var d AlertDelivery
		var sent sql.NullString
		if err := rows.Scan(&d.ID, &d.AlertEventID, &d.ChannelID, &d.ChannelName, &d.Status, &d.Attempts, &d.HTTPStatus, &d.ErrorMessage, &sent); err != nil {
			return nil, err
		}
		if sent.Valid && sent.String != "" {
			t := parseTime(sent.String)
			d.SentAt = &t
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
