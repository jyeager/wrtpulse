package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DNSQueryRecord represents one parsed DNS query from dnsmasq syslog output.
type DNSQueryRecord struct {
	ID         int64     `json:"id"`
	QueriedAt  time.Time `json:"queried_at"`
	NodeID     string    `json:"node_id,omitempty"`
	NodeName   string    `json:"node_name,omitempty"`
	ClientIP   string    `json:"client_ip"`
	DeviceID   string    `json:"device_id,omitempty"`
	DeviceName string    `json:"device_name,omitempty"`
	Domain     string    `json:"domain"`
	QueryType  string    `json:"query_type"`
	Action     string    `json:"action"` // "forwarded", "cached", "blocked", "nxdomain", "local", "unknown"
	Upstream   string    `json:"upstream,omitempty"`
	Answer     string    `json:"answer,omitempty"`
}

// DNSQueryFilter filters DNS analytics & query log results.
type DNSQueryFilter struct {
	Since     time.Time
	Until     time.Time
	Search    string
	Domain    string
	ClientIP  string
	DeviceID  string
	QueryType string
	Action    string
	Limit     int
}

// DNSTimeBucket is one time-series bar/point of DNS query traffic.
type DNSTimeBucket struct {
	BucketTS  string `json:"bucket_ts"`
	Total     int64  `json:"total"`
	Forwarded int64  `json:"forwarded"`
	Cached    int64  `json:"cached"`
	Blocked   int64  `json:"blocked"`
	NXDomain  int64  `json:"nxdomain"`
}

// DNSDomainStat summarizes queries for one domain.
type DNSDomainStat struct {
	Domain        string `json:"domain"`
	Count         int64  `json:"count"`
	UniqueClients int64  `json:"unique_clients"`
	CachedCount   int64  `json:"cached_count"`
	BlockedCount  int64  `json:"blocked_count"`
	NXDomainCount int64  `json:"nxdomain_count"`
}

// DNSClientStat summarizes queries for one client IP / device.
type DNSClientStat struct {
	ClientIP      string `json:"client_ip"`
	DeviceID      string `json:"device_id,omitempty"`
	DeviceName    string `json:"device_name,omitempty"`
	Count         int64  `json:"count"`
	UniqueDomains int64  `json:"unique_domains"`
	BlockedCount  int64  `json:"blocked_count"`
}

// DNSKeyCount is a generic breakdown row (query type or upstream resolver).
type DNSKeyCount struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

// DNSAnalyticsSummary holds top-level KPIs for the filtered DNS time window.
type DNSAnalyticsSummary struct {
	TotalQueries  int64   `json:"total_queries"`
	UniqueDomains int64   `json:"unique_domains"`
	UniqueClients int64   `json:"unique_clients"`
	CachedCount   int64   `json:"cached_count"`
	ForwardedCount int64  `json:"forwarded_count"`
	BlockedCount  int64   `json:"blocked_count"`
	NXDomainCount int64   `json:"nxdomain_count"`
	LocalCount    int64   `json:"local_count"`
	CacheHitPct   float64 `json:"cache_hit_pct"`
	BlockedPct    float64 `json:"blocked_pct"`
}

// DNSAnalyticsResult is returned by QueryDNSAnalytics.
type DNSAnalyticsResult struct {
	Summary       DNSAnalyticsSummary `json:"summary"`
	Series        []DNSTimeBucket     `json:"series"`
	TopDomains    []DNSDomainStat     `json:"top_domains"`
	TopBlocked    []DNSDomainStat     `json:"top_blocked"`
	TopClients    []DNSClientStat     `json:"top_clients"`
	QueryTypes    []DNSKeyCount       `json:"query_types"`
	Upstreams     []DNSKeyCount       `json:"upstreams"`
	RecentQueries []DNSQueryRecord    `json:"recent_queries"`
}

// InsertDNSQuery inserts a parsed DNS query and returns its row ID.
func (s *Store) InsertDNSQuery(ctx context.Context, q DNSQueryRecord) (int64, error) {
	ts := q.QueriedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	if q.Action == "" {
		q.Action = "unknown"
	}
	if q.QueryType == "" {
		q.QueryType = "A"
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO dns_queries (
	queried_at, node_id, node_name, client_ip, device_id, device_name,
	domain, query_type, action, upstream, answer
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		formatTime(ts), q.NodeID, q.NodeName, q.ClientIP, q.DeviceID, q.DeviceName,
		strings.ToLower(strings.TrimSpace(q.Domain)), strings.ToUpper(strings.TrimSpace(q.QueryType)),
		q.Action, q.Upstream, q.Answer,
	)
	if err != nil {
		return 0, fmt.Errorf("insert dns_query: %w", err)
	}
	id, _ := res.LastInsertId()
	return id, nil
}

// UpdateDNSQueryOutcome enriches a recently inserted DNS query with its dnsmasq outcome (cached/forwarded/blocked/nxdomain/local),
// upstream resolver, and answer.
func (s *Store) UpdateDNSQueryOutcome(ctx context.Context, id int64, action, upstream, answer string) error {
	if id <= 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE dns_queries
SET action = CASE WHEN ? != '' THEN ? ELSE action END,
    upstream = CASE WHEN ? != '' THEN ? ELSE upstream END,
    answer = CASE WHEN ? != '' THEN ? ELSE answer END
WHERE id = ?`,
		action, action,
		upstream, upstream,
		answer, answer,
		id,
	)
	return err
}

// PruneDNSQueries deletes DNS query records older than cutoff.
func (s *Store) PruneDNSQueries(ctx context.Context, cutoff time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM dns_queries WHERE queried_at < ?`, formatTime(cutoff.UTC()))
	return err
}

func buildDNSWhere(f DNSQueryFilter) (string, []any) {
	conds := []string{"1=1"}
	args := make([]any, 0, 8)
	if !f.Since.IsZero() {
		conds = append(conds, "queried_at >= ?")
		args = append(args, formatTime(f.Since.UTC()))
	}
	if !f.Until.IsZero() {
		conds = append(conds, "queried_at <= ?")
		args = append(args, formatTime(f.Until.UTC()))
	}
	if dom := strings.ToLower(strings.TrimSpace(f.Domain)); dom != "" {
		conds = append(conds, "domain = ?")
		args = append(args, dom)
	}
	if cip := strings.TrimSpace(f.ClientIP); cip != "" {
		conds = append(conds, "client_ip = ?")
		args = append(args, cip)
	}
	if did := strings.TrimSpace(f.DeviceID); did != "" {
		conds = append(conds, "device_id = ?")
		args = append(args, did)
	}
	if qt := strings.ToUpper(strings.TrimSpace(f.QueryType)); qt != "" {
		conds = append(conds, "query_type = ?")
		args = append(args, qt)
	}
	if act := strings.ToLower(strings.TrimSpace(f.Action)); act != "" {
		conds = append(conds, "action = ?")
		args = append(args, act)
	}
	if q := strings.ToLower(strings.TrimSpace(f.Search)); q != "" {
		pat := "%" + q + "%"
		conds = append(conds, "(LOWER(domain) LIKE ? OR LOWER(client_ip) LIKE ? OR LOWER(device_name) LIKE ? OR LOWER(answer) LIKE ? OR LOWER(upstream) LIKE ?)")
		args = append(args, pat, pat, pat, pat, pat)
	}
	return strings.Join(conds, " AND "), args
}

// QueryDNSAnalytics computes summary KPIs, time-series buckets, top domains, top blocked/NXDOMAIN domains,
// top client devices, query type & upstream breakdowns, and recent matching queries.
func (s *Store) QueryDNSAnalytics(ctx context.Context, f DNSQueryFilter, bucketMinutes int) (DNSAnalyticsResult, error) {
	if bucketMinutes <= 0 {
		bucketMinutes = 5
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	whereSQL, args := buildDNSWhere(f)

	var res DNSAnalyticsResult
	res.Series = make([]DNSTimeBucket, 0)
	res.TopDomains = make([]DNSDomainStat, 0)
	res.TopBlocked = make([]DNSDomainStat, 0)
	res.TopClients = make([]DNSClientStat, 0)
	res.QueryTypes = make([]DNSKeyCount, 0)
	res.Upstreams = make([]DNSKeyCount, 0)
	res.RecentQueries = make([]DNSQueryRecord, 0)

	// 1. Summary KPIs
	sumSQL := `
SELECT COUNT(*),
       COUNT(DISTINCT domain),
       COUNT(DISTINCT client_ip),
       COALESCE(SUM(CASE WHEN action = 'cached' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'forwarded' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'blocked' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'nxdomain' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'local' THEN 1 ELSE 0 END), 0)
FROM dns_queries
WHERE ` + whereSQL
	if err := s.db.QueryRowContext(ctx, sumSQL, args...).Scan(
		&res.Summary.TotalQueries,
		&res.Summary.UniqueDomains,
		&res.Summary.UniqueClients,
		&res.Summary.CachedCount,
		&res.Summary.ForwardedCount,
		&res.Summary.BlockedCount,
		&res.Summary.NXDomainCount,
		&res.Summary.LocalCount,
	); err != nil {
		return res, fmt.Errorf("dns summary: %w", err)
	}
	if res.Summary.TotalQueries > 0 {
		res.Summary.CacheHitPct = float64(res.Summary.CachedCount) * 100.0 / float64(res.Summary.TotalQueries)
		res.Summary.BlockedPct = float64(res.Summary.BlockedCount+res.Summary.NXDomainCount) * 100.0 / float64(res.Summary.TotalQueries)
	}

	// 2. Time-series buckets
	bucketSec := int64(bucketMinutes * 60)
	seriesSQL := fmt.Sprintf(`
SELECT datetime((CAST(strftime('%%s', queried_at) AS INTEGER) / %d) * %d, 'unixepoch') AS bts,
       COUNT(*),
       COALESCE(SUM(CASE WHEN action = 'forwarded' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'cached' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'blocked' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'nxdomain' THEN 1 ELSE 0 END), 0)
FROM dns_queries
WHERE %s
GROUP BY bts
ORDER BY bts ASC`, bucketSec, bucketSec, whereSQL)
	if rows, err := s.db.QueryContext(ctx, seriesSQL, args...); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var b DNSTimeBucket
			var rawTS string
			if err := rows.Scan(&rawTS, &b.Total, &b.Forwarded, &b.Cached, &b.Blocked, &b.NXDomain); err == nil {
				// Convert SQLite "YYYY-MM-DD HH:MM:SS" to RFC3339 UTC
				b.BucketTS = strings.Replace(rawTS, " ", "T", 1) + "Z"
				res.Series = append(res.Series, b)
			}
		}
	}

	// 3. Top Domains
	topDomSQL := `
SELECT domain,
       COUNT(*) AS cnt,
       COUNT(DISTINCT client_ip),
       COALESCE(SUM(CASE WHEN action = 'cached' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'blocked' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'nxdomain' THEN 1 ELSE 0 END), 0)
FROM dns_queries
WHERE ` + whereSQL + `
GROUP BY domain
ORDER BY cnt DESC
LIMIT 25`
	if rows, err := s.db.QueryContext(ctx, topDomSQL, args...); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var d DNSDomainStat
			if err := rows.Scan(&d.Domain, &d.Count, &d.UniqueClients, &d.CachedCount, &d.BlockedCount, &d.NXDomainCount); err == nil {
				res.TopDomains = append(res.TopDomains, d)
			}
		}
	}

	// 4. Top Blocked / NXDOMAIN Domains
	topBlkSQL := `
SELECT domain,
       COUNT(*) AS cnt,
       COUNT(DISTINCT client_ip),
       0,
       COALESCE(SUM(CASE WHEN action = 'blocked' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN action = 'nxdomain' THEN 1 ELSE 0 END), 0)
FROM dns_queries
WHERE (` + whereSQL + `) AND action IN ('blocked', 'nxdomain')
GROUP BY domain
ORDER BY cnt DESC
LIMIT 20`
	if rows, err := s.db.QueryContext(ctx, topBlkSQL, args...); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var d DNSDomainStat
			if err := rows.Scan(&d.Domain, &d.Count, &d.UniqueClients, &d.CachedCount, &d.BlockedCount, &d.NXDomainCount); err == nil {
				res.TopBlocked = append(res.TopBlocked, d)
			}
		}
	}

	// 5. Top Clients
	topClientSQL := `
SELECT client_ip,
       MAX(device_id),
       MAX(device_name),
       COUNT(*) AS cnt,
       COUNT(DISTINCT domain),
       COALESCE(SUM(CASE WHEN action IN ('blocked', 'nxdomain') THEN 1 ELSE 0 END), 0)
FROM dns_queries
WHERE ` + whereSQL + `
GROUP BY client_ip
ORDER BY cnt DESC
LIMIT 20`
	if rows, err := s.db.QueryContext(ctx, topClientSQL, args...); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var c DNSClientStat
			if err := rows.Scan(&c.ClientIP, &c.DeviceID, &c.DeviceName, &c.Count, &c.UniqueDomains, &c.BlockedCount); err == nil {
				res.TopClients = append(res.TopClients, c)
			}
		}
	}

	// 6. Query Types
	qtypeSQL := `
SELECT query_type, COUNT(*) AS cnt
FROM dns_queries
WHERE ` + whereSQL + `
GROUP BY query_type
ORDER BY cnt DESC
LIMIT 12`
	if rows, err := s.db.QueryContext(ctx, qtypeSQL, args...); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var kv DNSKeyCount
			if err := rows.Scan(&kv.Key, &kv.Count); err == nil {
				res.QueryTypes = append(res.QueryTypes, kv)
			}
		}
	}

	// 7. Upstreams / Resolution Paths
	upSQL := `
SELECT CASE
         WHEN upstream != '' THEN upstream
         WHEN action = 'cached' THEN 'Local Cache'
         WHEN action = 'blocked' THEN 'Blocked'
         WHEN action = 'local' THEN 'Local Hosts'
         WHEN action = 'nxdomain' THEN 'NXDOMAIN'
         ELSE 'Unknown'
       END AS up_key,
       COUNT(*) AS cnt
FROM dns_queries
WHERE ` + whereSQL + `
GROUP BY up_key
ORDER BY cnt DESC
LIMIT 12`
	if rows, err := s.db.QueryContext(ctx, upSQL, args...); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var kv DNSKeyCount
			if err := rows.Scan(&kv.Key, &kv.Count); err == nil {
				res.Upstreams = append(res.Upstreams, kv)
			}
		}
	}

	// 8. Recent Queries
	recArgs := append(append([]any{}, args...), f.Limit)
	recSQL := `
SELECT id, queried_at, node_id, node_name, client_ip, device_id, device_name,
       domain, query_type, action, upstream, answer
FROM dns_queries
WHERE ` + whereSQL + `
ORDER BY queried_at DESC, id DESC
LIMIT ?`
	if rows, err := s.db.QueryContext(ctx, recSQL, recArgs...); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var q DNSQueryRecord
			var tsStr string
			if err := rows.Scan(
				&q.ID, &tsStr, &q.NodeID, &q.NodeName, &q.ClientIP, &q.DeviceID, &q.DeviceName,
				&q.Domain, &q.QueryType, &q.Action, &q.Upstream, &q.Answer,
			); err == nil {
				q.QueriedAt = parseTime(tsStr)
				res.RecentQueries = append(res.RecentQueries, q)
			}
		}
	}

	return res, nil
}

// LookupRecentDNSDomainsByAnswer returns a map of resolved IP address -> most recently queried
// forward DNS domain name observed in dns_queries since the given timestamp.
func (s *Store) LookupRecentDNSDomainsByAnswer(ctx context.Context, since time.Time) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT answer, domain
FROM dns_queries
WHERE queried_at >= ?
  AND answer != ''
  AND answer NOT IN ('NXDOMAIN', 'NODATA-IPv4', 'NODATA-IPv6', '0.0.0.0', '::', '<CNAME>')
ORDER BY queried_at DESC, id DESC
LIMIT 5000`, formatTime(since.UTC()))
	if err != nil {
		return nil, fmt.Errorf("lookup recent dns domains by answer: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]string)
	for rows.Next() {
		var ans, dom string
		if err := rows.Scan(&ans, &dom); err == nil {
			ans = strings.TrimSpace(ans)
			dom = strings.TrimSpace(dom)
			if ans != "" && dom != "" {
				if _, exists := out[ans]; !exists {
					out[ans] = dom
				}
			}
		}
	}
	return out, rows.Err()
}
