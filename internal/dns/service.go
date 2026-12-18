package dns

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
)

var (
	reQuery     = regexp.MustCompile(`(?i)\bquery\[([A-Za-z0-9_-]+)\]\s+(\S+)\s+from\s+(\S+)`)
	reForwarded = regexp.MustCompile(`(?i)\bforwarded\s+(\S+)\s+to\s+(\S+)`)
	reCached    = regexp.MustCompile(`(?i)\bcached(?:-stale)?\s+(\S+)\s+is\s+(\S+)`)
	reReply     = regexp.MustCompile(`(?i)\breply\s+(\S+)\s+is\s+(\S+)`)
	reConfig    = regexp.MustCompile(`(?i)\bconfig\s+(\S+)\s+is\s+(\S+)`)
	reHosts     = regexp.MustCompile(`(?i)(?:/etc/hosts|/tmp/hosts\S*)\s+(\S+)\s+is\s+(\S+)`)
)

// ParsedDnsmasqLine is the structured result of parsing one dnsmasq syslog message.
type ParsedDnsmasqLine struct {
	Kind      string // "query", "forwarded", "cached", "reply", "blocked", "local"
	QueryType string
	Domain    string
	ClientIP  string
	Upstream  string
	Answer    string
}

// ParseDnsmasqLine parses OpenWRT dnsmasq DNS query/response syslog lines.
func ParseDnsmasqLine(appName, msg string) (ParsedDnsmasqLine, bool) {
	lowApp := strings.ToLower(strings.TrimSpace(appName))
	if strings.Contains(lowApp, "dhcp") {
		return ParsedDnsmasqLine{}, false
	}
	if lowApp != "" && !strings.Contains(lowApp, "dnsmasq") {
		// Still allow unparsed syslog lines whose body explicitly mentions dnsmasq
		if !strings.Contains(strings.ToLower(msg), "dnsmasq") {
			return ParsedDnsmasqLine{}, false
		}
	}

	if m := reQuery.FindStringSubmatch(msg); len(m) == 4 {
		return ParsedDnsmasqLine{
			Kind:      "query",
			QueryType: strings.ToUpper(m[1]),
			Domain:    strings.ToLower(strings.TrimSuffix(m[2], ".")),
			ClientIP:  strings.TrimSpace(m[3]),
		}, true
	}
	if m := reForwarded.FindStringSubmatch(msg); len(m) == 3 {
		return ParsedDnsmasqLine{
			Kind:     "forwarded",
			Domain:   strings.ToLower(strings.TrimSuffix(m[1], ".")),
			Upstream: strings.TrimSpace(m[2]),
		}, true
	}
	if m := reCached.FindStringSubmatch(msg); len(m) == 3 {
		return ParsedDnsmasqLine{
			Kind:   "cached",
			Domain: strings.ToLower(strings.TrimSuffix(m[1], ".")),
			Answer: strings.TrimSpace(m[2]),
		}, true
	}
	if m := reReply.FindStringSubmatch(msg); len(m) == 3 {
		return ParsedDnsmasqLine{
			Kind:   "reply",
			Domain: strings.ToLower(strings.TrimSuffix(m[1], ".")),
			Answer: strings.TrimSpace(m[2]),
		}, true
	}
	if m := reConfig.FindStringSubmatch(msg); len(m) == 3 {
		return ParsedDnsmasqLine{
			Kind:   "blocked",
			Domain: strings.ToLower(strings.TrimSuffix(m[1], ".")),
			Answer: strings.TrimSpace(m[2]),
		}, true
	}
	if m := reHosts.FindStringSubmatch(msg); len(m) == 3 {
		return ParsedDnsmasqLine{
			Kind:   "local",
			Domain: strings.ToLower(strings.TrimSuffix(m[1], ".")),
			Answer: strings.TrimSpace(m[2]),
		}, true
	}
	return ParsedDnsmasqLine{}, false
}

// NodeDNSLoggingStatus reports whether dnsmasq query logging (`logqueries`) is enabled on an OpenWRT node.
type NodeDNSLoggingStatus struct {
	NodeID       string `json:"node_id"`
	NodeName     string `json:"node_name"`
	Role         string `json:"role"`
	HasDHCP      bool   `json:"has_dhcp"`
	LogQueries   bool   `json:"log_queries"`
	Reachable    bool   `json:"reachable"`
	Error        string `json:"error,omitempty"`
}

// AnalyticsResponse is returned by GET /api/v1/dns/analytics.
type AnalyticsResponse struct {
	Range       string                   `json:"range"`
	GeneratedAt time.Time                `json:"generated_at"`
	Analytics   store.DNSAnalyticsResult `json:"analytics"`
	Nodes       []NodeDNSLoggingStatus   `json:"nodes"`
}

type pendingQuery struct {
	id        int64
	queriedAt time.Time
	action    string
}

type ipDevice struct {
	deviceID   string
	deviceName string
}

// Service ingests dnsmasq DNS queries from syslogs, serves DNS traffic/top-domain analytics,
// and manages OpenWRT dnsmasq query logging (`logqueries`) over SSH.
type Service struct {
	store  *store.Store
	ssh    *collector.SSHAdapter
	logger *slog.Logger

	mu          sync.Mutex
	pending     map[string]pendingQuery // "nodeID|domain" -> most recent query
	ipCache     map[string]ipDevice
	ipCacheAt   time.Time
	statusCache []NodeDNSLoggingStatus
	statusAt    time.Time
}

// NewService creates the DNS Query Visibility service.
func NewService(s *store.Store, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:   s,
		ssh:     collector.NewSSHAdapter(),
		logger:  logger,
		pending: make(map[string]pendingQuery),
		ipCache: make(map[string]ipDevice),
	}
}

// Start runs background retention pruning (7 days) and periodic IP->device cache refresh.
func (svc *Service) Start(ctx context.Context) {
	svc.refreshIPCache(ctx)
	go func() {
		pruneTicker := time.NewTicker(1 * time.Hour)
		cacheTicker := time.NewTicker(2 * time.Minute)
		defer pruneTicker.Stop()
		defer cacheTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pruneTicker.C:
				_ = svc.store.PruneDNSQueries(ctx, time.Now().UTC().Add(-7*24*time.Hour))
				svc.prunePending()
			case <-cacheTicker.C:
				svc.refreshIPCache(ctx)
			}
		}
	}()
}

func (svc *Service) refreshIPCache(ctx context.Context) {
	devs, _, err := svc.store.ListDevices(ctx, store.DeviceFilter{})
	if err != nil {
		return
	}
	m := make(map[string]ipDevice, len(devs)*2)
	for _, d := range devs {
		name := strings.TrimSpace(d.DisplayName)
		for _, iface := range d.Interfaces {
			for _, addr := range iface.Addresses {
				if ip := strings.TrimSpace(addr.IPAddress); ip != "" {
					m[ip] = ipDevice{deviceID: d.ID, deviceName: name}
				}
			}
		}
	}
	svc.mu.Lock()
	svc.ipCache = m
	svc.ipCacheAt = time.Now()
	svc.mu.Unlock()
}

func (svc *Service) lookupClient(ctx context.Context, ip string) (string, string) {
	svc.mu.Lock()
	stale := time.Since(svc.ipCacheAt) > 5*time.Minute
	d, ok := svc.ipCache[ip]
	svc.mu.Unlock()
	if stale {
		svc.refreshIPCache(ctx)
		svc.mu.Lock()
		d, ok = svc.ipCache[ip]
		svc.mu.Unlock()
	}
	if ok {
		return d.deviceID, d.deviceName
	}
	return "", ""
}

func (svc *Service) prunePending() {
	cutoff := time.Now().UTC().Add(-10 * time.Second)
	svc.mu.Lock()
	for k, p := range svc.pending {
		if p.queriedAt.Before(cutoff) {
			delete(svc.pending, k)
		}
	}
	svc.mu.Unlock()
}

// IngestSyslogBatch processes incoming syslog entries, extracting dnsmasq DNS queries and
// correlating immediate forwarded/cached/reply/blocked outcomes.
func (svc *Service) IngestSyslogBatch(ctx context.Context, entries []store.SyslogEntry) {
	for _, e := range entries {
		parsed, ok := ParseDnsmasqLine(e.AppName, e.Message)
		if !ok {
			continue
		}
		ts := e.EventTS.UTC()
		if ts.IsZero() {
			ts = e.ReceivedAt.UTC()
		}
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		key := e.NodeID + "|" + parsed.Domain

		switch parsed.Kind {
		case "query":
			devID, devName := svc.lookupClient(ctx, parsed.ClientIP)
			id, err := svc.store.InsertDNSQuery(ctx, store.DNSQueryRecord{
				QueriedAt:  ts,
				NodeID:     e.NodeID,
				NodeName:   e.NodeName,
				ClientIP:   parsed.ClientIP,
				DeviceID:   devID,
				DeviceName: devName,
				Domain:     parsed.Domain,
				QueryType:  parsed.QueryType,
				Action:     "unknown",
			})
			if err != nil {
				continue
			}
			svc.mu.Lock()
			svc.pending[key] = pendingQuery{id: id, queriedAt: ts, action: "unknown"}
			svc.mu.Unlock()

		case "forwarded":
			svc.mu.Lock()
			p, has := svc.pending[key]
			if has && ts.Sub(p.queriedAt) <= 5*time.Second {
				p.action = "forwarded"
				svc.pending[key] = p
			}
			svc.mu.Unlock()
			if has && ts.Sub(p.queriedAt) <= 5*time.Second {
				_ = svc.store.UpdateDNSQueryOutcome(ctx, p.id, "forwarded", parsed.Upstream, "")
			}

		case "cached":
			action := "cached"
			if strings.EqualFold(parsed.Answer, "NXDOMAIN") {
				action = "nxdomain"
			} else if parsed.Answer == "0.0.0.0" || parsed.Answer == "::" {
				action = "blocked"
			}
			svc.mu.Lock()
			p, has := svc.pending[key]
			svc.mu.Unlock()
			if has && ts.Sub(p.queriedAt) <= 5*time.Second {
				_ = svc.store.UpdateDNSQueryOutcome(ctx, p.id, action, "", parsed.Answer)
			}

		case "reply":
			action := ""
			if strings.EqualFold(parsed.Answer, "NXDOMAIN") {
				action = "nxdomain"
			} else if parsed.Answer == "0.0.0.0" || parsed.Answer == "::" {
				action = "blocked"
			}
			svc.mu.Lock()
			p, has := svc.pending[key]
			svc.mu.Unlock()
			if has && ts.Sub(p.queriedAt) <= 5*time.Second {
				_ = svc.store.UpdateDNSQueryOutcome(ctx, p.id, action, "", parsed.Answer)
			}

		case "blocked":
			action := "blocked"
			if !strings.EqualFold(parsed.Answer, "NXDOMAIN") && parsed.Answer != "0.0.0.0" && parsed.Answer != "::" {
				action = "local"
			}
			svc.mu.Lock()
			p, has := svc.pending[key]
			svc.mu.Unlock()
			if has && ts.Sub(p.queriedAt) <= 5*time.Second {
				_ = svc.store.UpdateDNSQueryOutcome(ctx, p.id, action, "", parsed.Answer)
			}

		case "local":
			svc.mu.Lock()
			p, has := svc.pending[key]
			svc.mu.Unlock()
			if has && ts.Sub(p.queriedAt) <= 5*time.Second {
				_ = svc.store.UpdateDNSQueryOutcome(ctx, p.id, "local", "", parsed.Answer)
			}
		}
	}
}

// GetLoggingStatus checks `dhcp.@dnsmasq[0].logqueries` on SSH-connected OpenWRT nodes (cached for 60s).
func (svc *Service) GetLoggingStatus(ctx context.Context, force bool) []NodeDNSLoggingStatus {
	svc.mu.Lock()
	if !force && time.Since(svc.statusAt) < 60*time.Second && len(svc.statusCache) > 0 {
		cp := append([]NodeDNSLoggingStatus(nil), svc.statusCache...)
		svc.mu.Unlock()
		return cp
	}
	svc.mu.Unlock()

	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return nil
	}
	hasDHCPByNode := map[string]bool{}
	for _, d := range env.DHCPServers {
		hasDHCPByNode[d.NodeID] = true
	}

	out := make([]NodeDNSLoggingStatus, 0, len(env.Nodes))
	for _, node := range env.Nodes {
		if node.Transport != "ssh" {
			continue
		}
		isGatewayOrDHCP := hasDHCPByNode[node.ID] || strings.Contains(strings.ToLower(node.RoleOverride), "router") || strings.Contains(strings.ToLower(node.RoleOverride), "gateway")
		if !isGatewayOrDHCP {
			continue
		}
		st := NodeDNSLoggingStatus{
			NodeID:   node.ID,
			NodeName: node.DisplayName,
			Role:     node.RoleOverride,
			HasDHCP:  hasDHCPByNode[node.ID],
		}
		creds, cErr := svc.store.GetNodeCredentials(ctx, node.ID)
		if cErr != nil {
			st.Error = cErr.Error()
			out = append(out, st)
			continue
		}
		runCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		raw, rErr := svc.ssh.RunCommand(runCtx, node, creds, "uci -q get dhcp.@dnsmasq[0].logqueries 2>/dev/null || echo 0")
		cancel()
		if rErr != nil {
			st.Error = rErr.Error()
			out = append(out, st)
			continue
		}
		st.Reachable = true
		val := strings.TrimSpace(raw)
		st.LogQueries = val == "1" || strings.EqualFold(val, "true") || strings.EqualFold(val, "extra")
		out = append(out, st)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].HasDHCP != out[j].HasDHCP {
			return out[i].HasDHCP
		}
		return strings.ToLower(out[i].NodeName) < strings.ToLower(out[j].NodeName)
	})

	svc.mu.Lock()
	svc.statusCache = append([]NodeDNSLoggingStatus(nil), out...)
	svc.statusAt = time.Now()
	svc.mu.Unlock()
	return out
}

// SetQueryLogging enables or disables `dhcp.@dnsmasq[0].logqueries` on an OpenWRT node over SSH and reloads dnsmasq.
func (svc *Service) SetQueryLogging(ctx context.Context, nodeID string, enabled bool) (NodeDNSLoggingStatus, error) {
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return NodeDNSLoggingStatus{}, err
	}
	var target *store.Node
	for i := range env.Nodes {
		if env.Nodes[i].ID == nodeID {
			target = &env.Nodes[i]
			break
		}
	}
	if target == nil {
		return NodeDNSLoggingStatus{}, fmt.Errorf("node %q not found", nodeID)
	}
	if target.Transport != "ssh" {
		return NodeDNSLoggingStatus{}, fmt.Errorf("node %q does not use SSH transport", target.DisplayName)
	}
	creds, err := svc.store.GetNodeCredentials(ctx, target.ID)
	if err != nil {
		return NodeDNSLoggingStatus{}, err
	}

	val := "0"
	if enabled {
		val = "1"
	}
	cmd := fmt.Sprintf("uci set dhcp.@dnsmasq[0].logqueries='%s' && uci commit dhcp && /etc/init.d/dnsmasq reload && uci -q get dhcp.@dnsmasq[0].logqueries", val)
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, *target, creds, cmd)
	cancel()
	if err != nil {
		return NodeDNSLoggingStatus{}, fmt.Errorf("configure dnsmasq logqueries on %s: %w", target.DisplayName, err)
	}

	res := NodeDNSLoggingStatus{
		NodeID:     target.ID,
		NodeName:   target.DisplayName,
		Role:       target.RoleOverride,
		Reachable:  true,
		LogQueries: strings.TrimSpace(raw) == "1",
	}
	// Invalidate status cache so next GetAnalytics sees updated state immediately.
	svc.mu.Lock()
	svc.statusAt = time.Time{}
	svc.mu.Unlock()
	return res, nil
}

// GetAnalytics returns DNS KPIs, time-series buckets, top domains, top clients, query types,
// upstreams, recent queries, and OpenWRT dnsmasq logging status.
func (svc *Service) GetAnalytics(ctx context.Context, rangeStr string, f store.DNSQueryFilter) (AnalyticsResponse, error) {
	now := time.Now().UTC()
	dur := 24 * time.Hour
	bucketMin := 30
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "1h":
		dur = time.Hour
		bucketMin = 2
	case "6h":
		dur = 6 * time.Hour
		bucketMin = 10
	case "12h":
		dur = 12 * time.Hour
		bucketMin = 15
	case "7d":
		dur = 7 * 24 * time.Hour
		bucketMin = 180
	default:
		rangeStr = "24h"
		dur = 24 * time.Hour
		bucketMin = 30
	}
	if f.Since.IsZero() {
		f.Since = now.Add(-dur)
	}
	if f.Until.IsZero() {
		f.Until = now
	}

	analytics, err := svc.store.QueryDNSAnalytics(ctx, f, bucketMin)
	if err != nil {
		return AnalyticsResponse{}, err
	}
	nodes := svc.GetLoggingStatus(ctx, false)
	return AnalyticsResponse{
		Range:       rangeStr,
		GeneratedAt: now,
		Analytics:   analytics,
		Nodes:       nodes,
	}, nil
}
