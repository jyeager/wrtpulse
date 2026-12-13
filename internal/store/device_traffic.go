package store

import (
	"context"
	"fmt"
	"time"
)

// DeviceTrafficPoint represents one bucketed RX/TX usage measurement for a logical device.
type DeviceTrafficPoint struct {
	DeviceID string    `json:"device_id,omitempty"`
	Tier     string    `json:"tier,omitempty"`
	BucketTS time.Time `json:"ts"`
	RXBytes  int64     `json:"rx_bytes"`
	TXBytes  int64     `json:"tx_bytes"`
	RXBps    float64   `json:"rx_bps"`
	TXBps    float64   `json:"tx_bps"`
	Source   string    `json:"source"`
}

// DeviceCounterState stores the last observed monotonic counter for wrap/reboot-safe deltas.
type DeviceCounterState struct {
	DeviceID    string
	Source      string
	LastRXBytes uint64
	LastTXBytes uint64
	LastTS      time.Time
}

// GetAllDeviceCounterStates returns all persisted per-device counter states keyed by device_id.
func (s *Store) GetAllDeviceCounterStates(ctx context.Context) (map[string]DeviceCounterState, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT device_id, source, last_rx_bytes, last_tx_bytes, last_ts FROM device_counter_state`)
	if err != nil {
		return nil, fmt.Errorf("query device_counter_state: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]DeviceCounterState)
	for rows.Next() {
		var st DeviceCounterState
		var rx, tx int64
		var tsRaw string
		if err := rows.Scan(&st.DeviceID, &st.Source, &rx, &tx, &tsRaw); err != nil {
			return nil, fmt.Errorf("scan device_counter_state: %w", err)
		}
		if rx > 0 {
			st.LastRXBytes = uint64(rx)
		}
		if tx > 0 {
			st.LastTXBytes = uint64(tx)
		}
		st.LastTS, _ = time.Parse(time.RFC3339, tsRaw)
		out[st.DeviceID] = st
	}
	return out, rows.Err()
}

// UpsertDeviceCounterStates persists updated per-device counter states in one transaction.
func (s *Store) UpsertDeviceCounterStates(ctx context.Context, states []DeviceCounterState) error {
	if len(states) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO device_counter_state (device_id, source, last_rx_bytes, last_tx_bytes, last_ts)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(device_id) DO UPDATE SET
	source = excluded.source,
	last_rx_bytes = excluded.last_rx_bytes,
	last_tx_bytes = excluded.last_tx_bytes,
	last_ts = excluded.last_ts
`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()

	for _, st := range states {
		if _, err := stmt.ExecContext(ctx, st.DeviceID, st.Source, int64(st.LastRXBytes), int64(st.LastTXBytes), st.LastTS.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// InsertDeviceTrafficBatch inserts a batch of per-device usage points in a single transaction.
func (s *Store) InsertDeviceTrafficBatch(ctx context.Context, points []DeviceTrafficPoint) error {
	if len(points) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO device_traffic_metrics (device_id, tier, bucket_ts, rx_bytes, tx_bytes, rx_bps, tx_bps, source)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(device_id, tier, bucket_ts) DO UPDATE SET
	rx_bytes = excluded.rx_bytes,
	tx_bytes = excluded.tx_bytes,
	rx_bps = excluded.rx_bps,
	tx_bps = excluded.tx_bps,
	source = excluded.source
`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()

	for _, p := range points {
		tier := p.Tier
		if tier == "" {
			tier = "raw"
		}
		if _, err := stmt.ExecContext(ctx, p.DeviceID, tier, p.BucketTS.UTC().Format(time.RFC3339), p.RXBytes, p.TXBytes, p.RXBps, p.TXBps, p.Source); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// QueryDeviceTrafficHistory returns chronological per-device usage buckets since the given time.
func (s *Store) QueryDeviceTrafficHistory(ctx context.Context, deviceID, tier string, since time.Time) ([]DeviceTrafficPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT bucket_ts, rx_bytes, tx_bytes, rx_bps, tx_bps, source
FROM device_traffic_metrics
WHERE device_id = ? AND tier = ? AND bucket_ts >= ?
ORDER BY bucket_ts ASC
`, deviceID, tier, since.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, fmt.Errorf("query device_traffic_metrics: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]DeviceTrafficPoint, 0)
	for rows.Next() {
		var p DeviceTrafficPoint
		var tsRaw string
		if err := rows.Scan(&tsRaw, &p.RXBytes, &p.TXBytes, &p.RXBps, &p.TXBps, &p.Source); err != nil {
			return nil, err
		}
		p.DeviceID = deviceID
		p.Tier = tier
		p.BucketTS, _ = time.Parse(time.RFC3339, tsRaw)
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountTrackedUsageDevices returns the number of distinct devices with stored usage metrics.
func (s *Store) CountTrackedUsageDevices(ctx context.Context) int {
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT device_id) FROM device_traffic_metrics`).Scan(&n)
	return n
}

// TopDeviceUsage summarizes total inbound/outbound usage for one logical device over a range.
type TopDeviceUsage struct {
	DeviceID       string  `json:"device_id"`
	DisplayName    string  `json:"display_name"`
	Status         string  `json:"status"`
	Category       string  `json:"category"`
	ConnectionType string  `json:"connection_type"`
	VLANID         int     `json:"vlan_id"`
	RXBytes        int64   `json:"rx_bytes"`
	TXBytes        int64   `json:"tx_bytes"`
	TotalBytes     int64   `json:"total_bytes"`
	PeakRXBps      float64 `json:"peak_rx_bps"`
	PeakTXBps      float64 `json:"peak_tx_bps"`
	Source         string  `json:"source"`
}

// QueryTopDeviceUsage returns the top devices sorted by inbound ("rx") or outbound ("tx") bytes since the given timestamp.
func (s *Store) QueryTopDeviceUsage(ctx context.Context, tier string, since time.Time, direction string, limit int) ([]TopDeviceUsage, error) {
	if limit <= 0 || limit > 50 {
		limit = 8
	}
	orderCol := "SUM(m.rx_bytes)"
	havingClause := "HAVING SUM(m.rx_bytes) > 0"
	if direction == "outbound" || direction == "tx" {
		orderCol = "SUM(m.tx_bytes)"
		havingClause = "HAVING SUM(m.tx_bytes) > 0"
	}

	query := fmt.Sprintf(`
SELECT
	d.id,
	COALESCE(
		NULLIF(d.custom_name, ''),
		(SELECT di.hostname FROM device_interfaces di WHERE di.device_id = d.id AND di.hostname != '' ORDER BY di.last_seen_at DESC LIMIT 1),
		(SELECT di.mac FROM device_interfaces di WHERE di.device_id = d.id ORDER BY di.last_seen_at DESC LIMIT 1),
		d.id
	) AS display_name,
	d.status,
	d.category,
	COALESCE((SELECT di.connection_type FROM device_interfaces di WHERE di.device_id = d.id ORDER BY di.last_seen_at DESC LIMIT 1), '') AS conn_type,
	COALESCE((SELECT di.vlan_id FROM device_interfaces di WHERE di.device_id = d.id AND di.vlan_id > 0 ORDER BY di.last_seen_at DESC LIMIT 1), 0) AS vlan_id,
	SUM(m.rx_bytes) AS rx_sum,
	SUM(m.tx_bytes) AS tx_sum,
	MAX(m.rx_bps) AS peak_rx,
	MAX(m.tx_bps) AS peak_tx,
	MAX(m.source) AS src
FROM device_traffic_metrics m
JOIN devices d ON d.id = m.device_id
WHERE m.tier = ? AND m.bucket_ts >= ?
GROUP BY d.id
%s
ORDER BY %s DESC
LIMIT ?
`, havingClause, orderCol)

	rows, err := s.db.QueryContext(ctx, query, tier, since.UTC().Format(time.RFC3339), limit)
	if err != nil {
		return nil, fmt.Errorf("query top device usage (%s): %w", direction, err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]TopDeviceUsage, 0, limit)
	for rows.Next() {
		var u TopDeviceUsage
		if err := rows.Scan(
			&u.DeviceID, &u.DisplayName, &u.Status, &u.Category,
			&u.ConnectionType, &u.VLANID,
			&u.RXBytes, &u.TXBytes, &u.PeakRXBps, &u.PeakTXBps, &u.Source,
		); err != nil {
			return nil, err
		}
		u.TotalBytes = u.RXBytes + u.TXBytes
		out = append(out, u)
	}
	return out, rows.Err()
}

// CompactAndPruneDeviceTraffic rolls raw -> 5m -> 1h and prunes expired buckets (24h / 7d / 30d).
func (s *Store) CompactAndPruneDeviceTraffic(ctx context.Context, now time.Time) error {
	now = now.UTC()
	// 1. Roll up raw -> 5m buckets for the last 24h.
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO device_traffic_metrics (device_id, tier, bucket_ts, rx_bytes, tx_bytes, rx_bps, tx_bps, source)
SELECT
	device_id,
	'5m',
	strftime('%Y-%m-%dT%H:', bucket_ts) || printf('%02d:00Z', (CAST(strftime('%M', bucket_ts) AS INTEGER) / 5) * 5) AS bts,
	SUM(rx_bytes),
	SUM(tx_bytes),
	AVG(rx_bps),
	AVG(tx_bps),
	MAX(source)
FROM device_traffic_metrics
WHERE tier = 'raw' AND bucket_ts >= ?
GROUP BY device_id, bts
ON CONFLICT(device_id, tier, bucket_ts) DO UPDATE SET
	rx_bytes = excluded.rx_bytes,
	tx_bytes = excluded.tx_bytes,
	rx_bps = excluded.rx_bps,
	tx_bps = excluded.tx_bps,
	source = excluded.source
`, now.Add(-24*time.Hour).Format(time.RFC3339)); err != nil {
		return fmt.Errorf("compact device traffic raw->5m: %w", err)
	}

	// 2. Roll up 5m -> 1h buckets for the last 7d.
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO device_traffic_metrics (device_id, tier, bucket_ts, rx_bytes, tx_bytes, rx_bps, tx_bps, source)
SELECT
	device_id,
	'1h',
	strftime('%Y-%m-%dT%H:00:00Z', bucket_ts) AS bts,
	SUM(rx_bytes),
	SUM(tx_bytes),
	AVG(rx_bps),
	AVG(tx_bps),
	MAX(source)
FROM device_traffic_metrics
WHERE tier = '5m' AND bucket_ts >= ?
GROUP BY device_id, bts
ON CONFLICT(device_id, tier, bucket_ts) DO UPDATE SET
	rx_bytes = excluded.rx_bytes,
	tx_bytes = excluded.tx_bytes,
	rx_bps = excluded.rx_bps,
	tx_bps = excluded.tx_bps,
	source = excluded.source
`, now.Add(-7*24*time.Hour).Format(time.RFC3339)); err != nil {
		return fmt.Errorf("compact device traffic 5m->1h: %w", err)
	}

	// 3. Prune expired tiers (raw > 24h, 5m > 7d, 1h > 30d).
	if _, err := s.db.ExecContext(ctx, `DELETE FROM device_traffic_metrics WHERE tier = 'raw' AND bucket_ts < ?`, now.Add(-24*time.Hour).Format(time.RFC3339)); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM device_traffic_metrics WHERE tier = '5m' AND bucket_ts < ?`, now.Add(-7*24*time.Hour).Format(time.RFC3339)); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM device_traffic_metrics WHERE tier = '1h' AND bucket_ts < ?`, now.Add(-30*24*time.Hour).Format(time.RFC3339)); err != nil {
		return err
	}
	return nil
}
