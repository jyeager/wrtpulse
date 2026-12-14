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

// DefaultLatencyTargets returns the PRD 0003 dual-anycast defaults (1.1.1.1 + 8.8.8.8).
func DefaultLatencyTargets() []LatencyTarget {
	return []LatencyTarget{
		{Target: "1.1.1.1", Label: "Cloudflare DNS", Enabled: true},
		{Target: "8.8.8.8", Label: "Google DNS", Enabled: true},
	}
}

// GetMetricsSettings returns persisted metrics & latency settings or safe defaults.
func (s *Store) GetMetricsSettings(ctx context.Context) (MetricsSettings, error) {
	var (
		cfg         MetricsSettings
		targetsJSON string
		autoGeoIP   int
		updatedAt   string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT poll_interval_sec, latency_targets_json, external_fade_sec, home_lat, home_lon, home_label, auto_update_geoip, geoip_update_days, updated_at
FROM metrics_settings WHERE id = 1`).Scan(
		&cfg.PollIntervalSec, &targetsJSON, &cfg.ExternalFadeSec,
		&cfg.HomeLat, &cfg.HomeLon, &cfg.HomeLabel, &autoGeoIP, &cfg.GeoIPUpdateDays, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return MetricsSettings{
			PollIntervalSec: 10,
			LatencyTargets:  DefaultLatencyTargets(),
			ExternalFadeSec: 120,
			AutoUpdateGeoIP: false,
			GeoIPUpdateDays: 30,
		}, nil
	}
	if err != nil {
		return MetricsSettings{}, fmt.Errorf("get metrics_settings: %w", err)
	}
	if err := json.Unmarshal([]byte(targetsJSON), &cfg.LatencyTargets); err != nil || len(cfg.LatencyTargets) == 0 {
		cfg.LatencyTargets = DefaultLatencyTargets()
	}
	cfg.AutoUpdateGeoIP = autoGeoIP != 0
	if cfg.GeoIPUpdateDays < 1 {
		cfg.GeoIPUpdateDays = 30
	}
	cfg.UpdatedAt = parseTime(updatedAt)
	return cfg, nil
}

// SaveMetricsSettings validates and persists metrics settings.
func (s *Store) SaveMetricsSettings(ctx context.Context, cfg MetricsSettings) (MetricsSettings, error) {
	if cfg.PollIntervalSec < 5 {
		cfg.PollIntervalSec = 5
	}
	if cfg.PollIntervalSec > 300 {
		cfg.PollIntervalSec = 300
	}
	if cfg.ExternalFadeSec < 30 {
		cfg.ExternalFadeSec = 30
	}
	if cfg.ExternalFadeSec > 600 {
		cfg.ExternalFadeSec = 600
	}
	if cfg.GeoIPUpdateDays < 1 {
		cfg.GeoIPUpdateDays = 30
	}
	if cfg.GeoIPUpdateDays > 365 {
		cfg.GeoIPUpdateDays = 365
	}
	cleanTargets := make([]LatencyTarget, 0, len(cfg.LatencyTargets))
	for _, t := range cfg.LatencyTargets {
		target := strings.TrimSpace(t.Target)
		if target == "" {
			continue
		}
		label := strings.TrimSpace(t.Label)
		if label == "" {
			label = target
		}
		cleanTargets = append(cleanTargets, LatencyTarget{
			Target:  target,
			Label:   label,
			Enabled: t.Enabled,
		})
	}
	if len(cleanTargets) == 0 {
		cleanTargets = DefaultLatencyTargets()
	}
	cfg.LatencyTargets = cleanTargets
	targetsJSON, _ := json.Marshal(cleanTargets)
	now := time.Now().UTC()

	_, err := s.db.ExecContext(ctx, `
INSERT INTO metrics_settings (id, poll_interval_sec, latency_targets_json, external_fade_sec, home_lat, home_lon, home_label, auto_update_geoip, geoip_update_days, updated_at)
VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	poll_interval_sec = excluded.poll_interval_sec,
	latency_targets_json = excluded.latency_targets_json,
	external_fade_sec = excluded.external_fade_sec,
	home_lat = excluded.home_lat,
	home_lon = excluded.home_lon,
	home_label = excluded.home_label,
	auto_update_geoip = excluded.auto_update_geoip,
	geoip_update_days = excluded.geoip_update_days,
	updated_at = excluded.updated_at`,
		cfg.PollIntervalSec, string(targetsJSON), cfg.ExternalFadeSec,
		cfg.HomeLat, cfg.HomeLon, strings.TrimSpace(cfg.HomeLabel),
		boolToInt(cfg.AutoUpdateGeoIP), cfg.GeoIPUpdateDays, formatTime(now),
	)
	if err != nil {
		return MetricsSettings{}, fmt.Errorf("save metrics_settings: %w", err)
	}
	cfg.UpdatedAt = now
	return cfg, nil
}

// GetCounterState loads the last saved byte/CPU counter state for (nodeID, ifname).
func (s *Store) GetCounterState(ctx context.Context, nodeID, ifname string) (InterfaceCounterState, bool, error) {
	var (
		st        InterfaceCounterState
		sampledAt string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT node_id, ifname, rx_bytes, tx_bytes, rx_packets, tx_packets, rx_errors, tx_errors, cpu_total, cpu_idle, sampled_at
FROM interface_counter_state WHERE node_id = ? AND ifname = ?`, nodeID, ifname).Scan(
		&st.NodeID, &st.Ifname, &st.RXBytes, &st.TXBytes, &st.RXPackets, &st.TXPackets,
		&st.RXErrors, &st.TXErrors, &st.CPUTotal, &st.CPUIdle, &sampledAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return InterfaceCounterState{}, false, nil
	}
	if err != nil {
		return InterfaceCounterState{}, false, err
	}
	st.SampledAt = parseTime(sampledAt)
	return st, true, nil
}

// SaveCounterState upserts the latest counter baseline for (nodeID, ifname).
func (s *Store) SaveCounterState(ctx context.Context, st InterfaceCounterState) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO interface_counter_state (node_id, ifname, rx_bytes, tx_bytes, rx_packets, tx_packets, rx_errors, tx_errors, cpu_total, cpu_idle, sampled_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(node_id, ifname) DO UPDATE SET
	rx_bytes = excluded.rx_bytes,
	tx_bytes = excluded.tx_bytes,
	rx_packets = excluded.rx_packets,
	tx_packets = excluded.tx_packets,
	rx_errors = excluded.rx_errors,
	tx_errors = excluded.tx_errors,
	cpu_total = excluded.cpu_total,
	cpu_idle = excluded.cpu_idle,
	sampled_at = excluded.sampled_at`,
		st.NodeID, st.Ifname, int64(st.RXBytes), int64(st.TXBytes), int64(st.RXPackets), int64(st.TXPackets),
		int64(st.RXErrors), int64(st.TXErrors), int64(st.CPUTotal), int64(st.CPUIdle), formatTime(st.SampledAt),
	)
	return err
}

// InsertNodeHealth inserts or replaces a node_health_metrics row.
func (s *Store) InsertNodeHealth(ctx context.Context, pt NodeHealthPoint) error {
	if pt.Tier == "" {
		pt.Tier = "raw"
	}
	_, err := s.db.ExecContext(ctx, `
INSERT OR REPLACE INTO node_health_metrics (
	node_id, tier, bucket_ts, load_1m, load_5m, load_15m, cpu_pct,
	mem_used_bytes, mem_total_bytes, uptime_sec, temp_c, clients_wifi, clients_wired
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pt.NodeID, pt.Tier, formatTime(pt.BucketTS), pt.Load1m, pt.Load5m, pt.Load15m, pt.CPUPct,
		int64(pt.MemUsedBytes), int64(pt.MemTotalBytes), pt.UptimeSec, pt.TempC, pt.ClientsWiFi, pt.ClientsWired,
	)
	return err
}

// InsertInterfaceTraffic inserts a batch of interface_traffic_metrics rows in one transaction.
func (s *Store) InsertInterfaceTraffic(ctx context.Context, pts []InterfaceTrafficPoint) error {
	if len(pts) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
INSERT OR REPLACE INTO interface_traffic_metrics (
	node_id, ifname, kind, vlan_id, ssid, tier, bucket_ts,
	rx_bps_avg, tx_bps_avg, rx_bps_max, tx_bps_max, rx_bytes_sum, tx_bytes_sum, rx_errors, tx_errors
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()

	for _, pt := range pts {
		tier := pt.Tier
		if tier == "" {
			tier = "raw"
		}
		if _, err := stmt.ExecContext(ctx,
			pt.NodeID, pt.Ifname, pt.Kind, pt.VLANID, pt.SSID, tier, formatTime(pt.BucketTS),
			pt.RXBpsAvg, pt.TXBpsAvg, pt.RXBpsMax, pt.TXBpsMax, int64(pt.RXBytesSum), int64(pt.TXBytesSum),
			int64(pt.RXErrors), int64(pt.TXErrors),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveWANStatus upserts the latest WAN interface status snapshot.
func (s *Store) SaveWANStatus(ctx context.Context, snap WANStatusSnapshot) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO wan_status_snapshots (node_id, wan_ifname, status, proto, ipv4, ipv6, gateway_ip, uptime_sec, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(node_id, wan_ifname) DO UPDATE SET
	status = excluded.status,
	proto = excluded.proto,
	ipv4 = excluded.ipv4,
	ipv6 = excluded.ipv6,
	gateway_ip = excluded.gateway_ip,
	uptime_sec = excluded.uptime_sec,
	updated_at = excluded.updated_at`,
		snap.NodeID, snap.WANIfname, snap.Status, snap.Proto, snap.IPv4, snap.IPv6, snap.GatewayIP, snap.UptimeSec, formatTime(snap.UpdatedAt),
	)
	return err
}

// ListWANStatus returns all current WAN interface status snapshots.
func (s *Store) ListWANStatus(ctx context.Context) ([]WANStatusSnapshot, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT node_id, wan_ifname, status, proto, ipv4, ipv6, gateway_ip, uptime_sec, updated_at
FROM wan_status_snapshots ORDER BY node_id, wan_ifname`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]WANStatusSnapshot, 0)
	for rows.Next() {
		var w WANStatusSnapshot
		var upd string
		if err := rows.Scan(&w.NodeID, &w.WANIfname, &w.Status, &w.Proto, &w.IPv4, &w.IPv6, &w.GatewayIP, &w.UptimeSec, &upd); err != nil {
			return nil, err
		}
		w.UpdatedAt = parseTime(upd)
		out = append(out, w)
	}
	return out, rows.Err()
}

// InsertWANLatency inserts or replaces a wan_latency_metrics sample.
func (s *Store) InsertWANLatency(ctx context.Context, pt WANLatencyPoint) error {
	if pt.Tier == "" {
		pt.Tier = "raw"
	}
	_, err := s.db.ExecContext(ctx, `
INSERT OR REPLACE INTO wan_latency_metrics (
	target, label, tier, bucket_ts, rtt_avg_ms, rtt_min_ms, rtt_max_ms, jitter_ms, packet_loss_pct, samples
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pt.Target, pt.Label, pt.Tier, formatTime(pt.BucketTS), pt.RTTAvgMS, pt.RTTMinMS, pt.RTTMaxMS, pt.JitterMS, pt.PacketLossPct, pt.Samples,
	)
	return err
}

// QueryNodeHealth returns node_health_metrics for nodeID (or all nodes if nodeID == "")
// in the chosen tier since `since`.
func (s *Store) QueryNodeHealth(ctx context.Context, nodeID, tier string, since time.Time) ([]NodeHealthPoint, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if nodeID != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT node_id, tier, bucket_ts, load_1m, load_5m, load_15m, cpu_pct,
       mem_used_bytes, mem_total_bytes, uptime_sec, temp_c, clients_wifi, clients_wired
FROM node_health_metrics
WHERE node_id = ? AND tier = ? AND bucket_ts >= ?
ORDER BY bucket_ts ASC`, nodeID, tier, formatTime(since))
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT node_id, tier, bucket_ts, load_1m, load_5m, load_15m, cpu_pct,
       mem_used_bytes, mem_total_bytes, uptime_sec, temp_c, clients_wifi, clients_wired
FROM node_health_metrics
WHERE tier = ? AND bucket_ts >= ?
ORDER BY bucket_ts ASC`, tier, formatTime(since))
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]NodeHealthPoint, 0)
	for rows.Next() {
		var p NodeHealthPoint
		var ts string
		var memUsed, memTotal int64
		if err := rows.Scan(&p.NodeID, &p.Tier, &ts, &p.Load1m, &p.Load5m, &p.Load15m, &p.CPUPct, &memUsed, &memTotal, &p.UptimeSec, &p.TempC, &p.ClientsWiFi, &p.ClientsWired); err != nil {
			return nil, err
		}
		p.BucketTS = parseTime(ts)
		p.MemUsedBytes = uint64(memUsed)
		p.MemTotalBytes = uint64(memTotal)
		out = append(out, p)
	}
	return out, rows.Err()
}

// QueryInterfaceTraffic returns interface_traffic_metrics for optional nodeID/kind in tier since `since`.
func (s *Store) QueryInterfaceTraffic(ctx context.Context, nodeID, kind, tier string, since time.Time) ([]InterfaceTrafficPoint, error) {
	query := `
SELECT node_id, ifname, kind, vlan_id, ssid, tier, bucket_ts,
       rx_bps_avg, tx_bps_avg, rx_bps_max, tx_bps_max, rx_bytes_sum, tx_bytes_sum, rx_errors, tx_errors
FROM interface_traffic_metrics
WHERE tier = ? AND bucket_ts >= ?`
	args := []any{tier, formatTime(since)}
	if nodeID != "" {
		query += ` AND node_id = ?`
		args = append(args, nodeID)
	}
	if kind != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY bucket_ts ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]InterfaceTrafficPoint, 0)
	for rows.Next() {
		var p InterfaceTrafficPoint
		var ts string
		var rxSum, txSum, rxErr, txErr int64
		if err := rows.Scan(&p.NodeID, &p.Ifname, &p.Kind, &p.VLANID, &p.SSID, &p.Tier, &ts,
			&p.RXBpsAvg, &p.TXBpsAvg, &p.RXBpsMax, &p.TXBpsMax, &rxSum, &txSum, &rxErr, &txErr); err != nil {
			return nil, err
		}
		p.BucketTS = parseTime(ts)
		p.RXBytesSum = uint64(rxSum)
		p.TXBytesSum = uint64(txSum)
		p.RXErrors = uint64(rxErr)
		p.TXErrors = uint64(txErr)
		out = append(out, p)
	}
	return out, rows.Err()
}

// QueryWANLatency returns wan_latency_metrics in tier since `since`.
func (s *Store) QueryWANLatency(ctx context.Context, tier string, since time.Time) ([]WANLatencyPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT target, label, tier, bucket_ts, rtt_avg_ms, rtt_min_ms, rtt_max_ms, jitter_ms, packet_loss_pct, samples
FROM wan_latency_metrics
WHERE tier = ? AND bucket_ts >= ?
ORDER BY bucket_ts ASC`, tier, formatTime(since))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]WANLatencyPoint, 0)
	for rows.Next() {
		var p WANLatencyPoint
		var ts string
		if err := rows.Scan(&p.Target, &p.Label, &p.Tier, &ts, &p.RTTAvgMS, &p.RTTMinMS, &p.RTTMaxMS, &p.JitterMS, &p.PacketLossPct, &p.Samples); err != nil {
			return nil, err
		}
		p.BucketTS = parseTime(ts)
		out = append(out, p)
	}
	return out, rows.Err()
}

// CompactAndPruneMetrics rolls up raw -> 5m -> 1h tiers and enforces PRD 0003 retention
// windows: raw 24h, 5m 7d, 1h 30d.
func (s *Store) CompactAndPruneMetrics(ctx context.Context, now time.Time) error {
	now = now.UTC()
	// Roll up raw -> 5m (last 2 hours)
	rawWindow := now.Add(-2 * time.Hour)
	if err := s.rollupNodeHealth(ctx, "raw", "5m", 5*time.Minute, rawWindow); err != nil {
		return err
	}
	if err := s.rollupInterfaceTraffic(ctx, "raw", "5m", 5*time.Minute, rawWindow); err != nil {
		return err
	}
	if err := s.rollupWANLatency(ctx, "raw", "5m", 5*time.Minute, rawWindow); err != nil {
		return err
	}

	// Roll up 5m -> 1h (last 6 hours)
	medWindow := now.Add(-6 * time.Hour)
	if err := s.rollupNodeHealth(ctx, "5m", "1h", time.Hour, medWindow); err != nil {
		return err
	}
	if err := s.rollupInterfaceTraffic(ctx, "5m", "1h", time.Hour, medWindow); err != nil {
		return err
	}
	if err := s.rollupWANLatency(ctx, "5m", "1h", time.Hour, medWindow); err != nil {
		return err
	}

	// Prune expired rows per retention tier.
	cutoffs := map[string]time.Time{
		"raw": now.Add(-24 * time.Hour),
		"5m":  now.Add(-7 * 24 * time.Hour),
		"1h":  now.Add(-30 * 24 * time.Hour),
	}
	for tier, cutoff := range cutoffs {
		cStr := formatTime(cutoff)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM node_health_metrics WHERE tier = ? AND bucket_ts < ?`, tier, cStr)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM interface_traffic_metrics WHERE tier = ? AND bucket_ts < ?`, tier, cStr)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM wan_latency_metrics WHERE tier = ? AND bucket_ts < ?`, tier, cStr)
	}
	return nil
}

func (s *Store) rollupNodeHealth(ctx context.Context, srcTier, dstTier string, step time.Duration, since time.Time) error {
	pts, err := s.QueryNodeHealth(ctx, "", srcTier, since)
	if err != nil || len(pts) == 0 {
		return err
	}
	type acc struct {
		p     NodeHealthPoint
		count int
	}
	buckets := map[string]*acc{}
	for _, p := range pts {
		bTS := p.BucketTS.Truncate(step)
		key := p.NodeID + "|" + formatTime(bTS)
		a, ok := buckets[key]
		if !ok {
			a = &acc{p: NodeHealthPoint{NodeID: p.NodeID, Tier: dstTier, BucketTS: bTS}}
			buckets[key] = a
		}
		a.p.Load1m += p.Load1m
		a.p.Load5m += p.Load5m
		a.p.Load15m += p.Load15m
		a.p.CPUPct += p.CPUPct
		a.p.MemUsedBytes += p.MemUsedBytes
		a.p.MemTotalBytes = p.MemTotalBytes
		if p.UptimeSec > a.p.UptimeSec {
			a.p.UptimeSec = p.UptimeSec
		}
		if p.TempC > a.p.TempC {
			a.p.TempC = p.TempC
		}
		a.p.ClientsWiFi += p.ClientsWiFi
		a.p.ClientsWired += p.ClientsWired
		a.count++
	}
	for _, a := range buckets {
		n := float64(a.count)
		a.p.Load1m /= n
		a.p.Load5m /= n
		a.p.Load15m /= n
		a.p.CPUPct /= n
		a.p.MemUsedBytes /= uint64(a.count)
		a.p.ClientsWiFi /= a.count
		a.p.ClientsWired /= a.count
		if err := s.InsertNodeHealth(ctx, a.p); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) rollupInterfaceTraffic(ctx context.Context, srcTier, dstTier string, step time.Duration, since time.Time) error {
	pts, err := s.QueryInterfaceTraffic(ctx, "", "", srcTier, since)
	if err != nil || len(pts) == 0 {
		return err
	}
	type acc struct {
		p     InterfaceTrafficPoint
		count int
	}
	buckets := map[string]*acc{}
	for _, p := range pts {
		bTS := p.BucketTS.Truncate(step)
		key := p.NodeID + "|" + p.Ifname + "|" + formatTime(bTS)
		a, ok := buckets[key]
		if !ok {
			a = &acc{p: InterfaceTrafficPoint{
				NodeID: p.NodeID, Ifname: p.Ifname, Kind: p.Kind, VLANID: p.VLANID, SSID: p.SSID, Tier: dstTier, BucketTS: bTS,
			}}
			buckets[key] = a
		}
		a.p.RXBpsAvg += p.RXBpsAvg
		a.p.TXBpsAvg += p.TXBpsAvg
		if p.RXBpsMax > a.p.RXBpsMax {
			a.p.RXBpsMax = p.RXBpsMax
		}
		if p.TXBpsMax > a.p.TXBpsMax {
			a.p.TXBpsMax = p.TXBpsMax
		}
		a.p.RXBytesSum += p.RXBytesSum
		a.p.TXBytesSum += p.TXBytesSum
		a.p.RXErrors += p.RXErrors
		a.p.TXErrors += p.TXErrors
		a.count++
	}
	batch := make([]InterfaceTrafficPoint, 0, len(buckets))
	for _, a := range buckets {
		n := float64(a.count)
		a.p.RXBpsAvg /= n
		a.p.TXBpsAvg /= n
		batch = append(batch, a.p)
	}
	return s.InsertInterfaceTraffic(ctx, batch)
}

func (s *Store) rollupWANLatency(ctx context.Context, srcTier, dstTier string, step time.Duration, since time.Time) error {
	pts, err := s.QueryWANLatency(ctx, srcTier, since)
	if err != nil || len(pts) == 0 {
		return err
	}
	type acc struct {
		p     WANLatencyPoint
		count int
	}
	buckets := map[string]*acc{}
	for _, p := range pts {
		bTS := p.BucketTS.Truncate(step)
		key := p.Target + "|" + formatTime(bTS)
		a, ok := buckets[key]
		if !ok {
			a = &acc{p: WANLatencyPoint{
				Target: p.Target, Label: p.Label, Tier: dstTier, BucketTS: bTS, RTTMinMS: p.RTTMinMS,
			}}
			buckets[key] = a
		}
		a.p.RTTAvgMS += p.RTTAvgMS
		if p.RTTMinMS > 0 && (a.p.RTTMinMS == 0 || p.RTTMinMS < a.p.RTTMinMS) {
			a.p.RTTMinMS = p.RTTMinMS
		}
		if p.RTTMaxMS > a.p.RTTMaxMS {
			a.p.RTTMaxMS = p.RTTMaxMS
		}
		a.p.JitterMS += p.JitterMS
		a.p.PacketLossPct += p.PacketLossPct
		a.p.Samples += p.Samples
		a.count++
	}
	for _, a := range buckets {
		n := float64(a.count)
		a.p.RTTAvgMS /= n
		a.p.JitterMS /= n
		a.p.PacketLossPct /= n
		if err := s.InsertWANLatency(ctx, a.p); err != nil {
			return err
		}
	}
	return nil
}
