package wifi

import (
	"context"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
)

// HealthResponse is returned by GET /api/v1/wifi/health.
type HealthResponse struct {
	Range           string                     `json:"range"`
	GeneratedAt     time.Time                  `json:"generated_at"`
	Radios          []RadioHealthSummary       `json:"radios"`
	History         []store.WiFiRadioMetric    `json:"history"`
	RoamingEvents   []store.WiFiRoamingEvent   `json:"roaming_events"`
	RoamingSSIDs    []SSIDRoamingSummary       `json:"roaming_ssids"`
	Recommendations []Recommendation           `json:"recommendations"`
	Neighbors       []collector.WiFiNeighborAP `json:"neighbors"`
	OwnAPSignals    []collector.WiFiNeighborAP `json:"own_ap_signals"`
	LastScanAt      *time.Time                 `json:"last_scan_at,omitempty"`
}

type surveyPrev struct {
	active uint64
	busy   uint64
	rx     uint64
	tx     uint64
}

// Service collects periodic Wi-Fi RF health metrics, caches on-demand neighbor scans,
// and computes Channel, TX Power, and 802.11r/k/v recommendations.
type Service struct {
	store  *store.Store
	ssh    *collector.SSHAdapter
	logger *slog.Logger

	mu                sync.RWMutex
	prevSurvey        map[string]surveyPrev // key: nodeID|radioName
	supportedChannels map[string][]int      // key: nodeID|radioName
	neighbors         []collector.WiFiNeighborAP
	ownAPSignals      []collector.WiFiNeighborAP
	lastScanAt        *time.Time
}

// NewService creates the Wi-Fi Health & RF Advisor service.
func NewService(s *store.Store, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:             s,
		ssh:               collector.NewSSHAdapter(),
		logger:            logger,
		prevSurvey:        make(map[string]surveyPrev),
		supportedChannels: make(map[string][]int),
		neighbors:         []collector.WiFiNeighborAP{},
		ownAPSignals:      []collector.WiFiNeighborAP{},
	}
}

// StartBackgroundPolling runs a 60-second background RF survey loop and daily retention pruning.
func (svc *Service) StartBackgroundPolling(ctx context.Context) {
	go func() {
		// Short initial delay so startup stays fast, then poll immediately.
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
			svc.PollOnce(ctx)
		}

		ticker := time.NewTicker(60 * time.Second)
		pruneTicker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		defer pruneTicker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				svc.PollOnce(ctx)
			case <-pruneTicker.C:
				now := time.Now().UTC()
				_ = svc.store.PruneWiFiRadioMetrics(ctx, now.Add(-7*24*time.Hour))
				_ = svc.store.PruneWiFiRoamingEvents(ctx, now.Add(-30*24*time.Hour))
			}
		}
	}()
}

// PollOnce collects live RF survey & `iw info` telemetry from all SSH-connected AP nodes.
func (svc *Service) PollOnce(ctx context.Context) int {
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return 0
	}
	devs, _, _ := svc.store.ListDevices(ctx, store.DeviceFilter{IncludeArchived: false})

	// Build client signal aggregates per (nodeID, radioName) via VIF ifname mapping.
	// Prefer an active AP interface per radio, falling back to a mesh interface so mesh-only radios
	// still report live RF survey, noise floor, airtime busy %, and TX power.
	vifToRadio := map[string]string{} // nodeID|ifname -> radioName
	radioIfname := map[string]string{}
	radioIfIsAP := map[string]bool{}
	for _, v := range env.WirelessVIFs {
		mode := strings.ToLower(v.Mode)
		if v.Disabled || v.Ifname == "" || (mode != "ap" && mode != "mesh") {
			continue
		}
		vifToRadio[v.NodeID+"|"+v.Ifname] = v.RadioName
		rk := v.NodeID + "|" + v.RadioName
		if _, exists := radioIfname[rk]; !exists || (mode == "ap" && !radioIfIsAP[rk]) {
			radioIfname[rk] = v.Ifname
			radioIfIsAP[rk] = (mode == "ap")
		}
	}
	ifnamesByNode := map[string][]string{}
	seenIf := map[string]bool{}
	for rk, ifn := range radioIfname {
		nodeID := strings.SplitN(rk, "|", 2)[0]
		if !seenIf[nodeID+"|"+ifn] {
			seenIf[nodeID+"|"+ifn] = true
			ifnamesByNode[nodeID] = append(ifnamesByNode[nodeID], ifn)
		}
	}

	type sigAgg struct {
		count     int
		sigSum    float64
		sigCount  int
		weakCount int
	}
	clientsByRadio := map[string]*sigAgg{}
	for _, d := range devs {
		for _, iface := range d.Interfaces {
			if iface.Status != "online" || iface.ConnectionType != "wireless" || iface.NodeID == "" {
				continue
			}
			rName := vifToRadio[iface.NodeID+"|"+iface.InterfaceName]
			if rName == "" {
				continue
			}
			rk := iface.NodeID + "|" + rName
			agg := clientsByRadio[rk]
			if agg == nil {
				agg = &sigAgg{}
				clientsByRadio[rk] = agg
			}
			agg.count++
			if iface.SignalDBm < 0 {
				agg.sigSum += float64(iface.SignalDBm)
				agg.sigCount++
				if iface.SignalDBm < -75 {
					agg.weakCount++
				}
			}
		}
	}

	radioByKey := map[string]store.WirelessRadio{}
	for _, r := range env.WirelessRadios {
		radioByKey[r.NodeID+"|"+r.Name] = r
	}

	now := time.Now().UTC().Truncate(time.Minute)
	collected := 0

	for _, node := range env.Nodes {
		if node.Transport != "ssh" {
			continue
		}
		ifnames := ifnamesByNode[node.ID]
		if len(ifnames) == 0 {
			continue
		}
		creds, cErr := svc.store.GetNodeCredentials(ctx, node.ID)
		if cErr != nil {
			continue
		}
		pollCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		snaps, sErr := svc.ssh.CollectWiFiRFHealth(pollCtx, node, creds, ifnames)
		cancel()
		if sErr != nil {
			continue
		}

		for _, snap := range snaps {
			rName := vifToRadio[node.ID+"|"+snap.Ifname]
			if rName == "" {
				continue
			}
			rk := node.ID + "|" + rName
			rad := radioByKey[rk]
			if len(snap.SupportedChannels) > 0 {
				svc.mu.Lock()
				svc.supportedChannels[rk] = snap.SupportedChannels
				svc.mu.Unlock()
			}

			busyPct, rxPct, txPct := svc.computeSurveyUtil(rk, snap.Survey)
			ch := rad.Channel
			if snap.Info.Channel != "" {
				ch = snap.Info.Channel
			}
			width := rad.ChannelWidth
			if snap.Info.ChannelWidth != "" {
				width = snap.Info.ChannelWidth
			}
			txPow := rad.TXPowerDBm
			if snap.Info.TXPowerDBm > 0 {
				txPow = snap.Info.TXPowerDBm
			}

			var cCount, weakCount int
			var avgSig float64
			if agg := clientsByRadio[rk]; agg != nil {
				cCount = agg.count
				weakCount = agg.weakCount
				if agg.sigCount > 0 {
					avgSig = math.Round((agg.sigSum/float64(agg.sigCount))*10) / 10
				}
			}

			pt := store.WiFiRadioMetric{
				NodeID:          node.ID,
				RadioName:       rName,
				Ifname:          snap.Ifname,
				Band:            rad.Band,
				Channel:         ch,
				ChannelWidth:    width,
				TXPowerDBm:      txPow,
				NoiseDBm:        snap.Survey.NoiseDBm,
				BusyPct:         busyPct,
				RXBusyPct:       rxPct,
				TXBusyPct:       txPct,
				ClientCount:     cCount,
				AvgSignalDBm:    avgSig,
				WeakClientCount: weakCount,
				BucketTS:        now,
			}
			if err := svc.store.InsertWiFiRadioMetric(ctx, pt); err == nil {
				collected++
			}
		}
	}
	return collected
}

func (svc *Service) computeSurveyUtil(key string, cur collector.IWSurveySample) (busyPct, rxPct, txPct float64) {
	if cur.ActiveTimeMS == 0 {
		return 0, 0, 0
	}
	svc.mu.Lock()
	prev, hasPrev := svc.prevSurvey[key]
	svc.prevSurvey[key] = surveyPrev{
		active: cur.ActiveTimeMS,
		busy:   cur.BusyTimeMS,
		rx:     cur.RXTimeMS,
		tx:     cur.TXTimeMS,
	}
	svc.mu.Unlock()

	var dActive, dBusy, dRX, dTX uint64
	if hasPrev && cur.ActiveTimeMS > prev.active && cur.BusyTimeMS >= prev.busy {
		dActive = cur.ActiveTimeMS - prev.active
		dBusy = cur.BusyTimeMS - prev.busy
		if cur.RXTimeMS >= prev.rx {
			dRX = cur.RXTimeMS - prev.rx
		}
		if cur.TXTimeMS >= prev.tx {
			dTX = cur.TXTimeMS - prev.tx
		}
	} else {
		// First sample since startup: use cumulative survey ratio.
		dActive = cur.ActiveTimeMS
		dBusy = cur.BusyTimeMS
		dRX = cur.RXTimeMS
		dTX = cur.TXTimeMS
	}
	if dActive == 0 {
		return 0, 0, 0
	}
	clampPct := func(num, den uint64) float64 {
		v := (float64(num) / float64(den)) * 100.0
		if v < 0 {
			v = 0
		}
		if v > 100 {
			v = 100
		}
		return math.Round(v*10) / 10
	}
	return clampPct(dBusy, dActive), clampPct(dRX, dActive), clampPct(dTX, dActive)
}

// ScanNeighbors triggers an explicit on-demand neighbor Wi-Fi scan across SSH AP nodes.
func (svc *Service) ScanNeighbors(ctx context.Context) ([]collector.WiFiNeighborAP, error) {
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return nil, err
	}
	nodeNameByID := map[string]string{}
	for _, n := range env.Nodes {
		nodeNameByID[n.ID] = n.DisplayName
	}
	type ownInfo struct {
		nodeID   string
		nodeName string
	}
	ownBSSIDs := map[string]ownInfo{}
	ownSSIDs := map[string]bool{}
	ifnamesByNode := map[string][]string{}
	seenRadio := map[string]bool{}
	for _, v := range env.WirelessVIFs {
		if v.BSSID != "" {
			ownBSSIDs[strings.ToLower(v.BSSID)] = ownInfo{
				nodeID:   v.NodeID,
				nodeName: nodeNameByID[v.NodeID],
			}
		}
		if s := strings.TrimSpace(v.SSID); s != "" {
			ownSSIDs[strings.ToLower(s)] = true
		}
		mode := strings.ToLower(v.Mode)
		if v.Disabled || v.Ifname == "" || (mode != "ap" && mode != "mesh") {
			continue
		}
		rk := v.NodeID + "|" + v.RadioName
		if !seenRadio[rk] {
			seenRadio[rk] = true
			ifnamesByNode[v.NodeID] = append(ifnamesByNode[v.NodeID], v.Ifname)
		}
	}

	// Pass 1: run scans across all SSH nodes and collect every node's live wireless BSSIDs from `iw dev`
	// BEFORE classifying scanned APs, so every own AP is recognized accurately by BSSID.
	type nodeScanResult struct {
		nodeID string
		nbs    []collector.WiFiNeighborAP
	}
	var rawScans []nodeScanResult
	for _, node := range env.Nodes {
		if node.Transport != "ssh" {
			continue
		}
		ifnames := ifnamesByNode[node.ID]
		if len(ifnames) == 0 {
			continue
		}
		creds, cErr := svc.store.GetNodeCredentials(ctx, node.ID)
		if cErr != nil {
			continue
		}
		scanCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		nbs, localBSSIDs, sErr := svc.ssh.ScanWiFiNeighbors(scanCtx, node, creds, ifnames)
		cancel()
		if sErr != nil {
			continue
		}
		for _, mac := range localBSSIDs {
			ownBSSIDs[strings.ToLower(mac)] = ownInfo{
				nodeID:   node.ID,
				nodeName: node.DisplayName,
			}
		}
		rawScans = append(rawScans, nodeScanResult{nodeID: node.ID, nbs: nbs})
	}

	// Pass 2: separate own OpenWRT APs (inter-AP RSSI matrix) from true external neighboring APs.
	allExternal := make([]collector.WiFiNeighborAP, 0)
	allOwn := make([]collector.WiFiNeighborAP, 0)
	bestOwnByPair := map[string]collector.WiFiNeighborAP{}
	for _, res := range rawScans {
		for _, nb := range res.nbs {
			if own, isOwn := ownBSSIDs[strings.ToLower(nb.BSSID)]; isOwn {
				if own.nodeID == res.nodeID {
					continue // ignore self
				}
				nb.IsOwnAP = true
				nb.PeerNodeID = own.nodeID
				nb.PeerNodeName = own.nodeName
				pairKey := res.nodeID + "|" + own.nodeID + "|" + nb.Band
				if prev, ok := bestOwnByPair[pairKey]; !ok || nb.SignalDBm > prev.SignalDBm {
					bestOwnByPair[pairKey] = nb
				}
				continue
			}
			// Fallback: if an own AP node was temporarily unreachable during the scan, avoid classifying
			// our own SSIDs as external neighbors.
			if nb.SSID != "" && ownSSIDs[strings.ToLower(strings.TrimSpace(nb.SSID))] {
				continue
			}
			allExternal = append(allExternal, nb)
		}
	}
	for _, nb := range bestOwnByPair {
		allOwn = append(allOwn, nb)
	}

	sort.Slice(allExternal, func(i, j int) bool {
		if allExternal[i].SignalDBm != allExternal[j].SignalDBm {
			return allExternal[i].SignalDBm > allExternal[j].SignalDBm
		}
		return allExternal[i].Channel < allExternal[j].Channel
	})
	sort.Slice(allOwn, func(i, j int) bool {
		if allOwn[i].SignalDBm != allOwn[j].SignalDBm {
			return allOwn[i].SignalDBm > allOwn[j].SignalDBm
		}
		return allOwn[i].NodeName < allOwn[j].NodeName
	})

	now := time.Now().UTC()
	svc.mu.Lock()
	svc.neighbors = allExternal
	svc.ownAPSignals = allOwn
	svc.lastScanAt = &now
	svc.mu.Unlock()
	return allExternal, nil
}

// GetHealth builds the complete Wi-Fi Health, Roaming Log, and RF/802.11r Advisor payload.
func (svc *Service) GetHealth(ctx context.Context, rangeStr string) (HealthResponse, error) {
	now := time.Now().UTC()
	dur := 24 * time.Hour
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "1h":
		dur = time.Hour
	case "6h":
		dur = 6 * time.Hour
	case "12h":
		dur = 12 * time.Hour
	case "7d":
		dur = 7 * 24 * time.Hour
	default:
		rangeStr = "24h"
	}
	since := now.Add(-dur)

	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return HealthResponse{}, err
	}
	history, _ := svc.store.QueryWiFiRadioMetrics(ctx, since)
	roaming, _ := svc.store.ListWiFiRoamingEvents(ctx, now.Add(-7*24*time.Hour), 100)

	nodeNames := map[string]string{}
	for _, n := range env.Nodes {
		nodeNames[n.ID] = n.DisplayName
	}

	latestByRadio := map[string]store.WiFiRadioMetric{}
	for _, m := range history {
		latestByRadio[m.NodeID+"|"+m.RadioName] = m
	}

	meshIDByRadio := map[string]string{}
	for _, v := range env.WirelessVIFs {
		if !v.Disabled && strings.ToLower(v.Mode) == "mesh" {
			mid := strings.TrimSpace(v.MeshID)
			if mid == "" {
				mid = strings.TrimSpace(v.SSID)
			}
			if mid == "" {
				mid = "mesh"
			}
			meshIDByRadio[v.NodeID+"|"+v.RadioName] = mid
		}
	}

	svc.mu.RLock()
	supCopy := make(map[string][]int, len(svc.supportedChannels))
	for k, v := range svc.supportedChannels {
		supCopy[k] = append([]int(nil), v...)
	}
	svc.mu.RUnlock()

	summaries := make([]RadioHealthSummary, 0, len(env.WirelessRadios))
	for _, r := range env.WirelessRadios {
		rk := r.NodeID + "|" + r.Name
		mid := meshIDByRadio[rk]
		sum := RadioHealthSummary{
			NodeID:            r.NodeID,
			NodeName:          nodeNames[r.NodeID],
			RadioName:         r.Name,
			Band:              r.Band,
			Channel:           r.Channel,
			ChannelWidth:      r.ChannelWidth,
			TXPowerDBm:        r.TXPowerDBm,
			IsMesh:            mid != "",
			MeshID:            mid,
			SupportedChannels: supCopy[rk],
			Disabled:          r.Disabled,
		}
		if latest, ok := latestByRadio[rk]; ok {
			sum.HasTelemetry = true
			sum.Ifname = latest.Ifname
			if latest.Channel != "" {
				sum.Channel = latest.Channel
			}
			if latest.ChannelWidth != "" {
				sum.ChannelWidth = latest.ChannelWidth
			}
			if latest.TXPowerDBm > 0 {
				sum.TXPowerDBm = latest.TXPowerDBm
			}
			sum.NoiseDBm = latest.NoiseDBm
			sum.BusyPct = latest.BusyPct
			sum.RXBusyPct = latest.RXBusyPct
			sum.TXBusyPct = latest.TXBusyPct
			sum.ClientCount = latest.ClientCount
			sum.AvgSignalDBm = latest.AvgSignalDBm
			sum.WeakClientCount = latest.WeakClientCount
			sum.UpdatedAt = latest.BucketTS.UTC().Format(time.RFC3339)
		}
		summaries = append(summaries, sum)
	}

	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].NodeName != summaries[j].NodeName {
			return strings.ToLower(summaries[i].NodeName) < strings.ToLower(summaries[j].NodeName)
		}
		return summaries[i].Band < summaries[j].Band
	})

	svc.mu.RLock()
	nbs := append([]collector.WiFiNeighborAP(nil), svc.neighbors...)
	ownPeers := append([]collector.WiFiNeighborAP(nil), svc.ownAPSignals...)
	lastScan := svc.lastScanAt
	svc.mu.RUnlock()

	recs := AnalyzeWiFiHealth(summaries, env.WirelessVIFs, nodeNames, nbs, ownPeers)
	if silencedMap, sErr := svc.store.ListSilencedWiFiRecommendations(ctx); sErr == nil && len(silencedMap) > 0 {
		for i := range recs {
			if s, ok := silencedMap[recs[i].ID]; ok {
				recs[i].Silenced = true
				recs[i].SilencedReason = s.Reason
				recs[i].SilencedAt = s.SilencedAt.UTC().Format(time.RFC3339)
			}
		}
	}

	roamingSSIDs := summarizeSSIDRoaming(env.WirelessVIFs, env.WirelessRadios, nodeNames)
	return HealthResponse{
		Range:           rangeStr,
		GeneratedAt:     now,
		Radios:          summaries,
		History:         history,
		RoamingEvents:   roaming,
		RoamingSSIDs:    roamingSSIDs,
		Recommendations: recs,
		Neighbors:       nbs,
		OwnAPSignals:    ownPeers,
		LastScanAt:      lastScan,
	}, nil
}
