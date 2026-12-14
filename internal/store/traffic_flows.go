package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// TrafficFlowBucket represents an accumulated 5m or 1h flow record for traffic analysis.
type TrafficFlowBucket struct {
	Tier           string
	BucketTS       time.Time
	DeviceID       string
	VLANID         int
	SSID           string
	ConnectionType string
	NodeID         string
	DstIP          string
	DstHost        string
	ASNOrg         string
	CountryCode    string
	CountryName    string
	Proto          string
	DstPort        int
	AppLabel       string
	RXBytes        int64
	TXBytes        int64
}

// TrafficAnalysisQuery defines time window, primary breakdown dimension, direction, and cross-filters.
type TrafficAnalysisQuery struct {
	Tier           string // "5m" or "1h"
	Start          time.Time
	End            time.Time
	GroupBy        string // device | destination | asn | vlan | app | country | network
	Direction      string // total | inbound | outbound
	DeviceID       string
	DstIP          string
	ASNOrg         string
	VLANID         int // > 0 filters to specific VLAN
	AppLabel       string
	CountryCode    string
	SSID           string
	ConnectionType string
	Proto          string
	DstPort        int
	Search         string
	Limit          int
}

// TrafficTimelinePoint is one filtered time bucket for the Traffic Analysis timeline chart.
type TrafficTimelinePoint struct {
	TS      time.Time `json:"ts"`
	RXBytes int64     `json:"rx_bytes"`
	TXBytes int64     `json:"tx_bytes"`
	RXBps   float64   `json:"rx_bps"`
	TXBps   float64   `json:"tx_bps"`
}

// TrafficBreakdownItem is one ranked row in a traffic breakdown (or nested drill-down).
type TrafficBreakdownItem struct {
	Key            string  `json:"key"`
	Label          string  `json:"label"`
	Sublabel       string  `json:"sublabel,omitempty"`
	DeviceID       string  `json:"device_id,omitempty"`
	VLANID         int     `json:"vlan_id,omitempty"`
	CountryCode    string  `json:"country_code,omitempty"`
	ConnectionType string  `json:"connection_type,omitempty"`
	RXBytes        int64   `json:"rx_bytes"`
	TXBytes        int64   `json:"tx_bytes"`
	TotalBytes     int64   `json:"total_bytes"`
	SharePct       float64 `json:"share_pct"`
	FlowCount      int     `json:"flow_count"`
}

// TrafficAnalysisResult is returned by GET /api/v1/traffic/analysis.
type TrafficAnalysisResult struct {
	Start         time.Time              `json:"start"`
	End           time.Time              `json:"end"`
	Tier          string                 `json:"tier"`
	GroupBy       string                 `json:"group_by"`
	Direction     string                 `json:"direction"`
	TotalRXBytes  int64                  `json:"total_rx_bytes"`
	TotalTXBytes  int64                  `json:"total_tx_bytes"`
	TotalBytes    int64                  `json:"total_bytes"`
	FlowCount     int                    `json:"flow_count"`
	Timeline      []TrafficTimelinePoint `json:"timeline"`
	Breakdown     []TrafficBreakdownItem `json:"breakdown"`
}

// UpsertTrafficFlowBatch accumulates a batch of flow byte deltas into traffic_flow_metrics.
func (s *Store) UpsertTrafficFlowBatch(ctx context.Context, flows []TrafficFlowBucket) error {
	if len(flows) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO traffic_flow_metrics (
	tier, bucket_ts, device_id, vlan_id, ssid, connection_type, node_id,
	dst_ip, dst_host, asn_org, country_code, country_name,
	proto, dst_port, app_label, rx_bytes, tx_bytes
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(tier, bucket_ts, device_id, dst_ip, proto, dst_port) DO UPDATE SET
	vlan_id = CASE WHEN excluded.vlan_id > 0 THEN excluded.vlan_id ELSE traffic_flow_metrics.vlan_id END,
	ssid = CASE WHEN excluded.ssid != '' THEN excluded.ssid ELSE traffic_flow_metrics.ssid END,
	connection_type = CASE WHEN excluded.connection_type != '' THEN excluded.connection_type ELSE traffic_flow_metrics.connection_type END,
	node_id = CASE WHEN excluded.node_id != '' THEN excluded.node_id ELSE traffic_flow_metrics.node_id END,
	dst_host = CASE WHEN excluded.dst_host != '' THEN excluded.dst_host ELSE traffic_flow_metrics.dst_host END,
	asn_org = CASE WHEN excluded.asn_org != '' THEN excluded.asn_org ELSE traffic_flow_metrics.asn_org END,
	country_code = CASE WHEN excluded.country_code != '' THEN excluded.country_code ELSE traffic_flow_metrics.country_code END,
	country_name = CASE WHEN excluded.country_name != '' THEN excluded.country_name ELSE traffic_flow_metrics.country_name END,
	app_label = CASE WHEN excluded.app_label != '' THEN excluded.app_label ELSE traffic_flow_metrics.app_label END,
	rx_bytes = traffic_flow_metrics.rx_bytes + excluded.rx_bytes,
	tx_bytes = traffic_flow_metrics.tx_bytes + excluded.tx_bytes
`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()

	for _, f := range flows {
		tier := f.Tier
		if tier == "" {
			tier = "5m"
		}
		if _, err := stmt.ExecContext(
			ctx,
			tier,
			f.BucketTS.UTC().Format(time.RFC3339),
			f.DeviceID,
			f.VLANID,
			f.SSID,
			f.ConnectionType,
			f.NodeID,
			f.DstIP,
			f.DstHost,
			f.ASNOrg,
			f.CountryCode,
			f.CountryName,
			f.Proto,
			f.DstPort,
			f.AppLabel,
			f.RXBytes,
			f.TXBytes,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CompactAndPruneTrafficFlows rolls 5m -> 1h and prunes expired flow buckets (5m > 48h, 1h > 30d).
func (s *Store) CompactAndPruneTrafficFlows(ctx context.Context, now time.Time) error {
	now = now.UTC()
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO traffic_flow_metrics (
	tier, bucket_ts, device_id, vlan_id, ssid, connection_type, node_id,
	dst_ip, dst_host, asn_org, country_code, country_name,
	proto, dst_port, app_label, rx_bytes, tx_bytes
)
SELECT
	'1h',
	strftime('%Y-%m-%dT%H:00:00Z', bucket_ts) AS bts,
	device_id,
	MAX(vlan_id),
	MAX(ssid),
	MAX(connection_type),
	MAX(node_id),
	dst_ip,
	MAX(dst_host),
	MAX(asn_org),
	MAX(country_code),
	MAX(country_name),
	proto,
	dst_port,
	MAX(app_label),
	SUM(rx_bytes),
	SUM(tx_bytes)
FROM traffic_flow_metrics
WHERE tier = '5m' AND bucket_ts >= ?
GROUP BY bts, device_id, dst_ip, proto, dst_port
ON CONFLICT(tier, bucket_ts, device_id, dst_ip, proto, dst_port) DO UPDATE SET
	rx_bytes = excluded.rx_bytes,
	tx_bytes = excluded.tx_bytes,
	asn_org = CASE WHEN excluded.asn_org != '' THEN excluded.asn_org ELSE traffic_flow_metrics.asn_org END,
	country_code = CASE WHEN excluded.country_code != '' THEN excluded.country_code ELSE traffic_flow_metrics.country_code END,
	country_name = CASE WHEN excluded.country_name != '' THEN excluded.country_name ELSE traffic_flow_metrics.country_name END
`, now.Add(-48*time.Hour).Format(time.RFC3339)); err != nil {
		return fmt.Errorf("compact traffic_flow_metrics 5m->1h: %w", err)
	}

	if _, err := s.db.ExecContext(ctx, `DELETE FROM traffic_flow_metrics WHERE tier = '5m' AND bucket_ts < ?`, now.Add(-48*time.Hour).Format(time.RFC3339)); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM traffic_flow_metrics WHERE tier = '1h' AND bucket_ts < ?`, now.Add(-30*24*time.Hour).Format(time.RFC3339)); err != nil {
		return err
	}
	return nil
}

// QueryTrafficAnalysis executes a multi-dimensional filtered traffic analysis query returning
// both the filtered timeline series and ranked breakdown for q.GroupBy.
func (s *Store) QueryTrafficAnalysis(ctx context.Context, q TrafficAnalysisQuery) (TrafficAnalysisResult, error) {
	if q.Tier != "5m" && q.Tier != "1h" {
		q.Tier = "5m"
	}
	if q.GroupBy == "" {
		q.GroupBy = "device"
	}
	if q.Direction == "" {
		q.Direction = "total"
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 25
	}

	where := []string{"f.tier = ?", "f.bucket_ts >= ?", "f.bucket_ts <= ?"}
	args := []any{q.Tier, q.Start.UTC().Format(time.RFC3339), q.End.UTC().Format(time.RFC3339)}

	if q.DeviceID != "" {
		where = append(where, "f.device_id = ?")
		args = append(args, q.DeviceID)
	}
	if q.DstIP != "" {
		where = append(where, "f.dst_ip = ?")
		args = append(args, q.DstIP)
	}
	if q.ASNOrg != "" {
		if q.ASNOrg == "Unknown" {
			where = append(where, "f.asn_org = ''")
		} else {
			where = append(where, "f.asn_org = ?")
			args = append(args, q.ASNOrg)
		}
	}
	if q.VLANID > 0 {
		where = append(where, "f.vlan_id = ?")
		args = append(args, q.VLANID)
	}
	if q.AppLabel != "" {
		where = append(where, "f.app_label = ?")
		args = append(args, q.AppLabel)
	}
	if q.CountryCode != "" {
		if q.CountryCode == "XX" {
			where = append(where, "f.country_code = ''")
		} else {
			where = append(where, "f.country_code = ?")
			args = append(args, strings.ToUpper(q.CountryCode))
		}
	}
	if q.SSID != "" {
		if q.SSID == "__wired__" {
			where = append(where, "f.ssid = ''")
		} else {
			where = append(where, "f.ssid = ?")
			args = append(args, q.SSID)
		}
	}
	if q.ConnectionType != "" {
		where = append(where, "f.connection_type = ?")
		args = append(args, q.ConnectionType)
	}
	if q.Proto != "" {
		where = append(where, "UPPER(f.proto) = ?")
		args = append(args, strings.ToUpper(q.Proto))
	}
	if q.DstPort > 0 {
		where = append(where, "f.dst_port = ?")
		args = append(args, q.DstPort)
	}
	if sTrim := strings.TrimSpace(q.Search); sTrim != "" {
		pat := "%" + strings.ToLower(sTrim) + "%"
		where = append(where, `(
			LOWER(f.dst_ip) LIKE ? OR LOWER(f.dst_host) LIKE ? OR LOWER(f.asn_org) LIKE ? OR
			LOWER(f.country_name) LIKE ? OR LOWER(f.app_label) LIKE ? OR LOWER(f.ssid) LIKE ? OR
			LOWER(COALESCE(d.custom_name, '')) LIKE ?
		)`)
		args = append(args, pat, pat, pat, pat, pat, pat, pat)
	}

	whereSQL := strings.Join(where, " AND ")
	bucketSec := 300.0
	if q.Tier == "1h" {
		bucketSec = 3600.0
	}

	// 1. Timeline series + overall filtered totals.
	tlSQL := fmt.Sprintf(`
SELECT f.bucket_ts, SUM(f.rx_bytes), SUM(f.tx_bytes), COUNT(*)
FROM traffic_flow_metrics f
LEFT JOIN devices d ON d.id = f.device_id
WHERE %s
GROUP BY f.bucket_ts
ORDER BY f.bucket_ts ASC
`, whereSQL)

	tlRows, err := s.db.QueryContext(ctx, tlSQL, args...)
	if err != nil {
		return TrafficAnalysisResult{}, fmt.Errorf("query traffic timeline: %w", err)
	}
	defer func() { _ = tlRows.Close() }()

	res := TrafficAnalysisResult{
		Start:     q.Start.UTC(),
		End:       q.End.UTC(),
		Tier:      q.Tier,
		GroupBy:   q.GroupBy,
		Direction: q.Direction,
		Timeline:  make([]TrafficTimelinePoint, 0),
		Breakdown: make([]TrafficBreakdownItem, 0),
	}
	for tlRows.Next() {
		var tsRaw string
		var rx, tx int64
		var cnt int
		if err := tlRows.Scan(&tsRaw, &rx, &tx, &cnt); err != nil {
			return res, err
		}
		t, _ := time.Parse(time.RFC3339, tsRaw)
		res.Timeline = append(res.Timeline, TrafficTimelinePoint{
			TS:      t,
			RXBytes: rx,
			TXBytes: tx,
			RXBps:   float64(rx*8) / bucketSec,
			TXBps:   float64(tx*8) / bucketSec,
		})
		res.TotalRXBytes += rx
		res.TotalTXBytes += tx
		res.FlowCount += cnt
	}
	if err := tlRows.Err(); err != nil {
		return res, err
	}
	res.TotalBytes = res.TotalRXBytes + res.TotalTXBytes

	// 2. Breakdown query for selected GroupBy dimension.
	orderExpr := "SUM(f.rx_bytes + f.tx_bytes)"
	denom := float64(res.TotalBytes)
	switch q.Direction {
	case "inbound":
		orderExpr = "SUM(f.rx_bytes)"
		denom = float64(res.TotalRXBytes)
	case "outbound":
		orderExpr = "SUM(f.tx_bytes)"
		denom = float64(res.TotalTXBytes)
	}

	var keyExpr, labelExpr, sublabelExpr, devIDExpr, vlanExpr, ccExpr, connExpr, groupExpr string
	switch q.GroupBy {
	case "destination":
		keyExpr = "f.dst_ip"
		labelExpr = "CASE WHEN MAX(f.dst_host) != '' THEN MAX(f.dst_host) ELSE f.dst_ip END"
		sublabelExpr = "CASE WHEN MAX(f.asn_org) != '' THEN f.dst_ip || ' · ' || MAX(f.asn_org) ELSE f.dst_ip END"
		devIDExpr = "''"
		vlanExpr = "0"
		ccExpr = "MAX(f.country_code)"
		connExpr = "''"
		groupExpr = "f.dst_ip"
	case "asn":
		keyExpr = "CASE WHEN f.asn_org != '' THEN f.asn_org ELSE 'Unknown' END"
		labelExpr = "CASE WHEN f.asn_org != '' THEN f.asn_org ELSE 'Unknown Organization' END"
		sublabelExpr = "MAX(f.country_name)"
		devIDExpr = "''"
		vlanExpr = "0"
		ccExpr = "MAX(f.country_code)"
		connExpr = "''"
		groupExpr = "f.asn_org"
	case "vlan":
		keyExpr = "CAST(f.vlan_id AS TEXT)"
		labelExpr = "CASE WHEN f.vlan_id > 0 THEN 'VLAN ' || CAST(f.vlan_id AS TEXT) ELSE 'Unassigned VLAN' END"
		sublabelExpr = "COALESCE((SELECT v.name FROM vlans v WHERE v.vlan_id = f.vlan_id LIMIT 1), '')"
		devIDExpr = "''"
		vlanExpr = "f.vlan_id"
		ccExpr = "''"
		connExpr = "''"
		groupExpr = "f.vlan_id"
	case "app":
		keyExpr = "CASE WHEN f.app_label != '' THEN f.app_label ELSE UPPER(f.proto) || '/' || CAST(f.dst_port AS TEXT) END"
		labelExpr = "CASE WHEN f.app_label != '' THEN f.app_label ELSE UPPER(f.proto) || '/' || CAST(f.dst_port AS TEXT) END"
		sublabelExpr = "UPPER(f.proto) || ' port ' || CAST(f.dst_port AS TEXT)"
		devIDExpr = "''"
		vlanExpr = "0"
		ccExpr = "''"
		connExpr = "''"
		groupExpr = "keyExpr"
	case "country":
		keyExpr = "CASE WHEN f.country_code != '' THEN f.country_code ELSE 'XX' END"
		labelExpr = "CASE WHEN MAX(f.country_name) != '' THEN MAX(f.country_name) WHEN f.country_code != '' THEN f.country_code ELSE 'Unknown / Local' END"
		sublabelExpr = "f.country_code"
		devIDExpr = "''"
		vlanExpr = "0"
		ccExpr = "f.country_code"
		connExpr = "''"
		groupExpr = "f.country_code"
	case "network":
		keyExpr = "CASE WHEN f.ssid != '' THEN f.ssid ELSE '__wired__' END"
		labelExpr = "CASE WHEN f.ssid != '' THEN 'Wi-Fi: ' || f.ssid ELSE 'Wired LAN' END"
		sublabelExpr = "CASE WHEN f.ssid != '' THEN 'Wireless SSID' ELSE 'Ethernet / Wired' END"
		devIDExpr = "''"
		vlanExpr = "0"
		ccExpr = "''"
		connExpr = "CASE WHEN f.ssid != '' THEN 'wireless' ELSE 'wired' END"
		groupExpr = "f.ssid"
	case "device":
		fallthrough
	default:
		keyExpr = "f.device_id"
		labelExpr = `COALESCE(
			NULLIF(d.custom_name, ''),
			(SELECT di.hostname FROM device_interfaces di WHERE di.device_id = f.device_id AND di.hostname != '' ORDER BY di.last_seen_at DESC LIMIT 1),
			(SELECT di.mac FROM device_interfaces di WHERE di.device_id = f.device_id ORDER BY di.last_seen_at DESC LIMIT 1),
			NULLIF(f.device_id, ''),
			'Unknown Device'
		)`
		sublabelExpr = "CASE WHEN MAX(f.ssid) != '' THEN 'Wi-Fi · ' || MAX(f.ssid) WHEN MAX(f.connection_type) = 'wired' THEN 'Wired' ELSE '' END"
		devIDExpr = "f.device_id"
		vlanExpr = "MAX(f.vlan_id)"
		ccExpr = "''"
		connExpr = "MAX(f.connection_type)"
		groupExpr = "f.device_id"
	}

	if groupExpr == "keyExpr" {
		groupExpr = keyExpr
	}

	bdSQL := fmt.Sprintf(`
SELECT
	%s AS grp_key,
	%s AS grp_label,
	%s AS grp_sublabel,
	%s AS dev_id,
	%s AS vid,
	%s AS cc,
	%s AS conn_type,
	SUM(f.rx_bytes) AS rx_sum,
	SUM(f.tx_bytes) AS tx_sum,
	COUNT(*) AS flow_cnt
FROM traffic_flow_metrics f
LEFT JOIN devices d ON d.id = f.device_id
WHERE %s
GROUP BY %s
ORDER BY %s DESC
LIMIT ?
`, keyExpr, labelExpr, sublabelExpr, devIDExpr, vlanExpr, ccExpr, connExpr, whereSQL, groupExpr, orderExpr)

	bdArgs := append(append([]any{}, args...), q.Limit)
	bdRows, err := s.db.QueryContext(ctx, bdSQL, bdArgs...)
	if err != nil {
		return res, fmt.Errorf("query traffic breakdown (%s): %w", q.GroupBy, err)
	}
	defer func() { _ = bdRows.Close() }()

	for bdRows.Next() {
		var item TrafficBreakdownItem
		if err := bdRows.Scan(
			&item.Key, &item.Label, &item.Sublabel,
			&item.DeviceID, &item.VLANID, &item.CountryCode, &item.ConnectionType,
			&item.RXBytes, &item.TXBytes, &item.FlowCount,
		); err != nil {
			return res, err
		}
		item.TotalBytes = item.RXBytes + item.TXBytes
		metricVal := float64(item.TotalBytes)
		if q.Direction == "inbound" {
			metricVal = float64(item.RXBytes)
		} else if q.Direction == "outbound" {
			metricVal = float64(item.TXBytes)
		}
		if denom > 0 {
			item.SharePct = (metricVal / denom) * 100
		}
		res.Breakdown = append(res.Breakdown, item)
	}
	return res, bdRows.Err()
}
