package devices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// NLBWEntry is a single aggregated record parsed from OpenWRT `nlbw -c json`.
type NLBWEntry struct {
	MAC     string
	IP      string
	RXBytes uint64
	TXBytes uint64
	RXPkts  uint64
	TXPkts  uint64
}

// UsageTrackerStatus reports whether router-native nlbwmon is active or falling back.
type UsageTrackerStatus struct {
	GatewayNodeID    string `json:"gateway_node_id,omitempty"`
	GatewayNodeName  string `json:"gateway_node_name,omitempty"`
	GatewayTransport string `json:"gateway_transport,omitempty"`
	NLBWMonInstalled bool   `json:"nlbwmon_installed"`
	NLBWMonRunning   bool   `json:"nlbwmon_running"`
	ActiveSource     string `json:"active_source"` // "nlbwmon" | "fallback" | "unavailable"
	CanInstall       bool   `json:"can_install"`
	TrackedDevices   int    `json:"tracked_devices"`
	PollIntervalSec  int    `json:"poll_interval_sec"`
	InstallCommand   string `json:"install_command"`
}

// UsageInstallResult reports the result of a confirmed one-click nlbwmon install on the gateway router.
type UsageInstallResult struct {
	Installed bool               `json:"installed"`
	Running   bool               `json:"running"`
	Output    string             `json:"output"`
	Status    UsageTrackerStatus `json:"status"`
}

// DeviceTrafficHistoryResponse is returned by GET /api/v1/devices/{id}/traffic/history.
type DeviceTrafficHistoryResponse struct {
	DeviceID      string                     `json:"device_id"`
	Range         string                     `json:"range"`
	Tier          string                     `json:"tier"`
	GeneratedAt   time.Time                  `json:"generated_at"`
	ActiveSource  string                     `json:"active_source"`
	TotalRXBytes  int64                      `json:"total_rx_bytes"`
	TotalTXBytes  int64                      `json:"total_tx_bytes"`
	PeakRXBps     float64                    `json:"peak_rx_bps"`
	PeakTXBps     float64                    `json:"peak_tx_bps"`
	TrackerStatus UsageTrackerStatus         `json:"tracker_status"`
	Series        []store.DeviceTrafficPoint `json:"series"`
}

// ParseNLBWJSON parses OpenWRT `nlbw -c json` output into structured per-MAC/IP byte & packet counters.
func ParseNLBWJSON(raw string) ([]NLBWEntry, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("empty nlbw output")
	}
	var payload struct {
		Columns []string `json:"columns"`
		Data    [][]any  `json:"data"`
	}
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return nil, fmt.Errorf("parse nlbw json: %w", err)
	}
	colIdx := make(map[string]int, len(payload.Columns))
	for i, c := range payload.Columns {
		colIdx[strings.ToLower(strings.TrimSpace(c))] = i
	}
	macIdx, hasMAC := colIdx["mac"]
	ipIdx, hasIP := colIdx["ip"]
	rxBIdx, hasRXB := colIdx["rx_bytes"]
	txBIdx, hasTXB := colIdx["tx_bytes"]
	rxPIdx, hasRXP := colIdx["rx_pkts"]
	txPIdx, hasTXP := colIdx["tx_pkts"]
	if !hasRXB || !hasTXB {
		return nil, errors.New("nlbw json missing rx_bytes/tx_bytes columns")
	}

	out := make([]NLBWEntry, 0, len(payload.Data))
	for _, row := range payload.Data {
		var e NLBWEntry
		if hasMAC && macIdx < len(row) {
			if s, ok := row[macIdx].(string); ok {
				s = strings.ToLower(strings.TrimSpace(s))
				if s != "" && s != "00:00:00:00:00:00" {
					e.MAC = s
				}
			}
		}
		if hasIP && ipIdx < len(row) {
			if s, ok := row[ipIdx].(string); ok {
				e.IP = strings.TrimSpace(s)
			}
		}
		if e.MAC == "" && e.IP == "" {
			continue
		}
		if rxBIdx < len(row) {
			e.RXBytes = anyToUint64(row[rxBIdx])
		}
		if txBIdx < len(row) {
			e.TXBytes = anyToUint64(row[txBIdx])
		}
		if hasRXP && rxPIdx < len(row) {
			e.RXPkts = anyToUint64(row[rxPIdx])
		}
		if hasTXP && txPIdx < len(row) {
			e.TXPkts = anyToUint64(row[txPIdx])
		}
		out = append(out, e)
	}
	return out, nil
}

func anyToUint64(v any) uint64 {
	switch x := v.(type) {
	case float64:
		if x > 0 {
			return uint64(x)
		}
	case int64:
		if x > 0 {
			return uint64(x)
		}
	case json.Number:
		if n, err := x.Int64(); err == nil && n > 0 {
			return uint64(n)
		}
	case string:
		if n, err := strconv.ParseUint(strings.TrimSpace(x), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func (svc *Service) findGatewayNode(ctx context.Context) (*store.Node, store.EnvironmentSnapshot, error) {
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return nil, env, err
	}
	var gateway *store.Node
	for i := range env.Nodes {
		n := env.Nodes[i]
		role := n.RoleOverride
		if role == "" && n.Facts != nil {
			role = n.Facts.InferredRole
		}
		if strings.EqualFold(role, "gateway") {
			gateway = &env.Nodes[i]
			break
		}
	}
	if gateway == nil && len(env.Nodes) > 0 {
		gateway = &env.Nodes[0]
	}
	return gateway, env, nil
}

// GetUsageTrackerStatus inspects the primary OpenWRT gateway (cached for 60s unless forceRefresh is true)
// to report whether nlbwmon is installed and running.
func (svc *Service) GetUsageTrackerStatus(ctx context.Context, forceRefresh bool) UsageTrackerStatus {
	svc.usageMu.Lock()
	if !forceRefresh && svc.usageStatusCheckedAt != (time.Time{}) && time.Since(svc.usageStatusCheckedAt) < 60*time.Second {
		cached := svc.usageStatus
		svc.usageMu.Unlock()
		cached.TrackedDevices = svc.store.CountTrackedUsageDevices(ctx)
		return cached
	}
	svc.usageMu.Unlock()

	status := UsageTrackerStatus{
		ActiveSource:    "unavailable",
		PollIntervalSec: 30,
		InstallCommand:  "opkg update && opkg install nlbwmon && /etc/init.d/nlbwmon enable && /etc/init.d/nlbwmon start",
	}

	gateway, _, err := svc.findGatewayNode(ctx)
	if err != nil || gateway == nil {
		return status
	}

	status.GatewayNodeID = gateway.ID
	status.GatewayNodeName = gateway.DisplayName
	status.GatewayTransport = string(gateway.Transport)
	status.CanInstall = gateway.Transport == "ssh"
	status.ActiveSource = "fallback"
	status.TrackedDevices = svc.store.CountTrackedUsageDevices(ctx)

	if gateway.Transport == "ssh" {
		if creds, cErr := svc.store.GetNodeCredentials(ctx, gateway.ID); cErr == nil {
			probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			cmd := `INSTALLED=0; RUNNING=0; command -v nlbw >/dev/null 2>&1 && INSTALLED=1; (pgrep -x nlbwmon >/dev/null 2>&1 || /etc/init.d/nlbwmon running >/dev/null 2>&1) && RUNNING=1; echo "INSTALLED=$INSTALLED RUNNING=$RUNNING"`
			if out, runErr := svc.ssh.RunCommand(probeCtx, *gateway, creds, cmd); runErr == nil {
				status.NLBWMonInstalled = strings.Contains(out, "INSTALLED=1")
				status.NLBWMonRunning = strings.Contains(out, "RUNNING=1")
				if status.NLBWMonInstalled && status.NLBWMonRunning {
					status.ActiveSource = "nlbwmon"
				}
			}
		}
	}

	svc.usageMu.Lock()
	svc.usageStatus = status
	svc.usageStatusCheckedAt = time.Now()
	svc.usageMu.Unlock()
	return status
}

// InstallNLBWMon installs, enables, and starts nlbwmon on the primary OpenWRT gateway over SSH
// (supporting both opkg and apk on OpenWRT 24.10+/25.x) and triggers an immediate usage collection tick.
func (svc *Service) InstallNLBWMon(ctx context.Context) (UsageInstallResult, error) {
	gateway, _, err := svc.findGatewayNode(ctx)
	if err != nil {
		return UsageInstallResult{}, err
	}
	if gateway == nil {
		return UsageInstallResult{}, errors.New("no OpenWRT gateway node registered")
	}
	if gateway.Transport != "ssh" {
		return UsageInstallResult{}, fmt.Errorf("gateway node %q uses %s transport; SSH is required for package installation", gateway.DisplayName, gateway.Transport)
	}
	creds, err := svc.store.GetNodeCredentials(ctx, gateway.ID)
	if err != nil {
		return UsageInstallResult{}, fmt.Errorf("load gateway credentials: %w", err)
	}

	installCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	// Supports both classic OpenWRT opkg and newer OpenWRT apk package managers,
	// and ensures nlbwmon tracks all RFC 1918 LAN VLAN subnets.
	script := `set -e
if command -v opkg >/dev/null 2>&1; then
  opkg update
  opkg install nlbwmon
elif command -v apk >/dev/null 2>&1; then
  apk update
  apk add nlbwmon
else
  echo "Neither opkg nor apk found on router" >&2
  exit 1
fi
if command -v uci >/dev/null 2>&1 && uci -q get nlbwmon.@nlbwmon[0] >/dev/null 2>&1; then
  for net in 192.168.0.0/16 10.0.0.0/8 172.16.0.0/12; do
    uci -q get nlbwmon.@nlbwmon[0].local_network 2>/dev/null | grep -q "$net" || uci add_list nlbwmon.@nlbwmon[0].local_network="$net"
  done
  # Increase Netlink receive buffer (default 512 KB overflows with ENOBUFS on busy gateways).
  uci set nlbwmon.@nlbwmon[0].netlink_buffer_size='2097152'
  uci commit nlbwmon
fi
sysctl -w net.core.rmem_max=4194304 >/dev/null 2>&1 || true
mkdir -p /etc/sysctl.d
grep -q '^net.core.rmem_max=' /etc/sysctl.d/99-wrtpulse.conf 2>/dev/null || echo 'net.core.rmem_max=4194304' >> /etc/sysctl.d/99-wrtpulse.conf
/etc/init.d/nlbwmon enable
/etc/init.d/nlbwmon restart || /etc/init.d/nlbwmon start
sleep 1
nlbw -c json >/dev/null
echo "nlbwmon installed and verified successfully"
`
	out, runErr := svc.ssh.RunCommand(installCtx, *gateway, creds, script)
	status := svc.GetUsageTrackerStatus(ctx, true)
	res := UsageInstallResult{
		Installed: status.NLBWMonInstalled,
		Running:   status.NLBWMonRunning,
		Output:    strings.TrimSpace(out),
		Status:    status,
	}
	if runErr != nil {
		return res, fmt.Errorf("install nlbwmon on %s: %w (output: %s)", gateway.DisplayName, runErr, strings.TrimSpace(out))
	}

	// Trigger an immediate background usage sample so data starts flowing right away.
	go func() {
		bgCtx, bgCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer bgCancel()
		_ = svc.CollectAllDeviceUsage(bgCtx)
	}()

	return res, nil
}

// queryNLBWOnGateway fetches per-MAC/IP counters from `nlbw -c json` on the gateway router.
func (svc *Service) queryNLBWOnGateway(ctx context.Context, gateway store.Node) ([]NLBWEntry, error) {
	creds, err := svc.store.GetNodeCredentials(ctx, gateway.ID)
	if err != nil {
		return nil, err
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := svc.ssh.RunCommand(cmdCtx, gateway, creds, "nlbw -c json -g mac,ip")
	if err != nil {
		// Some older nlbw versions don't support -g; fall back to plain `nlbw -c json`.
		out, err = svc.ssh.RunCommand(cmdCtx, gateway, creds, "nlbw -c json")
		if err != nil {
			return nil, err
		}
	}
	return ParseNLBWJSON(out)
}

// StartBackgroundUsagePolling launches the 30s per-device usage rollup collector and 5m compactor.
func (svc *Service) StartBackgroundUsagePolling(ctx context.Context) {
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(12 * time.Second):
		}

		if err := svc.CollectAllDeviceUsage(ctx); err != nil {
			svc.logger.Debug("initial device usage poll skipped/failed", "err", err)
		}

		pollTicker := time.NewTicker(30 * time.Second)
		compactTicker := time.NewTicker(5 * time.Minute)
		defer pollTicker.Stop()
		defer compactTicker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-pollTicker.C:
				if err := svc.CollectAllDeviceUsage(ctx); err != nil {
					svc.logger.Debug("device usage poll error", "err", err)
				}
			case <-compactTicker.C:
				if err := svc.store.CompactAndPruneDeviceTraffic(ctx, time.Now().UTC()); err != nil {
					svc.logger.Warn("device traffic compaction failed", "err", err)
				}
			}
		}
	}()
}

// CollectAllDeviceUsage samples cumulative RX/TX counters for all known devices using nlbwmon
// on the gateway (if installed & running) or falling back to iw station dump + gateway conntrack.
func (svc *Service) CollectAllDeviceUsage(ctx context.Context) error {
	gateway, env, err := svc.findGatewayNode(ctx)
	if err != nil || gateway == nil {
		return err
	}

	devs, _, err := svc.store.ListDevices(ctx, store.DeviceFilter{IncludeArchived: false})
	if err != nil || len(devs) == 0 {
		return err
	}

	macToDev := make(map[string]string)
	ipToDev := make(map[string]string)
	for _, d := range devs {
		for _, iface := range d.Interfaces {
			if m := strings.ToLower(strings.TrimSpace(iface.MAC)); m != "" {
				macToDev[m] = d.ID
			}
			for _, a := range iface.Addresses {
				if ip := strings.TrimSpace(a.IPAddress); ip != "" {
					ipToDev[ip] = d.ID
				}
			}
		}
	}

	type aggCounter struct {
		rx     uint64
		tx     uint64
		source string
	}
	byDevice := make(map[string]*aggCounter)
	addCounter := func(devID string, rx, tx uint64, source string) {
		if devID == "" {
			return
		}
		cur, ok := byDevice[devID]
		if !ok {
			byDevice[devID] = &aggCounter{rx: rx, tx: tx, source: source}
			return
		}
		cur.rx += rx
		cur.tx += tx
	}

	status := svc.GetUsageTrackerStatus(ctx, false)
	usedNLBW := false
	if status.ActiveSource == "nlbwmon" && gateway.Transport == "ssh" {
		if entries, nErr := svc.queryNLBWOnGateway(ctx, *gateway); nErr == nil {
			usedNLBW = true
			for _, e := range entries {
				devID := macToDev[e.MAC]
				if devID == "" && e.IP != "" {
					devID = ipToDev[e.IP]
				}
				// Note: in OpenWRT nlbwmon, rx_bytes = bytes received by the host (download),
				// tx_bytes = bytes transmitted by the host (upload).
				addCounter(devID, e.RXBytes, e.TXBytes, "nlbwmon")
			}
		} else {
			// Refresh cached status in case nlbwmon stopped.
			svc.GetUsageTrackerStatus(ctx, true)
		}
	}

	// Supplement any devices not reported by nlbwmon (e.g., devices on VLANs outside nlbwmon's
	// local_network or LAN-only Wi-Fi clients) using iw station dump + gateway conntrack fallback.
	for _, node := range env.Nodes {
		if node.Transport != "ssh" {
			continue
		}
		creds, cErr := svc.store.GetNodeCredentials(ctx, node.ID)
		if cErr != nil {
			continue
		}
		cmdCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		out, runErr := svc.ssh.RunCommand(cmdCtx, node, creds, `for dev in $(iw dev 2>/dev/null | awk '$1=="Interface"{print $2}'); do iw dev "$dev" station dump 2>/dev/null; done`)
		cancel()
		if runErr != nil {
			continue
		}
		var curMAC string
		var rxB, txB uint64
		flush := func() {
			if curMAC != "" {
				if devID := macToDev[curMAC]; devID != "" {
					if _, already := byDevice[devID]; already {
						return
					}
					// From AP perspective: tx bytes = download to client, rx bytes = upload from client.
					addCounter(devID, txB, rxB, "iw_station")
				}
			}
		}
		for _, line := range strings.Split(out, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "Station ") {
				flush()
				fields := strings.Fields(trimmed)
				if len(fields) >= 2 {
					curMAC = strings.ToLower(fields[1])
				} else {
					curMAC = ""
				}
				rxB, txB = 0, 0
			} else if strings.HasPrefix(trimmed, "rx bytes:") {
				rxB = anyToUint64(strings.TrimSpace(strings.TrimPrefix(trimmed, "rx bytes:")))
			} else if strings.HasPrefix(trimmed, "tx bytes:") {
				txB = anyToUint64(strings.TrimSpace(strings.TrimPrefix(trimmed, "tx bytes:")))
			}
		}
		flush()
	}

	if !usedNLBW && gateway.Transport == "ssh" {
		// Router-side awk aggregation over /proc/net/nf_conntrack for wired devices when nlbwmon isn't active.
		if creds, cErr := svc.store.GetNodeCredentials(ctx, gateway.ID); cErr == nil {
			cmdCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			awkCmd := `awk '{
				src1=""; b1=0; b2=0; seen_src=0; seen_b=0;
				for(i=1;i<=NF;i++){
					if($i ~ /^src=/ && seen_src==0){ sub(/^src=/,"",$i); src1=$i; seen_src=1 }
					else if($i ~ /^bytes=/){ sub(/^bytes=/,"",$i); if(seen_b==0){ b1=$i+0; seen_b=1 } else if(seen_b==1){ b2=$i+0; seen_b=2 } }
				}
				if(src1!=""){ tx[src1]+=b1; rx[src1]+=b2 }
			} END { for(ip in rx) printf "%s %u %u\n", ip, rx[ip], tx[ip] }' /proc/net/nf_conntrack 2>/dev/null`
			out, runErr := svc.ssh.RunCommand(cmdCtx, *gateway, creds, awkCmd)
			cancel()
			if runErr == nil {
				for _, line := range strings.Split(out, "\n") {
					fields := strings.Fields(line)
					if len(fields) != 3 {
						continue
					}
					devID := ipToDev[fields[0]]
					if devID == "" {
						continue
					}
					if _, already := byDevice[devID]; already {
						continue
					}
					addCounter(devID, anyToUint64(fields[1]), anyToUint64(fields[2]), "nf_conntrack")
				}
			}
		}
	}

	if len(byDevice) == 0 {
		return nil
	}

	prevStates, err := svc.store.GetAllDeviceCounterStates(ctx)
	if err != nil {
		return err
	}

	now := time.Now().UTC().Truncate(time.Second)
	var points []store.DeviceTrafficPoint
	var nextStates []store.DeviceCounterState

	for devID, cur := range byDevice {
		prev, hasPrev := prevStates[devID]
		nextStates = append(nextStates, store.DeviceCounterState{
			DeviceID:    devID,
			Source:      cur.source,
			LastRXBytes: cur.rx,
			LastTXBytes: cur.tx,
			LastTS:      now,
		})
		if !hasPrev || prev.Source != cur.source {
			// Baseline sample on first observation or source switch (e.g., fallback -> nlbwmon).
			continue
		}
		dt := now.Sub(prev.LastTS).Seconds()
		if dt < 1 || dt > 600 {
			continue
		}
		var dRX, dTX uint64
		if cur.rx >= prev.LastRXBytes {
			dRX = cur.rx - prev.LastRXBytes
		}
		if cur.tx >= prev.LastTXBytes {
			dTX = cur.tx - prev.LastTXBytes
		}
		points = append(points, store.DeviceTrafficPoint{
			DeviceID: devID,
			Tier:     "raw",
			BucketTS: now,
			RXBytes:  int64(dRX),
			TXBytes:  int64(dTX),
			RXBps:    float64(dRX*8) / dt,
			TXBps:    float64(dTX*8) / dt,
			Source:   cur.source,
		})
	}

	if err := svc.store.UpsertDeviceCounterStates(ctx, nextStates); err != nil {
		return err
	}
	return svc.store.InsertDeviceTrafficBatch(ctx, points)
}

func resolveDeviceHistoryRange(rangeStr string, now time.Time) (string, time.Time) {
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "1h":
		return "raw", now.Add(-1 * time.Hour)
	case "6h":
		return "raw", now.Add(-6 * time.Hour)
	case "12h":
		return "raw", now.Add(-12 * time.Hour)
	case "24h":
		return "raw", now.Add(-24 * time.Hour)
	case "7d":
		return "5m", now.Add(-7 * 24 * time.Hour)
	case "30d":
		return "1h", now.Add(-30 * 24 * time.Hour)
	default:
		return "raw", now.Add(-12 * time.Hour)
	}
}

// GetDeviceTrafficHistory returns historical RX/TX series and totals for a single device.
func (svc *Service) GetDeviceTrafficHistory(ctx context.Context, deviceID, rangeStr string) (DeviceTrafficHistoryResponse, error) {
	if rangeStr == "" {
		rangeStr = "12h"
	}
	now := time.Now().UTC()
	tier, since := resolveDeviceHistoryRange(rangeStr, now)

	series, err := svc.store.QueryDeviceTrafficHistory(ctx, deviceID, tier, since)
	if err != nil {
		return DeviceTrafficHistoryResponse{}, err
	}

	var totalRX, totalTX int64
	var peakRX, peakTX float64
	for _, p := range series {
		totalRX += p.RXBytes
		totalTX += p.TXBytes
		if p.RXBps > peakRX {
			peakRX = p.RXBps
		}
		if p.TXBps > peakTX {
			peakTX = p.TXBps
		}
	}

	status := svc.GetUsageTrackerStatus(ctx, false)
	return DeviceTrafficHistoryResponse{
		DeviceID:      deviceID,
		Range:         rangeStr,
		Tier:          tier,
		GeneratedAt:   now,
		ActiveSource:  status.ActiveSource,
		TotalRXBytes:  totalRX,
		TotalTXBytes:  totalTX,
		PeakRXBps:     peakRX,
		PeakTXBps:     peakTX,
		TrackerStatus: status,
		Series:        series,
	}, nil
}
