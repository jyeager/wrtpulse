package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// InsertWiFiRadioMetric stores or replaces one RF telemetry sample for a node's radio.
func (s *Store) InsertWiFiRadioMetric(ctx context.Context, m WiFiRadioMetric) error {
	ts := m.BucketTS.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO wifi_radio_metrics (
	node_id, radio_name, ifname, band, channel, channel_width,
	tx_power_dbm, noise_dbm, busy_pct, rx_busy_pct, tx_busy_pct,
	client_count, avg_signal_dbm, weak_client_count, bucket_ts
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(node_id, radio_name, bucket_ts) DO UPDATE SET
	ifname = excluded.ifname,
	band = excluded.band,
	channel = excluded.channel,
	channel_width = excluded.channel_width,
	tx_power_dbm = excluded.tx_power_dbm,
	noise_dbm = excluded.noise_dbm,
	busy_pct = excluded.busy_pct,
	rx_busy_pct = excluded.rx_busy_pct,
	tx_busy_pct = excluded.tx_busy_pct,
	client_count = excluded.client_count,
	avg_signal_dbm = excluded.avg_signal_dbm,
	weak_client_count = excluded.weak_client_count`,
		m.NodeID, m.RadioName, m.Ifname, m.Band, m.Channel, m.ChannelWidth,
		m.TXPowerDBm, m.NoiseDBm, m.BusyPct, m.RXBusyPct, m.TXBusyPct,
		m.ClientCount, m.AvgSignalDBm, m.WeakClientCount, formatTime(ts),
	)
	if err != nil {
		return fmt.Errorf("insert wifi_radio_metric: %w", err)
	}
	return nil
}

// QueryWiFiRadioMetrics returns RF health samples since the given time ordered ascending.
func (s *Store) QueryWiFiRadioMetrics(ctx context.Context, since time.Time) ([]WiFiRadioMetric, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT node_id, radio_name, ifname, band, channel, channel_width,
       tx_power_dbm, noise_dbm, busy_pct, rx_busy_pct, tx_busy_pct,
       client_count, avg_signal_dbm, weak_client_count, bucket_ts
FROM wifi_radio_metrics
WHERE bucket_ts >= ?
ORDER BY bucket_ts ASC`, formatTime(since.UTC()))
	if err != nil {
		return nil, fmt.Errorf("query wifi_radio_metrics: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]WiFiRadioMetric, 0)
	for rows.Next() {
		var m WiFiRadioMetric
		var tsStr string
		if err := rows.Scan(
			&m.NodeID, &m.RadioName, &m.Ifname, &m.Band, &m.Channel, &m.ChannelWidth,
			&m.TXPowerDBm, &m.NoiseDBm, &m.BusyPct, &m.RXBusyPct, &m.TXBusyPct,
			&m.ClientCount, &m.AvgSignalDBm, &m.WeakClientCount, &tsStr,
		); err != nil {
			return nil, err
		}
		m.BucketTS = parseTime(tsStr)
		out = append(out, m)
	}
	return out, rows.Err()
}

// PruneWiFiRadioMetrics removes RF radio samples older than cutoff.
func (s *Store) PruneWiFiRadioMetrics(ctx context.Context, cutoff time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM wifi_radio_metrics WHERE bucket_ts < ?`, formatTime(cutoff.UTC()))
	return err
}

// ClassifyHostapdRoamType inspects hostapd syslog messages for a client MAC around a roam event
// and returns "ft_80211r" (802.11r Fast Transition), "standard" (full 4-way re-auth), or "" (unknown).
func ClassifyHostapdRoamType(messages []string) string {
	sawStandard := false
	for _, msg := range messages {
		low := strings.ToLower(msg)
		if strings.Contains(low, "auth_alg=ft") ||
			strings.Contains(low, "ft authentication already completed") ||
			strings.Contains(low, "pairwise key handshake completed (ft)") ||
			strings.Contains(low, "ft-psk") ||
			strings.Contains(low, "ft-sae") ||
			strings.Contains(low, "ft-eap") {
			return "ft_80211r"
		}
		if strings.Contains(low, "auth_alg=open") ||
			strings.Contains(low, "auth_alg=sae") ||
			strings.Contains(low, "eapol-4way-hs-completed") ||
			strings.Contains(low, "pairwise key handshake completed (rsn)") ||
			strings.Contains(low, "pairwise key handshake completed (wpa)") {
			sawStandard = true
		}
	}
	if sawStandard {
		return "standard"
	}
	return ""
}

// DetectRoamTypeFromSyslog correlates a roaming event against hostapd syslog entries within [-6m, +2m].
func (s *Store) DetectRoamTypeFromSyslog(ctx context.Context, mac, toNodeID string, roamedAt time.Time) string {
	mac = strings.ToLower(strings.TrimSpace(mac))
	if mac == "" {
		return ""
	}
	ts := roamedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	startStr := formatTime(ts.Add(-6 * time.Minute))
	endStr := formatTime(ts.Add(2 * time.Minute))
	macPattern := "%" + mac + "%"

	var (
		rows *sql.Rows
		err  error
	)
	if toNodeID != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT message
FROM syslog_entries
WHERE event_ts >= ? AND event_ts <= ?
  AND (node_id = ? OR node_id = '')
  AND (LOWER(app_name) LIKE '%hostapd%' OR LOWER(message) LIKE '%hostapd%' OR LOWER(message) LIKE '%ap-sta-connected%' OR LOWER(message) LIKE '%eapol-4way%')
  AND LOWER(message) LIKE ?
ORDER BY event_ts DESC
LIMIT 25`, startStr, endStr, toNodeID, macPattern)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT message
FROM syslog_entries
WHERE event_ts >= ? AND event_ts <= ?
  AND (LOWER(app_name) LIKE '%hostapd%' OR LOWER(message) LIKE '%hostapd%' OR LOWER(message) LIKE '%ap-sta-connected%' OR LOWER(message) LIKE '%eapol-4way%')
  AND LOWER(message) LIKE ?
ORDER BY event_ts DESC
LIMIT 25`, startStr, endStr, macPattern)
	}
	if err != nil {
		return ""
	}
	defer func() { _ = rows.Close() }()

	var msgs []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err == nil {
			msgs = append(msgs, m)
		}
	}
	return ClassifyHostapdRoamType(msgs)
}

// InsertWiFiRoamingEvent records a wireless client AP-to-AP roaming transition.
func (s *Store) InsertWiFiRoamingEvent(ctx context.Context, ev WiFiRoamingEvent) error {
	if ev.ID == "" {
		ev.ID = newID("roam")
	}
	ts := ev.RoamedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	if ev.RoamType == "" {
		ev.RoamType = s.DetectRoamTypeFromSyslog(ctx, ev.MAC, ev.ToNodeID, ts)
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO wifi_roaming_events (
	id, device_id, mac, display_name, ssid,
	from_node_id, from_node_name, from_bssid, from_band, from_channel, from_signal_dbm,
	to_node_id, to_node_name, to_bssid, to_band, to_channel, to_signal_dbm,
	roam_type, roamed_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.DeviceID, ev.MAC, ev.DisplayName, ev.SSID,
		ev.FromNodeID, ev.FromNodeName, ev.FromBSSID, ev.FromBand, ev.FromChannel, ev.FromSignalDBm,
		ev.ToNodeID, ev.ToNodeName, ev.ToBSSID, ev.ToBand, ev.ToChannel, ev.ToSignalDBm,
		ev.RoamType, formatTime(ts),
	)
	if err != nil {
		return fmt.Errorf("insert wifi_roaming_event: %w", err)
	}
	return nil
}

// ListWiFiRoamingEvents returns recent client roaming transitions ordered newest first.
func (s *Store) ListWiFiRoamingEvents(ctx context.Context, since time.Time, limit int) ([]WiFiRoamingEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, device_id, mac, display_name, ssid,
       from_node_id, from_node_name, from_bssid, from_band, from_channel, from_signal_dbm,
       to_node_id, to_node_name, to_bssid, to_band, to_channel, to_signal_dbm,
       roam_type, roamed_at
FROM wifi_roaming_events
WHERE roamed_at >= ?
ORDER BY roamed_at DESC
LIMIT ?`, formatTime(since.UTC()), limit)
	if err != nil {
		return nil, fmt.Errorf("list wifi_roaming_events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]WiFiRoamingEvent, 0)
	for rows.Next() {
		var ev WiFiRoamingEvent
		var tsStr string
		if err := rows.Scan(
			&ev.ID, &ev.DeviceID, &ev.MAC, &ev.DisplayName, &ev.SSID,
			&ev.FromNodeID, &ev.FromNodeName, &ev.FromBSSID, &ev.FromBand, &ev.FromChannel, &ev.FromSignalDBm,
			&ev.ToNodeID, &ev.ToNodeName, &ev.ToBSSID, &ev.ToBand, &ev.ToChannel, &ev.ToSignalDBm,
			&ev.RoamType, &tsStr,
		); err != nil {
			return nil, err
		}
		ev.RoamedAt = parseTime(tsStr)
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Opportunistically backfill roam_type from hostapd syslogs for any unclassified events.
	for i := range out {
		if out[i].RoamType == "" {
			if detected := s.DetectRoamTypeFromSyslog(ctx, out[i].MAC, out[i].ToNodeID, out[i].RoamedAt); detected != "" {
				out[i].RoamType = detected
				_, _ = s.db.ExecContext(ctx, `UPDATE wifi_roaming_events SET roam_type = ? WHERE id = ?`, detected, out[i].ID)
			}
		}
	}
	return out, nil
}

// PruneWiFiRoamingEvents removes roaming events older than cutoff.
func (s *Store) PruneWiFiRoamingEvents(ctx context.Context, cutoff time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM wifi_roaming_events WHERE roamed_at < ?`, formatTime(cutoff.UTC()))
	return err
}

// SilencedWiFiRecommendation stores a user-silenced Wi-Fi advisor recommendation and its reason.
type SilencedWiFiRecommendation struct {
	RecID      string    `json:"rec_id"`
	Title      string    `json:"title"`
	Category   string    `json:"category"`
	Reason     string    `json:"reason"`
	SilencedAt time.Time `json:"silenced_at"`
}

// SilenceWiFiRecommendation persists a silenced recommendation with an explanation.
func (s *Store) SilenceWiFiRecommendation(ctx context.Context, rec SilencedWiFiRecommendation) error {
	ts := rec.SilencedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO wifi_silenced_recommendations (rec_id, title, category, reason, silenced_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(rec_id) DO UPDATE SET
	title = excluded.title,
	category = excluded.category,
	reason = excluded.reason,
	silenced_at = excluded.silenced_at`,
		rec.RecID, rec.Title, rec.Category, rec.Reason, formatTime(ts),
	)
	if err != nil {
		return fmt.Errorf("silence wifi recommendation: %w", err)
	}
	return nil
}

// UnsilenceWiFiRecommendation restores a previously silenced recommendation.
func (s *Store) UnsilenceWiFiRecommendation(ctx context.Context, recID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM wifi_silenced_recommendations WHERE rec_id = ?`, recID)
	if err != nil {
		return fmt.Errorf("unsilence wifi recommendation: %w", err)
	}
	return nil
}

// ListSilencedWiFiRecommendations returns all silenced recommendations keyed by rec_id.
func (s *Store) ListSilencedWiFiRecommendations(ctx context.Context) (map[string]SilencedWiFiRecommendation, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT rec_id, title, category, reason, silenced_at
FROM wifi_silenced_recommendations
ORDER BY silenced_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list silenced wifi recommendations: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]SilencedWiFiRecommendation)
	for rows.Next() {
		var r SilencedWiFiRecommendation
		var tsStr string
		if err := rows.Scan(&r.RecID, &r.Title, &r.Category, &r.Reason, &tsStr); err != nil {
			return nil, err
		}
		r.SilencedAt = parseTime(tsStr)
		out[r.RecID] = r
	}
	return out, rows.Err()
}

// UpdateSSIDRoamingConfig updates the cached 802.11r/k/v columns on active AP VIFs for a given (node_id, ssid)
// immediately after applying UCI roaming changes over SSH.
func (s *Store) UpdateSSIDRoamingConfig(ctx context.Context, nodeID, ssid, mobilityDomain string, ftOverDS, ftLocal, ieee80211k, ieee80211v bool) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE wireless_vifs
SET roaming_80211r = 1,
    mobility_domain = ?,
    ft_over_ds = ?,
    ft_psk_generate_local = ?,
    ieee80211k = ?,
    ieee80211v = ?
WHERE node_id = ? AND ssid = ? AND disabled = 0 AND LOWER(mode) != 'mesh'`,
		mobilityDomain,
		boolToInt(ftOverDS),
		boolToInt(ftLocal),
		boolToInt(ieee80211k),
		boolToInt(ieee80211v),
		nodeID,
		ssid,
	)
	if err != nil {
		return fmt.Errorf("update ssid roaming config: %w", err)
	}
	return nil
}
