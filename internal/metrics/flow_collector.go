package metrics

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

type flowCounterKey struct {
	SrcIP   string
	DstIP   string
	Proto   string
	DstPort int
}

type flowCounterState struct {
	RXBytes uint64
	TXBytes uint64
	SeenAt  time.Time
}

// ParsedGatewayFlow is one aggregated active flow line produced by router-side conntrack awk.
type ParsedGatewayFlow struct {
	SrcIP   string
	DstIP   string
	Proto   string
	DstPort int
	RXBytes uint64
	TXBytes uint64
}

// ClassifyAppLabel maps common (protocol, destination port) pairs to friendly application names.
func ClassifyAppLabel(proto string, port int) string {
	p := strings.ToUpper(strings.TrimSpace(proto))
	switch {
	case p == "TCP" && port == 443:
		return "HTTPS (443)"
	case p == "UDP" && port == 443:
		return "QUIC / HTTP3 (UDP/443)"
	case p == "TCP" && port == 80:
		return "HTTP (80)"
	case port == 53:
		return "DNS (53)"
	case p == "TCP" && port == 853:
		return "DNS-over-TLS (853)"
	case p == "TCP" && port == 22:
		return "SSH (22)"
	case p == "UDP" && port == 123:
		return "NTP (123)"
	case p == "UDP" && port == 51820:
		return "WireGuard (51820)"
	case port == 1194:
		return "OpenVPN (1194)"
	case p == "UDP" && (port == 500 || port == 4500):
		return "IPsec VPN"
	case p == "TCP" && (port == 25 || port == 465 || port == 587):
		return "SMTP Mail"
	case p == "TCP" && (port == 143 || port == 993):
		return "IMAP Mail"
	case p == "TCP" && port == 445:
		return "SMB File Share (445)"
	case p == "TCP" && port == 3389:
		return "RDP (3389)"
	case p == "TCP" && port == 5900:
		return "VNC (5900)"
	case p == "TCP" && (port == 1883 || port == 8883):
		return "MQTT IoT"
	case p == "UDP" && (port == 3478 || port == 3479 || port == 19302):
		return "STUN / WebRTC"
	case p == "TCP" && (port == 6881 || port == 6889):
		return "BitTorrent"
	case p == "ICMP" || p == "ICMPV6":
		return p
	case port > 0:
		return fmt.Sprintf("%s/%d", p, port)
	default:
		if p != "" {
			return p
		}
		return "Other"
	}
}

// ParseAggregatedGatewayFlows parses lines formatted as "<proto> <src_ip> <dst_ip> <dport> <rx_bytes> <tx_bytes>".
func ParseAggregatedGatewayFlows(raw string) []ParsedGatewayFlow {
	var out []ParsedGatewayFlow
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 6 {
			continue
		}
		proto := strings.ToUpper(fields[0])
		srcIP := fields[1]
		dstIP := fields[2]
		dport, _ := strconv.Atoi(fields[3])
		rx, _ := strconv.ParseUint(fields[4], 10, 64)
		tx, _ := strconv.ParseUint(fields[5], 10, 64)
		if srcIP == "" || dstIP == "" || (rx == 0 && tx == 0) {
			continue
		}
		out = append(out, ParsedGatewayFlow{
			SrcIP:   srcIP,
			DstIP:   dstIP,
			Proto:   proto,
			DstPort: dport,
			RXBytes: rx,
			TXBytes: tx,
		})
	}
	return out
}

func isPrivateOrSpecialIP(raw string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return true
	}
	addr = addr.Unmap()
	return addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified()
}

// StartFlowCollector launches the 60s gateway flow rollup collector and 10m compactor (PRD 0009).
func (svc *Service) StartFlowCollector(ctx context.Context) {
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(18 * time.Second):
		}

		if err := svc.CollectGatewayFlowRollup(ctx); err != nil {
			svc.logger.Debug("initial gateway flow rollup skipped/failed", "err", err)
		}

		pollTicker := time.NewTicker(60 * time.Second)
		compactTicker := time.NewTicker(10 * time.Minute)
		defer pollTicker.Stop()
		defer compactTicker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-pollTicker.C:
				if err := svc.CollectGatewayFlowRollup(ctx); err != nil {
					svc.logger.Debug("gateway flow rollup error", "err", err)
				}
			case <-compactTicker.C:
				if err := svc.store.CompactAndPruneTrafficFlows(ctx, time.Now().UTC()); err != nil {
					svc.logger.Warn("traffic flow compaction failed", "err", err)
				}
			}
		}
	}()
}

// CollectGatewayFlowRollup samples aggregated per-(src_ip, dst_ip, proto, dst_port) conntrack counters
// on the primary gateway, computes positive byte deltas, enriches with PRD 0002 devices and offline GeoIP/ASN,
// and accumulates into the current 5-minute bucket in traffic_flow_metrics.
func (svc *Service) CollectGatewayFlowRollup(ctx context.Context) error {
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil || len(env.Nodes) == 0 {
		return err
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
	if gateway == nil {
		gateway = &env.Nodes[0]
	}
	if gateway.Transport != "ssh" {
		return nil
	}

	creds, err := svc.store.GetNodeCredentials(ctx, gateway.ID)
	if err != nil {
		return err
	}

	// Pre-aggregate conntrack flows right on the gateway router to keep SSH payload tiny (~5-25 KB).
	awkCmd := `awk '{
		proto=toupper($3);
		src1=""; dst1=""; dp1=0; b1=0; b2=0;
		seen_src=0; seen_dst=0; seen_dp=0; seen_b=0;
		for(i=1;i<=NF;i++){
			if($i ~ /^src=/ && seen_src==0){ sub(/^src=/,"",$i); src1=$i; seen_src=1 }
			else if($i ~ /^dst=/ && seen_dst==0){ sub(/^dst=/,"",$i); dst1=$i; seen_dst=1 }
			else if($i ~ /^dport=/ && seen_dp==0){ sub(/^dport=/,"",$i); dp1=$i+0; seen_dp=1 }
			else if($i ~ /^bytes=/){ sub(/^bytes=/,"",$i); if(seen_b==0){ b1=$i+0; seen_b=1 } else if(seen_b==1){ b2=$i+0; seen_b=2 } }
		}
		if(src1!="" && dst1!="" && (b1>0 || b2>0)){
			k = proto " " src1 " " dst1 " " dp1;
			tx[k] += b1;
			rx[k] += b2;
		}
	} END {
		for(k in rx) printf "%s %u %u\n", k, rx[k], tx[k];
	}' /proc/net/nf_conntrack 2>/dev/null`

	cmdCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	out, err := svc.ssh.RunCommand(cmdCtx, *gateway, creds, awkCmd)
	cancel()
	if err != nil {
		return err
	}

	parsed := ParseAggregatedGatewayFlows(out)
	if len(parsed) == 0 {
		return nil
	}

	// Build internal IP -> device metadata lookup from PRD 0002 inventory.
	type devMeta struct {
		DeviceID       string
		VLANID         int
		SSID           string
		ConnectionType string
		NodeID         string
	}
	ipToDev := make(map[string]devMeta)
	if devs, _, dErr := svc.store.ListDevices(ctx, store.DeviceFilter{IncludeArchived: false}); dErr == nil {
		for _, d := range devs {
			for _, iface := range d.Interfaces {
				m := devMeta{
					DeviceID:       d.ID,
					VLANID:         iface.VLANID,
					SSID:           iface.SSID,
					ConnectionType: iface.ConnectionType,
					NodeID:         iface.NodeID,
				}
				for _, a := range iface.Addresses {
					if ip := strings.TrimSpace(a.IPAddress); ip != "" {
						ipToDev[ip] = m
					}
				}
			}
		}
	}

	now := time.Now().UTC()
	bucketTS := now.Truncate(5 * time.Minute)
	var batch []store.TrafficFlowBucket

	svc.flowMu.Lock()
	if svc.flowPrev == nil {
		svc.flowPrev = make(map[flowCounterKey]flowCounterState)
	}

	for _, f := range parsed {
		// Only record external/public destinations originating from internal/private hosts.
		if !isPrivateOrSpecialIP(f.SrcIP) || isPrivateOrSpecialIP(f.DstIP) {
			continue
		}
		key := flowCounterKey{SrcIP: f.SrcIP, DstIP: f.DstIP, Proto: f.Proto, DstPort: f.DstPort}
		prev, existed := svc.flowPrev[key]
		svc.flowPrev[key] = flowCounterState{RXBytes: f.RXBytes, TXBytes: f.TXBytes, SeenAt: now}

		var dRX, dTX uint64
		if !existed {
			// On first observation of a new flow (or after restart), only attribute deltas if it's a fresh flow
			// once baseline has been established (skip first tick after startup to avoid double-counting old flows).
			if !svc.flowPrimed {
				continue
			}
			dRX = f.RXBytes
			dTX = f.TXBytes
		} else {
			if f.RXBytes >= prev.RXBytes {
				dRX = f.RXBytes - prev.RXBytes
			} else {
				dRX = f.RXBytes
			}
			if f.TXBytes >= prev.TXBytes {
				dTX = f.TXBytes - prev.TXBytes
			} else {
				dTX = f.TXBytes
			}
		}
		if dRX == 0 && dTX == 0 {
			continue
		}

		dm := ipToDev[f.SrcIP]
		devID := dm.DeviceID
		if devID == "" {
			devID = f.SrcIP
		}

		var asnOrg, cc, cName string
		if svc.geoip != nil {
			info := svc.geoip.Lookup(f.DstIP)
			asnOrg = info.ASOrg
			cc = info.CountryCode
			cName = info.CountryName
		}
		dstHost := ""
		svc.ptrMu.RLock()
		if pe, ok := svc.ptrCache[f.DstIP]; ok && pe.host != "" {
			dstHost = pe.host
		}
		svc.ptrMu.RUnlock()

		batch = append(batch, store.TrafficFlowBucket{
			Tier:           "5m",
			BucketTS:       bucketTS,
			DeviceID:       devID,
			VLANID:         dm.VLANID,
			SSID:           dm.SSID,
			ConnectionType: dm.ConnectionType,
			NodeID:         dm.NodeID,
			DstIP:          f.DstIP,
			DstHost:        dstHost,
			ASNOrg:         asnOrg,
			CountryCode:    cc,
			CountryName:    cName,
			Proto:          f.Proto,
			DstPort:        f.DstPort,
			AppLabel:       ClassifyAppLabel(f.Proto, f.DstPort),
			RXBytes:        int64(dRX),
			TXBytes:        int64(dTX),
		})
	}

	svc.flowPrimed = true
	// Prune stale flow state entries older than 10 minutes to keep memory bounded.
	cutoff := now.Add(-10 * time.Minute)
	for k, v := range svc.flowPrev {
		if v.SeenAt.Before(cutoff) {
			delete(svc.flowPrev, k)
		}
	}
	svc.flowMu.Unlock()

	if len(batch) == 0 {
		return nil
	}
	return svc.store.UpsertTrafficFlowBatch(ctx, batch)
}
