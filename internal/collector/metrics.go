package collector

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// NetDevCounter holds raw interface counters parsed from /proc/net/dev.
type NetDevCounter struct {
	Ifname    string
	RXBytes   uint64
	RXPackets uint64
	RXErrors  uint64
	TXBytes   uint64
	TXPackets uint64
	TXErrors  uint64
}

// NodeMetricsSnapshot holds one batched telemetry read from an OpenWRT node.
type NodeMetricsSnapshot struct {
	NodeID        string
	CollectedAt   time.Time
	Load1m        float64
	Load5m        float64
	Load15m       float64
	CPUTotal      uint64
	CPUIdle       uint64
	MemUsedBytes  uint64
	MemTotalBytes uint64
	UptimeSec     int64
	TempC         float64
	NetDevs       []NetDevCounter
	Interfaces    []InterfaceInfo // populated on gateway nodes for WAN IP/status
}

// ConntrackFlow represents one parsed row from /proc/net/nf_conntrack.
type ConntrackFlow struct {
	Protocol string // tcp, udp, icmp, etc.
	State    string // ESTABLISHED, TIME_WAIT, CLOSE, etc.
	SrcIP      string
	DstIP      string
	ReplyDstIP string
	DstPort    int
	RXBytes  uint64
	TXBytes  uint64
}

// CollectNodeMetrics executes a single batched read-only SSH command per node to gather
// /proc/net/dev, loadavg, cpu stat, meminfo, uptime, thermal sensors, and (on gateway) WAN status.
func (a *SSHAdapter) CollectNodeMetrics(ctx context.Context, node store.Node, creds store.NodeCredentials, isGateway bool) (NodeMetricsSnapshot, error) {
	cmd := `echo "===NETDEV==="; cat /proc/net/dev 2>/dev/null || true
echo "===LOADAVG==="; cat /proc/loadavg 2>/dev/null || true
echo "===STAT==="; head -n 1 /proc/stat 2>/dev/null || true
echo "===MEMINFO==="; cat /proc/meminfo 2>/dev/null || true
echo "===UPTIME==="; cat /proc/uptime 2>/dev/null || true
echo "===TEMP==="; cat /sys/class/thermal/thermal_zone*/temp 2>/dev/null || true`
	if isGateway {
		cmd += "\necho \"===IFACES===\"; ubus call network.interface dump 2>/dev/null || true"
	}

	out, err := a.RunCommand(ctx, node, creds, cmd)
	if err != nil {
		return NodeMetricsSnapshot{}, err
	}

	sections := splitMarkedSections(out)
	snap := NodeMetricsSnapshot{
		NodeID:      node.ID,
		CollectedAt: time.Now().UTC(),
		NetDevs:     ParseProcNetDev(sections["NETDEV"]),
		UptimeSec:   ParseProcUptime(sections["UPTIME"]),
		TempC:       ParseThermalTemps(sections["TEMP"]),
	}
	snap.Load1m, snap.Load5m, snap.Load15m = ParseProcLoadavg(sections["LOADAVG"])
	snap.CPUTotal, snap.CPUIdle = ParseProcStatCPU(sections["STAT"])
	snap.MemUsedBytes, snap.MemTotalBytes = ParseProcMeminfo(sections["MEMINFO"])
	if rawIfaces := strings.TrimSpace(sections["IFACES"]); rawIfaces != "" {
		if ifaces, _, pErr := ParseNetworkInterfaceDump([]byte(rawIfaces)); pErr == nil {
			snap.Interfaces = ifaces
		}
	}
	return snap, nil
}

// CollectExternalConntrack reads active conntrack entries from the gateway OpenWRT node.
func (a *SSHAdapter) CollectExternalConntrack(ctx context.Context, node store.Node, creds store.NodeCredentials) ([]ConntrackFlow, error) {
	out, err := a.RunCommand(ctx, node, creds, "cat /proc/net/nf_conntrack 2>/dev/null || cat /proc/net/ip_conntrack 2>/dev/null || true")
	if err != nil {
		return nil, err
	}
	return ParseConntrackFlows(out), nil
}

func splitMarkedSections(raw string) map[string]string {
	out := map[string]string{}
	cur := ""
	var buf strings.Builder
	flush := func() {
		if cur != "" {
			out[cur] = buf.String()
		}
		buf.Reset()
	}
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "===") && strings.HasSuffix(trimmed, "===") && len(trimmed) > 6 {
			flush()
			cur = strings.TrimSuffix(strings.TrimPrefix(trimmed, "==="), "===")
			continue
		}
		if cur != "" {
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
	}
	flush()
	return out
}

// ParseProcNetDev parses Linux /proc/net/dev interface byte/packet/error counters.
func ParseProcNetDev(raw string) []NetDevCounter {
	out := make([]NetDevCounter, 0)
	for _, line := range strings.Split(raw, "\n") {
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		ifname := strings.TrimSpace(line[:colon])
		if ifname == "" || ifname == "lo" {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 16 {
			continue
		}
		rxB, _ := strconv.ParseUint(fields[0], 10, 64)
		rxP, _ := strconv.ParseUint(fields[1], 10, 64)
		rxE, _ := strconv.ParseUint(fields[2], 10, 64)
		rxD, _ := strconv.ParseUint(fields[3], 10, 64)
		txB, _ := strconv.ParseUint(fields[8], 10, 64)
		txP, _ := strconv.ParseUint(fields[9], 10, 64)
		txE, _ := strconv.ParseUint(fields[10], 10, 64)
		txD, _ := strconv.ParseUint(fields[11], 10, 64)
		out = append(out, NetDevCounter{
			Ifname:    ifname,
			RXBytes:   rxB,
			RXPackets: rxP,
			RXErrors:  rxE + rxD,
			TXBytes:   txB,
			TXPackets: txP,
			TXErrors:  txE + txD,
		})
	}
	return out
}

// ParseProcLoadavg parses 1m, 5m, 15m load averages from /proc/loadavg.
func ParseProcLoadavg(raw string) (l1, l5, l15 float64) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) >= 3 {
		l1, _ = strconv.ParseFloat(fields[0], 64)
		l5, _ = strconv.ParseFloat(fields[1], 64)
		l15, _ = strconv.ParseFloat(fields[2], 64)
	}
	return l1, l5, l15
}

// ParseProcStatCPU parses aggregate CPU total and idle jiffies from the first line of /proc/stat.
func ParseProcStatCPU(raw string) (total, idle uint64) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 5 && fields[0] == "cpu" {
			for i := 1; i < len(fields); i++ {
				v, err := strconv.ParseUint(fields[i], 10, 64)
				if err != nil {
					continue
				}
				total += v
				if i == 4 || i == 5 { // idle + iowait
					idle += v
				}
			}
			break
		}
	}
	return total, idle
}

// ParseProcMeminfo parses total and used memory in bytes from /proc/meminfo.
func ParseProcMeminfo(raw string) (usedBytes, totalBytes uint64) {
	var memTotal, memFree, memAvail, buffers, cached uint64
	hasAvail := false
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		bytesVal := v * 1024
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal":
			memTotal = bytesVal
		case "MemFree":
			memFree = bytesVal
		case "MemAvailable":
			memAvail = bytesVal
			hasAvail = true
		case "Buffers":
			buffers = bytesVal
		case "Cached":
			cached = bytesVal
		}
	}
	if memTotal == 0 {
		return 0, 0
	}
	if hasAvail {
		if memTotal >= memAvail {
			return memTotal - memAvail, memTotal
		}
		return 0, memTotal
	}
	reclaimable := memFree + buffers + cached
	if memTotal >= reclaimable {
		return memTotal - reclaimable, memTotal
	}
	return 0, memTotal
}

// ParseProcUptime parses whole uptime seconds from /proc/uptime.
func ParseProcUptime(raw string) int64 {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || f < 0 {
		return 0
	}
	return int64(f)
}

// ParseThermalTemps parses millidegree Celsius lines from /sys/class/thermal/thermal_zone*/temp.
func ParseThermalTemps(raw string) float64 {
	var maxC float64
	for _, line := range strings.Split(raw, "\n") {
		v, err := strconv.ParseFloat(strings.TrimSpace(line), 64)
		if err != nil || v <= 0 {
			continue
		}
		c := v
		if v > 1000 {
			c = v / 1000.0
		}
		if c > maxC && c < 150 {
			maxC = c
		}
	}
	return maxC
}

// ParseConntrackFlows parses /proc/net/nf_conntrack rows into structured flow entries.
func ParseConntrackFlows(raw string) []ConntrackFlow {
	out := make([]ConntrackFlow, 0)
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		proto := strings.ToLower(fields[2])
		var (
			state   string
			srcs    []string
			dsts    []string
			dports  []int
			bytesV  []uint64
		)
		for _, tok := range fields {
			switch {
			case strings.HasPrefix(tok, "src="):
				srcs = append(srcs, strings.TrimPrefix(tok, "src="))
			case strings.HasPrefix(tok, "dst="):
				dsts = append(dsts, strings.TrimPrefix(tok, "dst="))
			case strings.HasPrefix(tok, "dport="):
				if p, err := strconv.Atoi(strings.TrimPrefix(tok, "dport=")); err == nil {
					dports = append(dports, p)
				}
			case strings.HasPrefix(tok, "bytes="):
				if v, err := strconv.ParseUint(strings.TrimPrefix(tok, "bytes="), 10, 64); err == nil {
					bytesV = append(bytesV, v)
				}
			case tok == "ESTABLISHED" || tok == "SYN_SENT" || tok == "SYN_RECV" || tok == "FIN_WAIT" || tok == "TIME_WAIT" || tok == "CLOSE" || tok == "CLOSE_WAIT" || tok == "LAST_ACK":
				state = tok
			}
		}
		if len(srcs) == 0 || len(dsts) == 0 {
			continue
		}
		flow := ConntrackFlow{
			Protocol: proto,
			State:    state,
			SrcIP:    srcs[0],
			DstIP:    dsts[0],
		}
		if len(dsts) > 1 {
			flow.ReplyDstIP = dsts[1]
		}
		if len(dports) > 0 {
			flow.DstPort = dports[0]
		}
		if len(bytesV) > 0 {
			flow.TXBytes = bytesV[0]
		}
		if len(bytesV) > 1 {
			flow.RXBytes = bytesV[1]
		}
		out = append(out, flow)
	}
	return out
}
