package devices

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// TrafficSample is emitted over SSE to clients actively viewing a selected device's live graph.
type TrafficSample struct {
	TS                    time.Time `json:"ts"`
	RXBps                 float64   `json:"rx_bps"` // download bits per second
	TXBps                 float64   `json:"tx_bps"` // upload bits per second
	RXPps                 float64   `json:"rx_pps"`
	TXPps                 float64   `json:"tx_pps"`
	TotalRXBytes          uint64    `json:"total_rx_bytes"`
	TotalTXBytes          uint64    `json:"total_tx_bytes"`
	Source                string    `json:"source"` // "iw_station", "nf_conntrack", "unavailable"
	GatewayNodeID         string    `json:"gateway_node_id,omitempty"`
	GatewayNodeName       string    `json:"gateway_node_name,omitempty"`
	GatewayTransport      string    `json:"gateway_transport,omitempty"`
	ConntrackAcctEnabled  *bool     `json:"conntrack_acct_enabled,omitempty"`
	FlowOffloadingEnabled *bool     `json:"flow_offloading_enabled,omitempty"`
	Notice                string    `json:"notice,omitempty"`
}

type deviceStream struct {
	mu     sync.Mutex
	subs   map[chan TrafficSample]struct{}
	cancel context.CancelFunc
}

// SubscribeTraffic starts (or joins) an on-demand live traffic sampler for deviceID.
// When the last subscriber disconnects, the router polling goroutine stops immediately.
func (svc *Service) SubscribeTraffic(ctx context.Context, deviceID string) (<-chan TrafficSample, func()) {
	ch := make(chan TrafficSample, 16)

	svc.streamMu.Lock()
	ds, exists := svc.streams[deviceID]
	if !exists {
		streamCtx, cancel := context.WithCancel(context.Background())
		ds = &deviceStream{
			subs:   make(map[chan TrafficSample]struct{}),
			cancel: cancel,
		}
		svc.streams[deviceID] = ds
		go svc.runTrafficLoop(streamCtx, deviceID, ds)
	}
	ds.mu.Lock()
	ds.subs[ch] = struct{}{}
	ds.mu.Unlock()
	svc.streamMu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			svc.streamMu.Lock()
			defer svc.streamMu.Unlock()
			ds.mu.Lock()
			delete(ds.subs, ch)
			remaining := len(ds.subs)
			ds.mu.Unlock()
			close(ch)
			if remaining == 0 {
				ds.cancel()
				delete(svc.streams, deviceID)
			}
		})
	}

	go func() {
		<-ctx.Done()
		unsub()
	}()

	return ch, unsub
}

func (svc *Service) runTrafficLoop(ctx context.Context, deviceID string, ds *deviceStream) {
	pollSec := 2
	if cfg, err := svc.store.GetDeviceSettings(ctx); err == nil && cfg.TrafficPollSec >= 1 {
		pollSec = cfg.TrafficPollSec
	}

	var (
		hasPrev bool
		prevTS  time.Time
		prevRX  uint64
		prevTX  uint64
		prevRXP uint64
		prevTXP uint64
	)

	broadcast := func(sample TrafficSample) {
		ds.mu.Lock()
		for ch := range ds.subs {
			select {
			case ch <- sample:
			default:
			}
		}
		ds.mu.Unlock()
	}

	sampleOnce := func() {
		sample := svc.collectTrafficSample(ctx, deviceID, &hasPrev, &prevTS, &prevRX, &prevTX, &prevRXP, &prevTXP)
		broadcast(sample)
	}

	// Emit an initial sample immediately so the UI shows capability/status right away.
	sampleOnce()

	ticker := time.NewTicker(time.Duration(pollSec) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sampleOnce()
		}
	}
}

func (svc *Service) collectTrafficSample(
	ctx context.Context,
	deviceID string,
	hasPrev *bool,
	prevTS *time.Time,
	prevRX, prevTX, prevRXP, prevTXP *uint64,
) TrafficSample {
	now := time.Now().UTC()
	sample := TrafficSample{
		TS:     now,
		Source: "unavailable",
	}

	dev, err := svc.store.GetDevice(ctx, deviceID)
	if err != nil {
		sample.Notice = "Device not found"
		return sample
	}
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		sample.Notice = "Environment unavailable"
		return sample
	}

	nodeByID := map[string]store.Node{}
	var gateway *store.Node
	for i := range env.Nodes {
		n := env.Nodes[i]
		nodeByID[n.ID] = n
		role := n.RoleOverride
		if role == "" && n.Facts != nil {
			role = n.Facts.InferredRole
		}
		if strings.EqualFold(role, "gateway") && gateway == nil {
			gateway = &env.Nodes[i]
		}
	}
	if gateway == nil && len(env.Nodes) > 0 {
		gateway = &env.Nodes[0]
	}

	if gateway != nil {
		sample.GatewayNodeID = gateway.ID
		sample.GatewayNodeName = gateway.DisplayName
		sample.GatewayTransport = string(gateway.Transport)
		if gateway.Facts != nil {
			sample.ConntrackAcctEnabled = gateway.Facts.NFConntrackAcct
			sample.FlowOffloadingEnabled = gateway.Facts.FlowOffloading
		}
	}

	var totalRX, totalTX, totalRXP, totalTXP uint64
	var anySuccess bool
	var wiredIPs []string
	var source string

	// For 2-second live streaming, prefer real-time per-packet counters (iw_station / nf_conntrack)
	// because nlbwmon flushes its in-memory table on a 30s refresh_interval (ideal for 30s historical
	// rollups, but flat/zero between flushes on a 2s live graph). Fall back to nlbwmon if needed.
	for _, iface := range dev.Interfaces {
		if iface.ConnectionType == "wireless" && iface.NodeID != "" && iface.InterfaceName != "" {
			apNode, ok := nodeByID[iface.NodeID]
			if ok && apNode.Transport == "ssh" {
				if creds, cErr := svc.store.GetNodeCredentials(ctx, apNode.ID); cErr == nil {
					if c, sErr := svc.ssh.SampleWirelessStationTraffic(ctx, apNode, creds, iface.InterfaceName, iface.MAC); sErr == nil {
						totalRX += c.RXBytes
						totalTX += c.TXBytes
						totalRXP += c.RXPackets
						totalTXP += c.TXPackets
						anySuccess = true
						source = "iw_station"
						continue
					}
				}
			}
		}
		for _, a := range iface.Addresses {
			if a.IPAddress != "" && a.IPVersion == 4 {
				wiredIPs = append(wiredIPs, a.IPAddress)
			}
		}
	}

	// Sample wired / routed traffic via gateway conntrack when applicable.
	if len(wiredIPs) > 0 && gateway != nil && gateway.Transport == "ssh" {
		if sample.ConntrackAcctEnabled != nil && !*sample.ConntrackAcctEnabled {
			if !anySuccess {
				sample.Notice = "net.netfilter.nf_conntrack_acct is disabled on " + gateway.DisplayName + ". Enable it to view live wired traffic."
			}
		} else {
			if creds, cErr := svc.store.GetNodeCredentials(ctx, gateway.ID); cErr == nil {
				if c, sErr := svc.ssh.SampleConntrackTraffic(ctx, *gateway, creds, wiredIPs); sErr == nil {
					totalRX += c.RXBytes
					totalTX += c.TXBytes
					totalRXP += c.RXPackets
					totalTXP += c.TXPackets
					anySuccess = true
					if source == "" {
						source = "nf_conntrack"
					} else {
						source = "iw_station+nf_conntrack"
					}
				}
			}
		}
	}

	// Fallback to nlbwmon on the gateway if real-time iw_station/conntrack counters weren't available.
	if !anySuccess && gateway != nil && gateway.Transport == "ssh" {
		if st := svc.GetUsageTrackerStatus(ctx, false); st.ActiveSource == "nlbwmon" {
			macSet := make(map[string]bool, len(dev.Interfaces))
			ipSet := make(map[string]bool)
			for _, iface := range dev.Interfaces {
				if m := strings.ToLower(strings.TrimSpace(iface.MAC)); m != "" {
					macSet[m] = true
				}
				for _, a := range iface.Addresses {
					if ip := strings.TrimSpace(a.IPAddress); ip != "" {
						ipSet[ip] = true
					}
				}
			}
			if entries, nErr := svc.queryNLBWOnGateway(ctx, *gateway); nErr == nil {
				for _, e := range entries {
					if (e.MAC != "" && macSet[e.MAC]) || (e.IP != "" && ipSet[e.IP]) {
						totalRX += e.RXBytes
						totalTX += e.TXBytes
						totalRXP += e.RXPkts
						totalTXP += e.TXPkts
						anySuccess = true
						source = "nlbwmon"
					}
				}
			}
		}
	}

	if !anySuccess {
		if sample.Notice == "" {
			sample.Notice = "Live traffic counters unavailable for this device (device may be offline or gateway SSH unreachable)."
		}
		return sample
	}

	sample.Source = source
	sample.TotalRXBytes = totalRX
	sample.TotalTXBytes = totalTX

	if *hasPrev {
		dt := now.Sub(*prevTS).Seconds()
		if dt > 0.2 {
			var dRX, dTX, dRXP, dTXP uint64
			if totalRX >= *prevRX {
				dRX = totalRX - *prevRX
			}
			if totalTX >= *prevTX {
				dTX = totalTX - *prevTX
			}
			if totalRXP >= *prevRXP {
				dRXP = totalRXP - *prevRXP
			}
			if totalTXP >= *prevTXP {
				dTXP = totalTXP - *prevTXP
			}
			sample.RXBps = float64(dRX*8) / dt
			sample.TXBps = float64(dTX*8) / dt
			sample.RXPps = float64(dRXP) / dt
			sample.TXPps = float64(dTXP) / dt
		}
	}

	*hasPrev = true
	*prevTS = now
	*prevRX = totalRX
	*prevTX = totalTX
	*prevRXP = totalRXP
	*prevTXP = totalTXP

	if sample.FlowOffloadingEnabled != nil && *sample.FlowOffloadingEnabled && strings.Contains(source, "nf_conntrack") {
		sample.Notice = "OpenWRT Flow Offloading is enabled on " + sample.GatewayNodeName + "; offloaded wired flows may bypass netfilter byte counters."
	}

	return sample
}
