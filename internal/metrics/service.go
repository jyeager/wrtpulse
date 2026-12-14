package metrics

import (
	"context"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/geoip"
	"github.com/jyeager/wrtpulse/internal/store"
)

// TrafficBucket is one aggregated RX/TX throughput point for charts.
type TrafficBucket struct {
	TS      time.Time `json:"ts"`
	RXBps   float64   `json:"rx_bps"`
	TXBps   float64   `json:"tx_bps"`
	RXBytes uint64    `json:"rx_bytes"`
	TXBytes uint64    `json:"tx_bytes"`
}

// TrafficBreakdownRow summarizes current rate and period bytes for one VLAN, SSID, or interface.
type TrafficBreakdownRow struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Kind       string  `json:"kind,omitempty"`
	VLANID     int     `json:"vlan_id,omitempty"`
	SSID       string  `json:"ssid,omitempty"`
	RXBps      float64 `json:"rx_bps"`
	TXBps      float64 `json:"tx_bps"`
	PeakRXBps  float64 `json:"peak_rx_bps"`
	PeakTXBps  float64 `json:"peak_tx_bps"`
	RXBytesSum uint64  `json:"rx_bytes_sum"`
	TXBytesSum uint64  `json:"tx_bytes_sum"`
	RXErrors   uint64  `json:"rx_errors,omitempty"`
	TXErrors   uint64  `json:"tx_errors,omitempty"`
}

// LatencyTargetSummary holds current stats + series for one WAN latency target.
type LatencyTargetSummary struct {
	Target        string                  `json:"target"`
	Label         string                  `json:"label"`
	CurrentRTTMS  float64                 `json:"current_rtt_ms"`
	AvgRTTMS      float64                 `json:"avg_rtt_ms"`
	MinRTTMS      float64                 `json:"min_rtt_ms"`
	MaxRTTMS      float64                 `json:"max_rtt_ms"`
	JitterMS      float64                 `json:"jitter_ms"`
	PacketLossPct float64                 `json:"packet_loss_pct"`
	Series        []store.WANLatencyPoint `json:"series"`
}

// ClientCountPoint is one network-wide historical client count bucket.
type ClientCountPoint struct {
	TS    time.Time `json:"ts"`
	WiFi  int       `json:"wifi"`
	Wired int       `json:"wired"`
	Total int       `json:"total"`
}

// NodeHealthSummary is a compact single-line health snapshot for one OpenWRT node on the Overview dashboard.
type NodeHealthSummary struct {
	NodeID        string    `json:"node_id"`
	DisplayName   string    `json:"display_name"`
	Host          string    `json:"host"`
	Role          string    `json:"role"`
	Status        string    `json:"status"`
	Load1m        float64   `json:"load_1m"`
	Load5m        float64   `json:"load_5m"`
	Load15m       float64   `json:"load_15m"`
	CPUPct        float64   `json:"cpu_pct"`
	MemUsedPct    float64   `json:"mem_used_pct"`
	MemUsedBytes  uint64    `json:"mem_used_bytes"`
	MemTotalBytes uint64    `json:"mem_total_bytes"`
	UptimeSec     int64     `json:"uptime_sec"`
	TempC         float64   `json:"temp_c,omitempty"`
	ClientsWiFi   int       `json:"clients_wifi"`
	ClientsWired  int       `json:"clients_wired"`
	HasMetrics    bool      `json:"has_metrics"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
}

// OverviewMetrics is returned by GET /api/v1/metrics/overview.
type OverviewMetrics struct {
	Range            string                    `json:"range"`
	Tier             string                    `json:"tier"`
	GeneratedAt      time.Time                 `json:"generated_at"`
	WANStatus        []store.WANStatusSnapshot `json:"wan_status"`
	WANReachability  string                    `json:"wan_reachability"` // healthy, degraded, down, unknown
	CurrentWANRXBps  float64                   `json:"current_wan_rx_bps"`
	CurrentWANTXBps  float64                   `json:"current_wan_tx_bps"`
	PeakWANRXBps     float64                   `json:"peak_wan_rx_bps"`
	PeakWANTXBps     float64                   `json:"peak_wan_tx_bps"`
	TotalWANRXBytes  uint64                    `json:"total_wan_rx_bytes"`
	TotalWANTXBytes  uint64                    `json:"total_wan_tx_bytes"`
	WANTrafficSeries []TrafficBucket           `json:"wan_traffic_series"`
	WANLatency       []LatencyTargetSummary    `json:"wan_latency"`
	VLANTraffic      []TrafficBreakdownRow     `json:"vlan_traffic"`
	SSIDTraffic      []TrafficBreakdownRow     `json:"ssid_traffic"`
	WiredTraffic     TrafficBreakdownRow       `json:"wired_traffic"`
	OnlineTotal        int                       `json:"online_total"`
	OnlineWiFi         int                       `json:"online_wifi"`
	OnlineWired        int                       `json:"online_wired"`
	ClientSeries       []ClientCountPoint        `json:"client_series"`
	NodeHealth         []NodeHealthSummary       `json:"node_health"`
	TopInboundDevices  []store.TopDeviceUsage    `json:"top_inbound_devices"`
	TopOutboundDevices []store.TopDeviceUsage    `json:"top_outbound_devices"`
}

// NodeMetricsDetail is returned by GET /api/v1/metrics/nodes/{id}.
type NodeMetricsDetail struct {
	NodeID       string                   `json:"node_id"`
	NodeName     string                   `json:"node_name"`
	Range        string                   `json:"range"`
	Tier         string                   `json:"tier"`
	LatestHealth *store.NodeHealthPoint   `json:"latest_health,omitempty"`
	HealthSeries []store.NodeHealthPoint  `json:"health_series"`
	Interfaces   []TrafficBreakdownRow    `json:"interfaces"`
	VLANTraffic  []TrafficBreakdownRow    `json:"vlan_traffic"`
	SSIDTraffic  []TrafficBreakdownRow    `json:"ssid_traffic"`
}

// Service coordinates 30s background metrics polling, tiered compaction, and
// on-demand External Connections streaming.
type Service struct {
	store  *store.Store
	geoip  *geoip.Manager
	ssh    *collector.SSHAdapter
	logger *slog.Logger

	pollMu sync.Mutex

	// Live metrics SSE tick subscribers
	tickMu   sync.Mutex
	tickSubs map[chan time.Time]struct{}

	// On-demand external connections stream multiplexer
	extMu     sync.Mutex
	extSubs   map[chan ExternalConnectionsSnapshot]struct{}
	extCancel context.CancelFunc
	extState  map[string]*extConnEntry

	// Bounded async reverse DNS cache
	ptrMu    sync.RWMutex
	ptrCache map[string]ptrEntry

	// Background gateway flow delta state (PRD 0009)
	flowMu     sync.Mutex
	flowPrev   map[flowCounterKey]flowCounterState
	flowPrimed bool
}

type ptrEntry struct {
	host      string
	expiresAt time.Time
	pending   bool
}

// NewService constructs a Metrics & External Connections Service.
func NewService(s *store.Store, geo *geoip.Manager, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:    s,
		geoip:    geo,
		ssh:      collector.NewSSHAdapter(),
		logger:   logger,
		tickSubs: make(map[chan time.Time]struct{}),
		extSubs:  make(map[chan ExternalConnectionsSnapshot]struct{}),
		extState: make(map[string]*extConnEntry),
		ptrCache: make(map[string]ptrEntry),
	}
}

// GeoIP returns the offline .mmdb GeoIP manager.
func (svc *Service) GeoIP() *geoip.Manager {
	return svc.geoip
}

// SubscribeMetricTicks registers an SSE client to receive a notification after each metrics poll.
func (svc *Service) SubscribeMetricTicks(ctx context.Context) (<-chan time.Time, func()) {
	ch := make(chan time.Time, 8)
	svc.tickMu.Lock()
	svc.tickSubs[ch] = struct{}{}
	svc.tickMu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			svc.tickMu.Lock()
			delete(svc.tickSubs, ch)
			svc.tickMu.Unlock()
			close(ch)
		})
	}
	go func() {
		<-ctx.Done()
		unsub()
	}()
	return ch, unsub
}

func (svc *Service) notifyTick(ts time.Time) {
	svc.tickMu.Lock()
	for ch := range svc.tickSubs {
		select {
		case ch <- ts:
		default:
		}
	}
	svc.tickMu.Unlock()
}

// StartBackgroundPolling runs the 30s node + WAN latency collector, 5m tiered compactor,
// and 60s gateway flow rollup collector (PRD 0009).
func (svc *Service) StartBackgroundPolling(ctx context.Context) {
	svc.StartFlowCollector(ctx)
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(6 * time.Second):
		}

		svc.PollOnce(ctx)

		lastCompact := time.Now()
		for {
			interval := 10 * time.Second
			if cfg, err := svc.store.GetMetricsSettings(ctx); err == nil && cfg.PollIntervalSec >= 5 {
				interval = time.Duration(cfg.PollIntervalSec) * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
				svc.PollOnce(ctx)
				if time.Since(lastCompact) >= 5*time.Minute {
					if err := svc.store.CompactAndPruneMetrics(ctx, time.Now().UTC()); err != nil {
						svc.logger.Warn("metrics compaction failed", "err", err)
					}
					lastCompact = time.Now()
				}
			}
		}
	}()
}

// PollOnce collects batched telemetry from all reachable OpenWRT nodes and probes WAN latency targets.
func (svc *Service) PollOnce(ctx context.Context) {
	svc.pollMu.Lock()
	defer svc.pollMu.Unlock()

	now := time.Now().UTC()
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return
	}
	settings, _ := svc.store.GetMetricsSettings(ctx)

	// 1. Run WAN latency probes in parallel from host (zero router load).
	var probeWG sync.WaitGroup
	for _, t := range settings.LatencyTargets {
		if !t.Enabled || strings.TrimSpace(t.Target) == "" {
			continue
		}
		target := t
		probeWG.Add(1)
		go func() {
			defer probeWG.Done()
			pt := ProbeWANTarget(ctx, target.Target, target.Label)
			pt.BucketTS = now
			_ = svc.store.InsertWANLatency(ctx, pt)
		}()
	}

	// 2. Count directly connected online Wi-Fi and wired clients per node from PRD 0002.
	wifiByNode := map[string]int{}
	wiredByNode := map[string]int{}
	if devs, _, dErr := svc.store.ListDevices(ctx, store.DeviceFilter{Statuses: []string{"online"}}); dErr == nil {
		for _, d := range devs {
			for _, iface := range d.Interfaces {
				if iface.Status != "online" || iface.NodeID == "" {
					continue
				}
				if iface.ConnectionType == "wireless" {
					wifiByNode[iface.NodeID]++
				} else if iface.ConnectionType == "wired" {
					wiredByNode[iface.NodeID]++
				}
			}
		}
	}

	// Build interface classification metadata from PRD 0001.
	gatewayIDs := map[string]bool{}
	for _, n := range env.Nodes {
		role := n.RoleOverride
		if role == "" && n.Facts != nil {
			role = n.Facts.InferredRole
		}
		if strings.EqualFold(role, "gateway") {
			gatewayIDs[n.ID] = true
		}
	}
	if len(gatewayIDs) == 0 && len(env.Nodes) > 0 {
		gatewayIDs[env.Nodes[0].ID] = true
	}

	vifByNodeIf := map[string]store.WirelessVIF{}
	for _, v := range env.WirelessVIFs {
		if v.Ifname != "" {
			vifByNodeIf[v.NodeID+"|"+v.Ifname] = v
		}
	}
	trunkPorts := buildTrunkPortMap(env)

	// 3. Poll all SSH nodes concurrently (1 batched SSH call per node).
	var nodeWG sync.WaitGroup
	for _, n := range env.Nodes {
		if n.Transport != "ssh" {
			continue
		}
		node := n
		isGW := gatewayIDs[node.ID]
		nodeWG.Add(1)
		go func() {
			defer nodeWG.Done()
			creds, cErr := svc.store.GetNodeCredentials(ctx, node.ID)
			if cErr != nil {
				return
			}
			snap, sErr := svc.ssh.CollectNodeMetrics(ctx, node, creds, isGW)
			if sErr != nil {
				return
			}

			// Compute CPU % from previous /proc/stat delta.
			var cpuPct float64
			if prev, ok, _ := svc.store.GetCounterState(ctx, node.ID, "__cpu__"); ok && snap.CPUTotal > prev.CPUTotal {
				dTotal := snap.CPUTotal - prev.CPUTotal
				var dIdle uint64
				if snap.CPUIdle >= prev.CPUIdle {
					dIdle = snap.CPUIdle - prev.CPUIdle
				}
				if dTotal > 0 && dTotal >= dIdle {
					cpuPct = round2(float64(dTotal-dIdle) / float64(dTotal) * 100.0)
				}
			}
			_ = svc.store.SaveCounterState(ctx, store.InterfaceCounterState{
				NodeID:    node.ID,
				Ifname:    "__cpu__",
				CPUTotal:  snap.CPUTotal,
				CPUIdle:   snap.CPUIdle,
				SampledAt: now,
			})

			_ = svc.store.InsertNodeHealth(ctx, store.NodeHealthPoint{
				NodeID:        node.ID,
				Tier:          "raw",
				BucketTS:      now,
				Load1m:        snap.Load1m,
				Load5m:        snap.Load5m,
				Load15m:       snap.Load15m,
				CPUPct:        cpuPct,
				MemUsedBytes:  snap.MemUsedBytes,
				MemTotalBytes: snap.MemTotalBytes,
				UptimeSec:     snap.UptimeSec,
				TempC:         snap.TempC,
				ClientsWiFi:   wifiByNode[node.ID],
				ClientsWired:  wiredByNode[node.ID],
			})

			// Record WAN status snapshots on gateway node.
			wanIfDevices := map[string]bool{}
			if isGW {
				for _, inf := range snap.Interfaces {
					lowerName := strings.ToLower(inf.Name)
					if lowerName == "wan" || lowerName == "wan6" || strings.HasPrefix(lowerName, "wan") {
						if inf.Device != "" {
							wanIfDevices[inf.Device] = true
						}
						st := "down"
						if inf.Up {
							st = "up"
						}
						ipv4 := ""
						if len(inf.IPv4) > 0 {
							ipv4 = strings.SplitN(inf.IPv4[0], "/", 2)[0]
						}
						ipv6 := ""
						if len(inf.IPv6) > 0 {
							ipv6 = strings.SplitN(inf.IPv6[0], "/", 2)[0]
						}
						_ = svc.store.SaveWANStatus(ctx, store.WANStatusSnapshot{
							NodeID:    node.ID,
							WANIfname: inf.Name,
							Status:    st,
							Proto:     inf.Proto,
							IPv4:      ipv4,
							IPv6:      ipv6,
							GatewayIP: inf.GatewayIP,
							UptimeSec: inf.UptimeSec,
							UpdatedAt: now,
						})
					}
				}
			}

			// Compute wrap/reboot-safe deltas for every interface in /proc/net/dev.
			var trafficBatch []store.InterfaceTrafficPoint
			for _, dev := range snap.NetDevs {
				prev, hasPrev, _ := svc.store.GetCounterState(ctx, node.ID, dev.Ifname)
				_ = svc.store.SaveCounterState(ctx, store.InterfaceCounterState{
					NodeID:    node.ID,
					Ifname:    dev.Ifname,
					RXBytes:   dev.RXBytes,
					TXBytes:   dev.TXBytes,
					RXPackets: dev.RXPackets,
					TXPackets: dev.TXPackets,
					RXErrors:  dev.RXErrors,
					TXErrors:  dev.TXErrors,
					SampledAt: now,
				})
				if !hasPrev {
					continue
				}
				dt := now.Sub(prev.SampledAt).Seconds()
				dRX, rxBps := ComputeSafeByteDelta(prev.RXBytes, dev.RXBytes, dt)
				dTX, txBps := ComputeSafeByteDelta(prev.TXBytes, dev.TXBytes, dt)

				kind, vlanID, ssid := classifyInterface(node.ID, dev.Ifname, isGW, wanIfDevices, vifByNodeIf, trunkPorts)
				// For AP wireless interfaces, AP RX = client upload (TX) and AP TX = client download (RX).
				if kind == "wifi" {
					dRX, dTX = dTX, dRX
					rxBps, txBps = txBps, rxBps
				}

				trafficBatch = append(trafficBatch, store.InterfaceTrafficPoint{
					NodeID:     node.ID,
					Ifname:     dev.Ifname,
					Kind:       kind,
					VLANID:     vlanID,
					SSID:       ssid,
					Tier:       "raw",
					BucketTS:   now,
					RXBpsAvg:   rxBps,
					TXBpsAvg:   txBps,
					RXBpsMax:   rxBps,
					TXBpsMax:   txBps,
					RXBytesSum: dRX,
					TXBytesSum: dTX,
					RXErrors:   dev.RXErrors,
					TXErrors:   dev.TXErrors,
				})
			}
			_ = svc.store.InsertInterfaceTraffic(ctx, trafficBatch)
		}()
	}

	probeWG.Wait()
	nodeWG.Wait()
	svc.notifyTick(now)
}

// GetOverviewMetrics builds the network-wide Overview dashboard payload for rangeStr (1h, 6h, 24h, 7d, 30d).
func (svc *Service) GetOverviewMetrics(ctx context.Context, rangeStr string) (OverviewMetrics, error) {
	tier, since := resolveRangeTier(rangeStr)
	now := time.Now().UTC()

	wanStatus, _ := svc.store.ListWANStatus(ctx)
	env, _ := svc.store.LoadEnvironment(ctx)
	vlanNames := map[int]string{}
	for _, v := range env.VLANs {
		if v.VLANID > 0 && v.Name != "" {
			vlanNames[v.VLANID] = v.Name
		}
	}

	// 1. WAN traffic time series & totals.
	wanPts, err := svc.store.QueryInterfaceTraffic(ctx, "", "wan", tier, since)
	if err != nil {
		return OverviewMetrics{}, err
	}
	wanByTS := map[string]*TrafficBucket{}
	var totalWANRX, totalWANTX uint64
	var peakWANRX, peakWANTX float64
	for _, p := range wanPts {
		tsKey := p.BucketTS.Truncate(10 * time.Second).Format(time.RFC3339)
		b, ok := wanByTS[tsKey]
		if !ok {
			b = &TrafficBucket{TS: p.BucketTS}
			wanByTS[tsKey] = b
		}
		b.RXBps += p.RXBpsAvg
		b.TXBps += p.TXBpsAvg
		b.RXBytes += p.RXBytesSum
		b.TXBytes += p.TXBytesSum
		totalWANRX += p.RXBytesSum
		totalWANTX += p.TXBytesSum
		if p.RXBpsMax > peakWANRX {
			peakWANRX = p.RXBpsMax
		}
		if p.TXBpsMax > peakWANTX {
			peakWANTX = p.TXBpsMax
		}
	}
	wanSeries := make([]TrafficBucket, 0, len(wanByTS))
	for _, b := range wanByTS {
		wanSeries = append(wanSeries, *b)
	}
	sort.Slice(wanSeries, func(i, j int) bool { return wanSeries[i].TS.Before(wanSeries[j].TS) })

	var curWANRX, curWANTX float64
	if len(wanSeries) > 0 {
		last := wanSeries[len(wanSeries)-1]
		curWANRX = last.RXBps
		curWANTX = last.TXBps
	}

	// 2. WAN latency per target + reachability status.
	latPts, _ := svc.store.QueryWANLatency(ctx, tier, since)
	latByTarget := map[string][]store.WANLatencyPoint{}
	labelByTarget := map[string]string{}
	for _, p := range latPts {
		latByTarget[p.Target] = append(latByTarget[p.Target], p)
		if p.Label != "" {
			labelByTarget[p.Target] = p.Label
		}
	}
	latSummaries := make([]LatencyTargetSummary, 0, len(latByTarget))
	healthyTargets, downTargets := 0, 0
	for target, series := range latByTarget {
		sum := LatencyTargetSummary{
			Target: target,
			Label:  labelByTarget[target],
			Series: series,
		}
		var rttSum, jitterSum, lossSum float64
		for i, pt := range series {
			rttSum += pt.RTTAvgMS
			jitterSum += pt.JitterMS
			lossSum += pt.PacketLossPct
			if pt.RTTMinMS > 0 && (sum.MinRTTMS == 0 || pt.RTTMinMS < sum.MinRTTMS) {
				sum.MinRTTMS = pt.RTTMinMS
			}
			if pt.RTTMaxMS > sum.MaxRTTMS {
				sum.MaxRTTMS = pt.RTTMaxMS
			}
			if i == len(series)-1 {
				sum.CurrentRTTMS = pt.RTTAvgMS
				sum.PacketLossPct = pt.PacketLossPct
				sum.JitterMS = pt.JitterMS
			}
		}
		if len(series) > 0 {
			sum.AvgRTTMS = round2(rttSum / float64(len(series)))
		}
		if sum.PacketLossPct >= 99 {
			downTargets++
		} else if sum.PacketLossPct < 10 && sum.CurrentRTTMS < 150 {
			healthyTargets++
		}
		latSummaries = append(latSummaries, sum)
	}
	sort.Slice(latSummaries, func(i, j int) bool { return latSummaries[i].Target < latSummaries[j].Target })

	reachability := "unknown"
	if len(latSummaries) > 0 {
		if downTargets == len(latSummaries) {
			reachability = "down"
		} else if healthyTargets == len(latSummaries) {
			reachability = "healthy"
		} else {
			reachability = "degraded"
		}
	}

	// 3. Per-VLAN, Per-SSID, and Wired-total traffic breakdowns (trunk-excluded).
	allTraffic, _ := svc.store.QueryInterfaceTraffic(ctx, "", "", tier, since)
	vlanRows := aggregateBreakdown(allTraffic, "vlan", func(p store.InterfaceTrafficPoint) (string, string) {
		name := vlanNames[p.VLANID]
		if name == "" {
			name = p.Ifname
		}
		return strconv.Itoa(p.VLANID), "VLAN " + strconv.Itoa(p.VLANID) + " (" + name + ")"
	})
	ssidRows := aggregateBreakdown(allTraffic, "wifi", func(p store.InterfaceTrafficPoint) (string, string) {
		if p.SSID == "" {
			return p.Ifname, p.Ifname
		}
		return p.SSID, p.SSID
	})
	wiredRows := aggregateBreakdown(allTraffic, "wired", func(_ store.InterfaceTrafficPoint) (string, string) {
		return "wired", "Wired Ethernet (Access Ports)"
	})
	wiredTotal := TrafficBreakdownRow{Key: "wired", Label: "Wired Ethernet (Access Ports)", Kind: "wired"}
	if len(wiredRows) > 0 {
		wiredTotal = wiredRows[0]
	}

	// 4. Network-wide client counts + historical series.
	var onlineTotal, onlineWiFi, onlineWired int
	if devs, _, dErr := svc.store.ListDevices(ctx, store.DeviceFilter{Statuses: []string{"online"}}); dErr == nil {
		onlineTotal = len(devs)
		for _, d := range devs {
			hasW, hasE := false, false
			for _, iface := range d.Interfaces {
				if iface.Status != "online" {
					continue
				}
				if iface.ConnectionType == "wireless" {
					hasW = true
				} else if iface.ConnectionType == "wired" {
					hasE = true
				}
			}
			if hasW {
				onlineWiFi++
			} else if hasE {
				onlineWired++
			}
		}
	}
	healthPts, _ := svc.store.QueryNodeHealth(ctx, "", tier, since)
	clientByTS := map[string]*ClientCountPoint{}
	latestHealthByNode := map[string]store.NodeHealthPoint{}
	for _, h := range healthPts {
		if prev, ok := latestHealthByNode[h.NodeID]; !ok || h.BucketTS.After(prev.BucketTS) {
			latestHealthByNode[h.NodeID] = h
		}
		tsKey := h.BucketTS.Truncate(30 * time.Second).Format(time.RFC3339)
		cp, ok := clientByTS[tsKey]
		if !ok {
			cp = &ClientCountPoint{TS: h.BucketTS}
			clientByTS[tsKey] = cp
		}
		cp.WiFi += h.ClientsWiFi
		cp.Wired += h.ClientsWired
		cp.Total = cp.WiFi + cp.Wired
	}
	clientSeries := make([]ClientCountPoint, 0, len(clientByTS))
	for _, cp := range clientByTS {
		clientSeries = append(clientSeries, *cp)
	}
	sort.Slice(clientSeries, func(i, j int) bool { return clientSeries[i].TS.Before(clientSeries[j].TS) })

	nodeHealth := make([]NodeHealthSummary, 0, len(env.Nodes))
	for _, n := range env.Nodes {
		role := n.RoleOverride
		if role == "" && n.Facts != nil {
			role = n.Facts.InferredRole
		}
		sum := NodeHealthSummary{
			NodeID:      n.ID,
			DisplayName: n.DisplayName,
			Host:        n.Host,
			Role:        role,
			Status:      n.Status,
		}
		if h, ok := latestHealthByNode[n.ID]; ok {
			sum.HasMetrics = true
			sum.Load1m = h.Load1m
			sum.Load5m = h.Load5m
			sum.Load15m = h.Load15m
			sum.CPUPct = h.CPUPct
			sum.MemUsedBytes = h.MemUsedBytes
			sum.MemTotalBytes = h.MemTotalBytes
			if h.MemTotalBytes > 0 {
				sum.MemUsedPct = float64(h.MemUsedBytes) / float64(h.MemTotalBytes) * 100
			}
			sum.UptimeSec = h.UptimeSec
			sum.TempC = h.TempC
			sum.ClientsWiFi = h.ClientsWiFi
			sum.ClientsWired = h.ClientsWired
			sum.UpdatedAt = h.BucketTS
		}
		nodeHealth = append(nodeHealth, sum)
	}
	sort.Slice(nodeHealth, func(i, j int) bool {
		gi := strings.EqualFold(nodeHealth[i].Role, "gateway")
		gj := strings.EqualFold(nodeHealth[j].Role, "gateway")
		if gi != gj {
			return gi
		}
		return strings.ToLower(nodeHealth[i].DisplayName) < strings.ToLower(nodeHealth[j].DisplayName)
	})

	topInbound, _ := svc.store.QueryTopDeviceUsage(ctx, tier, since, "inbound", 8)
	if topInbound == nil {
		topInbound = []store.TopDeviceUsage{}
	}
	topOutbound, _ := svc.store.QueryTopDeviceUsage(ctx, tier, since, "outbound", 8)
	if topOutbound == nil {
		topOutbound = []store.TopDeviceUsage{}
	}

	return OverviewMetrics{
		Range:              rangeStr,
		Tier:               tier,
		GeneratedAt:        now,
		WANStatus:          wanStatus,
		WANReachability:    reachability,
		CurrentWANRXBps:    curWANRX,
		CurrentWANTXBps:    curWANTX,
		PeakWANRXBps:       peakWANRX,
		PeakWANTXBps:       peakWANTX,
		TotalWANRXBytes:    totalWANRX,
		TotalWANTXBytes:    totalWANTX,
		WANTrafficSeries:   wanSeries,
		WANLatency:         latSummaries,
		VLANTraffic:        vlanRows,
		SSIDTraffic:        ssidRows,
		WiredTraffic:       wiredTotal,
		OnlineTotal:        onlineTotal,
		OnlineWiFi:         onlineWiFi,
		OnlineWired:        onlineWired,
		ClientSeries:       clientSeries,
		NodeHealth:         nodeHealth,
		TopInboundDevices:  topInbound,
		TopOutboundDevices: topOutbound,
	}, nil
}

// GetNodeMetrics returns per-node CPU/load/RAM/temp, per-interface, per-VLAN, and per-SSID metrics.
func (svc *Service) GetNodeMetrics(ctx context.Context, nodeID, rangeStr string) (NodeMetricsDetail, error) {
	node, err := svc.store.GetNode(ctx, nodeID)
	if err != nil {
		return NodeMetricsDetail{}, err
	}
	tier, since := resolveRangeTier(rangeStr)
	healthSeries, err := svc.store.QueryNodeHealth(ctx, nodeID, tier, since)
	if err != nil {
		return NodeMetricsDetail{}, err
	}
	var latest *store.NodeHealthPoint
	if len(healthSeries) > 0 {
		h := healthSeries[len(healthSeries)-1]
		latest = &h
	}
	nodeTraffic, err := svc.store.QueryInterfaceTraffic(ctx, nodeID, "", tier, since)
	if err != nil {
		return NodeMetricsDetail{}, err
	}

	ifaceRows := aggregateBreakdown(nodeTraffic, "", func(p store.InterfaceTrafficPoint) (string, string) {
		return p.Ifname, p.Ifname
	})
	vlanRows := aggregateBreakdown(nodeTraffic, "vlan", func(p store.InterfaceTrafficPoint) (string, string) {
		return strconv.Itoa(p.VLANID), "VLAN " + strconv.Itoa(p.VLANID) + " (" + p.Ifname + ")"
	})
	ssidRows := aggregateBreakdown(nodeTraffic, "wifi", func(p store.InterfaceTrafficPoint) (string, string) {
		if p.SSID == "" {
			return p.Ifname, p.Ifname
		}
		return p.SSID, p.SSID
	})

	return NodeMetricsDetail{
		NodeID:       node.ID,
		NodeName:     node.DisplayName,
		Range:        rangeStr,
		Tier:         tier,
		LatestHealth: latest,
		HealthSeries: healthSeries,
		Interfaces:   ifaceRows,
		VLANTraffic:  vlanRows,
		SSIDTraffic:  ssidRows,
	}, nil
}

func resolveRangeTier(rangeStr string) (tier string, since time.Time) {
	now := time.Now().UTC()
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "1h":
		return "raw", now.Add(-1 * time.Hour)
	case "6h":
		return "raw", now.Add(-6 * time.Hour)
	case "12h":
		return "raw", now.Add(-12 * time.Hour)
	case "7d":
		return "5m", now.Add(-7 * 24 * time.Hour)
	case "30d":
		return "1h", now.Add(-30 * 24 * time.Hour)
	default:
		return "raw", now.Add(-24 * time.Hour)
	}
}

func aggregateBreakdown(pts []store.InterfaceTrafficPoint, filterKind string, keyFn func(store.InterfaceTrafficPoint) (string, string)) []TrafficBreakdownRow {
	type acc struct {
		row    TrafficBreakdownRow
		lastTS time.Time
	}
	byKey := map[string]*acc{}
	for _, p := range pts {
		if filterKind != "" && p.Kind != filterKind {
			continue
		}
		k, label := keyFn(p)
		if k == "" {
			continue
		}
		a, ok := byKey[k]
		if !ok {
			a = &acc{
				row: TrafficBreakdownRow{
					Key:    k,
					Label:  label,
					Kind:   p.Kind,
					VLANID: p.VLANID,
					SSID:   p.SSID,
				},
			}
			byKey[k] = a
		}
		a.row.RXBytesSum += p.RXBytesSum
		a.row.TXBytesSum += p.TXBytesSum
		if p.RXBpsMax > a.row.PeakRXBps {
			a.row.PeakRXBps = p.RXBpsMax
		}
		if p.TXBpsMax > a.row.PeakTXBps {
			a.row.PeakTXBps = p.TXBpsMax
		}
		if !p.BucketTS.Before(a.lastTS) {
			if p.BucketTS.After(a.lastTS) {
				a.row.RXBps = p.RXBpsAvg
				a.row.TXBps = p.TXBpsAvg
				a.lastTS = p.BucketTS
			} else {
				a.row.RXBps += p.RXBpsAvg
				a.row.TXBps += p.TXBpsAvg
			}
			a.row.RXErrors = p.RXErrors
			a.row.TXErrors = p.TXErrors
		}
	}
	out := make([]TrafficBreakdownRow, 0, len(byKey))
	for _, a := range byKey {
		out = append(out, a.row)
	}
	sort.Slice(out, func(i, j int) bool {
		return (out[i].RXBytesSum + out[i].TXBytesSum) > (out[j].RXBytesSum + out[j].TXBytesSum)
	})
	return out
}

func classifyInterface(
	nodeID, ifname string,
	isGW bool,
	wanIfDevices map[string]bool,
	vifByNodeIf map[string]store.WirelessVIF,
	trunkPorts map[string]map[string]bool,
) (kind string, vlanID int, ssid string) {
	if isGW && (wanIfDevices[ifname] || strings.EqualFold(ifname, "wan") || strings.HasPrefix(strings.ToLower(ifname), "pppoe-wan")) {
		return "wan", 0, ""
	}
	if vif, ok := vifByNodeIf[nodeID+"|"+ifname]; ok {
		if strings.EqualFold(vif.Mode, "ap") {
			return "wifi", vif.VLANID, vif.SSID
		}
		return "trunk", vif.VLANID, vif.SSID
	}
	if trunkPorts[nodeID] != nil && trunkPorts[nodeID][strings.ToLower(ifname)] {
		return "trunk", 0, ""
	}
	// Dotted VLAN subinterface (e.g. br-lan.38 or eth0.20) — count on gateway for network-wide VLAN rollup.
	if dot := strings.LastIndexByte(ifname, '.'); dot > 0 {
		if vid, err := strconv.Atoi(ifname[dot+1:]); err == nil && vid > 0 && vid < 4095 {
			if isGW {
				return "vlan", vid, ""
			}
			return "other", vid, ""
		}
	}
	lower := strings.ToLower(ifname)
	if strings.HasPrefix(lower, "lan") || (strings.HasPrefix(lower, "eth") && !strings.Contains(lower, ".")) {
		return "wired", 0, ""
	}
	return "other", 0, ""
}

func buildTrunkPortMap(env store.EnvironmentSnapshot) map[string]map[string]bool {
	infraDevIDs := map[string]bool{}
	for _, td := range env.TopologyDevices {
		if td.Category == "infrastructure" {
			infraDevIDs[td.ID] = true
		}
	}
	adj := map[string][]string{}
	for _, l := range env.TopologyLinks {
		if l.Suppressed {
			continue
		}
		a := l.SourceKind + ":" + l.SourceID
		b := l.TargetKind + ":" + l.TargetID
		adj[a] = append(adj[a], b)
		adj[b] = append(adj[b], a)
	}
	reachesOtherNode := func(startInfraKey, originNodeKey string) bool {
		visited := map[string]bool{originNodeKey: true, startInfraKey: true}
		q := []string{startInfraKey}
		for len(q) > 0 {
			cur := q[0]
			q = q[1:]
			for _, nxt := range adj[cur] {
				if visited[nxt] {
					continue
				}
				if strings.HasPrefix(nxt, "node:") && nxt != originNodeKey {
					return true
				}
				visited[nxt] = true
				q = append(q, nxt)
			}
		}
		return false
	}

	trunkPorts := map[string]map[string]bool{}
	add := func(nodeID, port string) {
		if nodeID == "" || port == "" {
			return
		}
		if trunkPorts[nodeID] == nil {
			trunkPorts[nodeID] = map[string]bool{}
		}
		trunkPorts[nodeID][strings.ToLower(port)] = true
	}
	for _, l := range env.TopologyLinks {
		if l.Suppressed {
			continue
		}
		if l.SourceKind == "node" && l.TargetKind == "node" {
			add(l.SourceID, l.SourcePort)
			add(l.TargetID, l.TargetPort)
		} else if l.SourceKind == "node" && l.TargetKind == "topology_device" && infraDevIDs[l.TargetID] {
			if reachesOtherNode("topology_device:"+l.TargetID, "node:"+l.SourceID) {
				add(l.SourceID, l.SourcePort)
			}
		} else if l.TargetKind == "node" && l.SourceKind == "topology_device" && infraDevIDs[l.SourceID] {
			if reachesOtherNode("topology_device:"+l.SourceID, "node:"+l.TargetID) {
				add(l.TargetID, l.TargetPort)
			}
		}
	}
	return trunkPorts
}
