package collector

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// StationInfo holds wireless client metrics parsed from `iw dev <ifname> station dump/get`.
type StationInfo struct {
	MAC        string
	Ifname     string
	SignalDBm  int
	InactiveMS int
	RXBytes    uint64
	TXBytes    uint64
	RXPackets  uint64
	TXPackets  uint64
	TXRateMbps float64
	RXRateMbps float64
}

// DHCPLease represents one line from OpenWRT /tmp/dhcp.leases.
type DHCPLease struct {
	ExpiryEpoch int64
	ExpiresAt   time.Time
	MAC         string
	IP          string
	Hostname    string
}

// StaticHost represents a `dhcp.@host[N]` static reservation from `uci show dhcp`.
type StaticHost struct {
	Name string
	MACs []string
	IP   string
}

// ClientSnapshot holds all client-level observations collected from one OpenWRT node.
type ClientSnapshot struct {
	NodeID      string
	CollectedAt time.Time
	Stations    []StationInfo
	FDBEntries  []FDBEntry
	Neighbors   []NeighborHint
	Leases      []DHCPLease
	StaticHosts []StaticHost
}

// TrafficCounter holds raw cumulative byte & packet counters for live rate delta calculation.
type TrafficCounter struct {
	RXBytes   uint64
	TXBytes   uint64
	RXPackets uint64
	TXPackets uint64
	Source    string // "iw_station", "nf_conntrack", "unavailable"
}

// CollectClients executes strictly read-only SSH commands on one OpenWRT node to gather
// associated Wi-Fi stations, bridge FDB, ARP/NDP neighbors, DHCP leases, and static hosts.
func (a *SSHAdapter) CollectClients(ctx context.Context, node store.Node, creds store.NodeCredentials, apIfnames []string) (ClientSnapshot, error) {
	client, _, err := a.dial(ctx, node, creds)
	if err != nil {
		return ClientSnapshot{}, err
	}
	defer func() { _ = client.Close() }()

	snap := ClientSnapshot{
		NodeID:      node.ID,
		CollectedAt: time.Now().UTC(),
	}

	// Wireless stations per AP interface.
	seenIf := map[string]struct{}{}
	for _, ifname := range apIfnames {
		safe := shellSafeIfname(ifname)
		if safe == "" {
			continue
		}
		if _, dup := seenIf[safe]; dup {
			continue
		}
		seenIf[safe] = struct{}{}
		if out, err := a.runCmd(ctx, client, "iw dev "+safe+" station dump"); err == nil {
			snap.Stations = append(snap.Stations, ParseIWStationDump(safe, out)...)
		}
	}

	if out, err := a.runCmd(ctx, client, "bridge fdb show"); err == nil && strings.TrimSpace(out) != "" {
		snap.FDBEntries = ParseBridgeFDB(out)
	}
	if len(snap.FDBEntries) == 0 {
		const brctlCmd = `for br in /sys/class/net/*/bridge; do [ -d "$br" ] || continue; b=$(basename "$(dirname "$br")"); for p in /sys/class/net/"$b"/brif/*; do [ -e "$p" ] || continue; pn=$(basename "$p"); no=$(cat "$p/port_no" 2>/dev/null || true); echo "PORT $b $no $pn"; done; brctl showmacs "$b" 2>/dev/null | awk -v b="$b" 'NR>1 {print "MAC", b, $1, $2, $3}'; done`
		if out, err := a.runCmd(ctx, client, brctlCmd); err == nil && strings.TrimSpace(out) != "" {
			snap.FDBEntries = ParseBrctlFDB(out)
		}
	}
	if out, err := a.runCmd(ctx, client, "ip -j neigh show"); err == nil {
		snap.Neighbors = ParseIPNeighbors([]byte(out))
	}
	if out, err := a.runCmd(ctx, client, "cat /tmp/dhcp.leases 2>/dev/null || true"); err == nil && strings.TrimSpace(out) != "" {
		snap.Leases = ParseDHCPLeases(out)
	}
	if out, err := a.runCmd(ctx, client, "cat /tmp/hosts/odhcpd 2>/dev/null || true"); err == nil && strings.TrimSpace(out) != "" {
		snap.Leases = append(snap.Leases, ParseOdhcpdLeases(out)...)
	}
	if out, err := a.runCmd(ctx, client, "uci show dhcp 2>/dev/null || true"); err == nil && strings.TrimSpace(out) != "" {
		snap.StaticHosts = ParseUCIStaticHosts(out)
	}

	return snap, nil
}

// SampleWirelessStationTraffic queries exact RX/TX byte & packet counters for one Wi-Fi client MAC.
func (a *SSHAdapter) SampleWirelessStationTraffic(ctx context.Context, node store.Node, creds store.NodeCredentials, ifname, mac string) (TrafficCounter, error) {
	safeIf := shellSafeIfname(ifname)
	normMAC := normalizeMAC(mac)
	if safeIf == "" || normMAC == "" {
		return TrafficCounter{Source: "unavailable"}, fmt.Errorf("invalid ifname %q or mac %q", ifname, mac)
	}
	out, err := a.RunCommand(ctx, node, creds, fmt.Sprintf("iw dev %s station get %s", safeIf, normMAC))
	if err != nil {
		return TrafficCounter{Source: "unavailable"}, err
	}
	stations := ParseIWStationDump(safeIf, out)
	if len(stations) == 0 {
		return TrafficCounter{Source: "unavailable"}, fmt.Errorf("station %s not associated on %s", normMAC, safeIf)
	}
	st := stations[0]
	// From the AP's perspective, AP RX bytes = client TX (upload) and AP TX bytes = client RX (download).
	return TrafficCounter{
		RXBytes:   st.TXBytes,
		TXBytes:   st.RXBytes,
		RXPackets: st.TXPackets,
		TXPackets: st.RXPackets,
		Source:    "iw_station",
	}, nil
}

// SampleConntrackTraffic reads /proc/net/nf_conntrack filtered on the router for targetIPs.
func (a *SSHAdapter) SampleConntrackTraffic(ctx context.Context, node store.Node, creds store.NodeCredentials, ips []string) (TrafficCounter, error) {
	if len(ips) == 0 {
		return TrafficCounter{Source: "unavailable"}, fmt.Errorf("no IP addresses for conntrack sampling")
	}
	var safeIPs []string
	ipSet := make(map[string]bool, len(ips))
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		if ip == "" || strings.ContainsAny(ip, " ;|&$`'\"\\") {
			continue
		}
		safeIPs = append(safeIPs, ip)
		ipSet[ip] = true
	}
	if len(safeIPs) == 0 {
		return TrafficCounter{Source: "unavailable"}, fmt.Errorf("no valid IP addresses for conntrack sampling")
	}

	// Build a safe grep pattern matching src=<ip> or dst=<ip> on the router.
	var patterns []string
	for _, ip := range safeIPs {
		patterns = append(patterns, "src="+ip+" ", "dst="+ip+" ")
	}
	cmd := fmt.Sprintf("grep -E '%s' /proc/net/nf_conntrack 2>/dev/null || true", strings.Join(patterns, "|"))
	out, err := a.RunCommand(ctx, node, creds, cmd)
	if err != nil {
		return TrafficCounter{Source: "unavailable"}, err
	}
	rxB, txB, rxP, txP := ParseConntrackBytesForIPs(out, ipSet)
	return TrafficCounter{
		RXBytes:   rxB,
		TXBytes:   txB,
		RXPackets: rxP,
		TXPackets: txP,
		Source:    "nf_conntrack",
	}, nil
}

// ParseBrctlFDB parses our BusyBox-compatible `brctl showmacs` + sysfs `port_no` output
// used when `ip-bridge` (`bridge fdb show`) is not installed on stock OpenWRT.
func ParseBrctlFDB(raw string) []FDBEntry {
	portMap := map[string]string{} // "<bridge>|<portNum>" -> "<ifname>"
	out := make([]FDBEntry, 0)

	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 4 {
			continue
		}
		switch fields[0] {
		case "PORT":
			br := fields[1]
			portNoStr := strings.TrimSpace(fields[2])
			ifname := fields[3]
			if num, err := strconv.ParseInt(portNoStr, 0, 64); err == nil {
				portMap[fmt.Sprintf("%s|%d", br, num)] = ifname
			}
		case "MAC":
			if len(fields) < 5 {
				continue
			}
			br := fields[1]
			portNoStr := fields[2]
			mac := normalizeMAC(fields[3])
			isLocal := strings.EqualFold(fields[4], "yes")
			if mac == "" {
				continue
			}
			portName := portNoStr
			if num, err := strconv.ParseInt(portNoStr, 0, 64); err == nil {
				if mapped, ok := portMap[fmt.Sprintf("%s|%d", br, num)]; ok {
					portName = mapped
				}
			}
			out = append(out, FDBEntry{
				MAC:       mac,
				Port:      portName,
				Permanent: isLocal,
				Self:      isLocal,
			})
		}
	}
	return out
}

// ParseIWStationDump parses `iw dev <ifname> station dump` or `station get <mac>` output.
func ParseIWStationDump(ifname, raw string) []StationInfo {
	var out []StationInfo
	var cur *StationInfo

	flush := func() {
		if cur != nil && cur.MAC != "" {
			out = append(out, *cur)
		}
		cur = nil
	}

	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "Station ") {
			flush()
			fields := strings.Fields(trimmed)
			if len(fields) >= 2 {
				cur = &StationInfo{
					MAC:    normalizeMAC(fields[1]),
					Ifname: ifname,
				}
			}
			continue
		}
		if cur == nil {
			continue
		}
		colon := strings.IndexByte(trimmed, ':')
		if colon < 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:colon])
		val := strings.TrimSpace(trimmed[colon+1:])
		fields := strings.Fields(val)
		if len(fields) == 0 {
			continue
		}

		switch key {
		case "inactive time":
			if v, err := strconv.Atoi(fields[0]); err == nil {
				cur.InactiveMS = v
			}
		case "rx bytes":
			if v, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				cur.RXBytes = v
			}
		case "tx bytes":
			if v, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				cur.TXBytes = v
			}
		case "rx packets":
			if v, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				cur.RXPackets = v
			}
		case "tx packets":
			if v, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				cur.TXPackets = v
			}
		case "signal", "signal avg":
			if cur.SignalDBm == 0 || key == "signal" {
				if v, err := strconv.Atoi(fields[0]); err == nil {
					cur.SignalDBm = v
				}
			}
		case "tx bitrate":
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				cur.TXRateMbps = v
			}
		case "rx bitrate":
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				cur.RXRateMbps = v
			}
		}
	}
	flush()
	return out
}

// ParseDHCPLeases parses OpenWRT /tmp/dhcp.leases lines.
func ParseDHCPLeases(raw string) []DHCPLease {
	out := make([]DHCPLease, 0)
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 4 {
			continue
		}
		exp, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		mac := normalizeMAC(fields[1])
		ip := strings.TrimSpace(fields[2])
		host := strings.TrimSpace(fields[3])
		if host == "*" {
			host = ""
		}
		if mac == "" || ip == "" {
			continue
		}
		var expTime time.Time
		if exp > 0 {
			expTime = time.Unix(exp, 0).UTC()
		}
		out = append(out, DHCPLease{
			ExpiryEpoch: exp,
			ExpiresAt:   expTime,
			MAC:         mac,
			IP:          ip,
			Hostname:    host,
		})
	}
	return out
}

// ParseOdhcpdLeases parses OpenWRT /tmp/hosts/odhcpd DHCPv6 lease entries.
// Format:
//   # <iface> <duid> <iaid> <hostname> <expiry_epoch> <id> <length> <ip/prefix> ...
//   <ipv6> <hostname>
func ParseOdhcpdLeases(raw string) []DHCPLease {
	out := make([]DHCPLease, 0)
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(trimmed, "#"))
		// Expected: iface duid iaid hostname expiry id length ip/prefix...
		if len(fields) < 8 {
			continue
		}
		duid := strings.ToLower(fields[1])
		host := strings.TrimSpace(fields[3])
		if host == "-" || host == "*" {
			host = ""
		}
		exp, _ := strconv.ParseInt(fields[4], 10, 64)
		var expTime time.Time
		if exp > 0 {
			expTime = time.Unix(exp, 0).UTC()
		}
		// Extract MAC from DUID-LLT (type 0001) or DUID-LL (type 0003) where last 12 hex chars are the MAC.
		mac := ""
		if len(duid) >= 12 && (strings.HasPrefix(duid, "0001") || strings.HasPrefix(duid, "0003")) {
			tail := duid[len(duid)-12:]
			mac = normalizeMAC(tail[0:2] + ":" + tail[2:4] + ":" + tail[4:6] + ":" + tail[6:8] + ":" + tail[8:10] + ":" + tail[10:12])
		}
		for _, tok := range fields[7:] {
			ipPart := strings.SplitN(tok, "/", 2)[0]
			if !strings.Contains(ipPart, ":") {
				continue
			}
			out = append(out, DHCPLease{
				ExpiryEpoch: exp,
				ExpiresAt:   expTime,
				MAC:         mac,
				IP:          ipPart,
				Hostname:    host,
			})
		}
	}
	return out
}

// ParseUCIStaticHosts parses `dhcp.@host[N]` static reservations from `uci show dhcp`.
func ParseUCIStaticHosts(raw string) []StaticHost {
	hosts := map[string]*StaticHost{}
	order := []string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "dhcp.") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		lhs := line[:eq]
		rhs := strings.Trim(line[eq+1:], "'\"")
		parts := strings.Split(lhs, ".")
		if len(parts) < 2 {
			continue
		}
		sec := parts[1]
		if len(parts) == 2 && rhs == "host" {
			if _, ok := hosts[sec]; !ok {
				hosts[sec] = &StaticHost{}
				order = append(order, sec)
			}
			continue
		}
		if len(parts) < 3 {
			continue
		}
		h, ok := hosts[sec]
		if !ok {
			if strings.HasPrefix(sec, "@host[") {
				h = &StaticHost{}
				hosts[sec] = h
				order = append(order, sec)
			} else {
				continue
			}
		}
		switch parts[2] {
		case "name":
			h.Name = rhs
		case "ip":
			h.IP = rhs
		case "mac":
			for _, m := range strings.Fields(rhs) {
				if nm := normalizeMAC(m); nm != "" {
					h.MACs = append(h.MACs, nm)
				}
			}
		}
	}

	out := make([]StaticHost, 0, len(order))
	for _, sec := range order {
		h := hosts[sec]
		if len(h.MACs) > 0 || h.IP != "" {
			out = append(out, *h)
		}
	}
	return out
}

// ParseConntrackBytesForIPs sums client RX (download) and TX (upload) bytes & packets
// from Linux /proc/net/nf_conntrack lines for the given target client IPs.
func ParseConntrackBytesForIPs(raw string, targetIPs map[string]bool) (rxBytes, txBytes, rxPackets, txPackets uint64) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		// Each nf_conntrack line has two tuples (original, then reply):
		// tuple 0: src=A dst=B ... packets=P0 bytes=B0
		// tuple 1: src=C dst=D ... packets=P1 bytes=B1
		var (
			srcs    []string
			dsts    []string
			packets []uint64
			bytesV  []uint64
		)
		for _, tok := range fields {
			switch {
			case strings.HasPrefix(tok, "src="):
				srcs = append(srcs, strings.TrimPrefix(tok, "src="))
			case strings.HasPrefix(tok, "dst="):
				dsts = append(dsts, strings.TrimPrefix(tok, "dst="))
			case strings.HasPrefix(tok, "packets="):
				if v, err := strconv.ParseUint(strings.TrimPrefix(tok, "packets="), 10, 64); err == nil {
					packets = append(packets, v)
				}
			case strings.HasPrefix(tok, "bytes="):
				if v, err := strconv.ParseUint(strings.TrimPrefix(tok, "bytes="), 10, 64); err == nil {
					bytesV = append(bytesV, v)
				}
			}
		}
		if len(srcs) < 1 || len(dsts) < 1 || len(bytesV) < 1 {
			continue
		}
		origClientSrc := targetIPs[srcs[0]]
		origClientDst := targetIPs[dsts[0]]
		if !origClientSrc && !origClientDst {
			continue
		}
		b0 := bytesV[0]
		var p0, b1, p1 uint64
		if len(packets) > 0 {
			p0 = packets[0]
		}
		if len(bytesV) > 1 {
			b1 = bytesV[1]
		}
		if len(packets) > 1 {
			p1 = packets[1]
		}
		if origClientSrc {
			txBytes += b0
			txPackets += p0
			rxBytes += b1
			rxPackets += p1
		} else {
			rxBytes += b0
			rxPackets += p0
			txBytes += b1
			txPackets += p1
		}
	}
	return rxBytes, txBytes, rxPackets, txPackets
}
